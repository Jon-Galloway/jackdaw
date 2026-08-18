// Package tool implements the registry that safely executes registered
// capabilities on the agent's behalf (spec 002). Every invocation is
// validated in both directions and fails closed (Constitution Art. VII).
package tool

import (
	"context"
	"fmt"
	"sync"
	"time"

	"jackdaw/internal/schema"
)

type PermissionTag string

type ErrorClass string

const (
	ErrToolNotFound      ErrorClass = "tool_not_found"
	ErrInvalidArguments  ErrorClass = "invalid_arguments"
	ErrInvalidToolOutput ErrorClass = "invalid_tool_output"
	ErrPermissionDenied  ErrorClass = "permission_denied"
	ErrToolTimeout       ErrorClass = "tool_timeout"
	ErrToolCrashed       ErrorClass = "tool_crashed"
	ErrRegistration      ErrorClass = "registration_error"
)

// Error is the structured failure every Invoke returns instead of a bare
// error, so callers (the workflow engine) can branch on Class.
type Error struct {
	Class   ErrorClass
	Message string
	Fields  map[string]string // set for ErrInvalidArguments / ErrInvalidToolOutput
}

func (e *Error) Error() string {
	if len(e.Fields) > 0 {
		return fmt.Sprintf("%s: %s %v", e.Class, e.Message, e.Fields)
	}
	return fmt.Sprintf("%s: %s", e.Class, e.Message)
}

// Definition is everything the registry needs to accept, validate, and
// execute a tool call (FR-201).
type Definition struct {
	Name        string
	Description string
	Input       schema.Schema
	Output      schema.Schema
	Permissions []PermissionTag
	Timeout     time.Duration
}

// Handler is the executable behind a Definition. It is opaque to the
// registry beyond its contract: take validated args, return a result
// (validated again before it reaches the caller).
type Handler func(ctx context.Context, args map[string]any) (map[string]any, error)

type entry struct {
	def     Definition
	handler Handler
}

// Registry holds registered tools and mediates every invocation.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]entry
	allowed map[PermissionTag]bool
}

// NewRegistry creates a registry that will refuse to execute any tool
// whose permission tags are not in allowedPermissions (FR-204). Tools
// with no declared permission tags always execute.
func NewRegistry(allowedPermissions []PermissionTag) *Registry {
	allowed := make(map[PermissionTag]bool, len(allowedPermissions))
	for _, p := range allowedPermissions {
		allowed[p] = true
	}
	return &Registry{entries: map[string]entry{}, allowed: allowed}
}

// Register adds a tool. Duplicate names and incomplete definitions are
// rejected (FR-201, 002-AS5).
func (r *Registry) Register(def Definition, h Handler) error {
	if def.Name == "" {
		return &Error{Class: ErrRegistration, Message: "tool name is required"}
	}
	if def.Description == "" {
		return &Error{Class: ErrRegistration, Message: "tool description is required"}
	}
	if h == nil {
		return &Error{Class: ErrRegistration, Message: "tool handler is required"}
	}
	if def.Timeout <= 0 {
		def.Timeout = 30 * time.Second
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.entries[def.Name]; exists {
		return &Error{Class: ErrRegistration, Message: fmt.Sprintf("tool %q already registered", def.Name)}
	}
	r.entries[def.Name] = entry{def: def, handler: h}
	return nil
}

// List enumerates registered tool definitions (FR-206).
func (r *Registry) List() []Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	defs := make([]Definition, 0, len(r.entries))
	for _, e := range r.entries {
		defs = append(defs, e.def)
	}
	return defs
}

// Lookup returns the definition for name, if registered.
func (r *Registry) Lookup(name string) (Definition, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[name]
	return e.def, ok
}

// Invoke validates args, checks permissions, runs the handler under a
// timeout with panic recovery, and validates the result — the single
// fail-closed seam through which the agent touches the outside world
// (FR-202/203/204/207).
func (r *Registry) Invoke(ctx context.Context, name string, args map[string]any) (result map[string]any, duration time.Duration, tErr *Error) {
	r.mu.RLock()
	e, ok := r.entries[name]
	r.mu.RUnlock()
	if !ok {
		return nil, 0, &Error{Class: ErrToolNotFound, Message: fmt.Sprintf("tool %q is not registered", name)}
	}

	for _, tag := range e.def.Permissions {
		if !r.allowed[tag] {
			return nil, 0, &Error{Class: ErrPermissionDenied, Message: fmt.Sprintf("tool %q requires permission %q, not granted to this agent", name, tag)}
		}
	}

	if err := e.def.Input.Validate(args); err != nil {
		verr := err.(*schema.ValidationError)
		return nil, 0, &Error{Class: ErrInvalidArguments, Message: "argument validation failed", Fields: verr.Fields}
	}

	callCtx, cancel := context.WithTimeout(ctx, e.def.Timeout)
	defer cancel()

	type callResult struct {
		out map[string]any
		err error
	}
	done := make(chan callResult, 1)
	start := time.Now()
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- callResult{err: fmt.Errorf("panic: %v", p)}
			}
		}()
		out, err := e.handler(callCtx, args)
		done <- callResult{out: out, err: err}
	}()

	select {
	case <-callCtx.Done():
		duration = time.Since(start)
		if callCtx.Err() == context.DeadlineExceeded {
			return nil, duration, &Error{Class: ErrToolTimeout, Message: fmt.Sprintf("tool %q exceeded timeout %s", name, e.def.Timeout)}
		}
		return nil, duration, &Error{Class: ErrToolCrashed, Message: "context cancelled"}
	case cr := <-done:
		duration = time.Since(start)
		if cr.err != nil {
			return nil, duration, &Error{Class: ErrToolCrashed, Message: cr.err.Error()}
		}
		if err := e.def.Output.Validate(cr.out); err != nil {
			verr := err.(*schema.ValidationError)
			return nil, duration, &Error{Class: ErrInvalidToolOutput, Message: "output validation failed", Fields: verr.Fields}
		}
		return cr.out, duration, nil
	}
}
