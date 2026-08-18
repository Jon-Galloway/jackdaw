package workflow

import (
	"context"
	"fmt"
	"sort"
	"time"

	"jackdaw/internal/interact"
	"jackdaw/internal/tool"
)

// StateBag is the run's typed key-value state (spec 003 Key Entities).
type StateBag map[string]any

func (s StateBag) clone() StateBag {
	out := make(StateBag, len(s))
	for k, v := range s {
		out[k] = v
	}
	return out
}

type RunStatus string

const (
	StatusRunning       RunStatus = "running"
	StatusSuspended     RunStatus = "suspended"
	StatusAchieved      RunStatus = "achieved"
	StatusNotAchievable RunStatus = "not_achievable"
	StatusAborted       RunStatus = "aborted"
)

// RunError names the step and error class behind an aborted run.
type RunError struct {
	Step    string
	Class   string
	Message string
}

// Run is one execution of a Definition toward a goal (spec 001 Key
// Entities). The engine mutates it in place as it drives steps.
type Run struct {
	ID          string
	Def         *Definition
	Goal        string
	State       StateBag
	CurrentStep string
	Status      RunStatus
	Outputs     map[string]any
	Err         *RunError
}

// NewRun creates a fresh run positioned at the workflow's entry step.
func NewRun(id string, def *Definition, goal string, inputs map[string]any) *Run {
	state := StateBag{}
	for k, v := range inputs {
		state[k] = v
	}
	return &Run{ID: id, Def: def, Goal: goal, State: state, CurrentStep: def.FirstStepID(), Status: StatusRunning}
}

// Deps are the two seams the engine touches the outside world through
// (FR-002): the tool registry and named interaction channels. Events is
// optional; when set, every step transition is recorded through it.
type Deps struct {
	Tools    *tool.Registry
	Channels map[string]interact.Channel
	Events   interact.EventSink
}

type Engine struct {
	deps Deps
}

func NewEngine(deps Deps) *Engine {
	return &Engine{deps: deps}
}

func (e *Engine) emit(kind string, payload map[string]any, sensitive []string) {
	if e.deps.Events != nil {
		e.deps.Events.Emit(kind, payload, sensitive)
	}
}

// Drive executes run until it reaches a terminal status (achieved,
// not_achievable, aborted) or is durably suspended on an interact step
// (FR-306). It never panics across the tool/channel boundary — engine
// errors returned here indicate a bug in the engine itself, not a step
// failure (those are recorded on Run.Err and reported via events).
func (e *Engine) Drive(ctx context.Context, run *Run) error {
	for run.Status == StatusRunning {
		if err := ctx.Err(); err != nil {
			run.Status = StatusAborted
			run.Err = &RunError{Step: run.CurrentStep, Class: "context_cancelled", Message: err.Error()}
			e.emit("run_finished", map[string]any{"status": string(run.Status), "step": run.CurrentStep, "error_class": run.Err.Class}, nil)
			return nil
		}

		step, ok := run.Def.StepByID(run.CurrentStep)
		if !ok {
			run.Status = StatusAborted
			run.Err = &RunError{Step: run.CurrentStep, Class: "unknown_step", Message: fmt.Sprintf("step %q not found", run.CurrentStep)}
			e.emit("run_finished", map[string]any{"status": string(run.Status), "step": run.CurrentStep, "error_class": run.Err.Class}, nil)
			return nil
		}

		e.emit("step_entered", map[string]any{"step": step.ID, "kind": string(step.Kind)}, nil)
		if err := e.execStep(ctx, run, step); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) execStep(ctx context.Context, run *Run, step *Step) error {
	switch step.Kind {
	case KindTool:
		return e.execTool(ctx, run, step)
	case KindBranch:
		return e.execBranch(run, step)
	case KindInteract:
		return e.execInteract(ctx, run, step)
	case KindSubgoal:
		return e.execSubgoal(ctx, run, step)
	case KindEnd:
		return e.execEnd(run, step)
	default:
		return fmt.Errorf("workflow: unknown step kind %q", step.Kind)
	}
}

func (e *Engine) execTool(ctx context.Context, run *Run, step *Step) error {
	def, ok := e.deps.Tools.Lookup(step.Tool)
	if !ok {
		return e.applyErrorPolicy(run, step, "tool_not_found", fmt.Sprintf("tool %q is not registered", step.Tool))
	}

	args := map[string]any{}
	for _, a := range step.ArgsFrom {
		args[a] = run.State[a]
	}
	sensitiveIn := def.Input.SensitiveNames()

	attempts := 1
	if step.OnError.Mode == ErrorRetry {
		attempts += step.OnError.RetryCount
	}

	var lastClass, lastMessage string
	for attempt := 1; attempt <= attempts; attempt++ {
		invokePayload := map[string]any{"step": step.ID, "tool": step.Tool, "attempt": attempt}
		var invokeSensitive []string
		for k, v := range args {
			key := "arg_" + k
			invokePayload[key] = v
			if isNameIn(sensitiveIn, k) {
				invokeSensitive = append(invokeSensitive, key)
			}
		}
		e.emit("tool_invoked", invokePayload, invokeSensitive)

		result, dur, tErr := e.deps.Tools.Invoke(ctx, step.Tool, args)
		completePayload := map[string]any{"step": step.ID, "tool": step.Tool, "attempt": attempt, "duration_ms": dur.Milliseconds()}

		if tErr != nil {
			completePayload["error_class"] = string(tErr.Class)
			completePayload["error_message"] = tErr.Message
			e.emit("tool_completed", completePayload, nil)
			lastClass, lastMessage = string(tErr.Class), tErr.Message
			if attempt < attempts {
				time.Sleep(backoffDuration(step.OnError.Backoff, attempt))
				continue
			}
			return e.applyErrorPolicy(run, step, lastClass, lastMessage)
		}

		sensitiveOut := def.Output.SensitiveNames()
		var completeSensitive []string
		for k, v := range result {
			key := "out_" + k
			completePayload[key] = v
			if isNameIn(sensitiveOut, k) {
				completeSensitive = append(completeSensitive, key)
			}
		}
		e.emit("tool_completed", completePayload, completeSensitive)

		for _, w := range step.Writes {
			if _, ok := result[w]; !ok {
				return e.applyErrorPolicy(run, step, "state_mismatch", fmt.Sprintf("tool %q did not produce declared output %q", step.Tool, w))
			}
			run.State[w] = result[w]
		}
		if len(step.Writes) > 0 {
			e.emit("state_written", map[string]any{"step": step.ID, "keys": step.Writes}, nil)
		}
		e.emit("step_completed", map[string]any{"step": step.ID, "next": step.Next}, nil)
		run.CurrentStep = step.Next
		return nil
	}
	return e.applyErrorPolicy(run, step, lastClass, lastMessage)
}

func (e *Engine) execBranch(run *Run, step *Step) error {
	val := fmt.Sprintf("%v", run.State[step.On])
	next := step.Default
	for _, c := range step.Cases {
		if c.Equals == val {
			next = c.Next
			break
		}
	}
	if next == "" {
		return e.applyErrorPolicy(run, step, "branch_no_match", fmt.Sprintf("no case matched %q=%q and no default is set", step.On, val))
	}
	e.emit("step_completed", map[string]any{"step": step.ID, "next": next}, nil)
	run.CurrentStep = next
	return nil
}

func (e *Engine) execInteract(ctx context.Context, run *Run, step *Step) error {
	ch, ok := e.deps.Channels[step.Channel]
	if !ok {
		return e.applyErrorPolicy(run, step, "channel_not_found", fmt.Sprintf("channel %q is not registered", step.Channel))
	}

	fields := make([]interact.FieldSchema, len(step.Fields))
	fieldNames := make([]string, len(step.Fields))
	for i, f := range step.Fields {
		fields[i] = f.toInteract()
		fieldNames[i] = f.Name
	}

	var deadline time.Time
	if step.DeadlineS > 0 {
		deadline = time.Now().Add(time.Duration(step.DeadlineS) * time.Second)
	}
	initiation := interact.Initiation(step.Initiation)
	if initiation == "" {
		initiation = interact.InitiationOutbound
	}
	req := interact.FillRequest{RunID: run.ID, StepID: step.ID, Fields: fields, Deadline: deadline, Initiation: initiation}
	if initiation == interact.InitiationOutbound && step.ToField != "" {
		if v, ok := run.State[step.ToField].(string); ok {
			req.To = v
		}
	}
	if initiation == interact.InitiationInbound {
		req.Code = step.ID
	}

	e.emit("fill_requested", map[string]any{"step": step.ID, "channel": step.Channel, "fields": fieldNames}, nil)

	outcome, err := ch.Fill(ctx, req)
	if err != nil {
		// Non-terminal: the channel left the exchange durably parked
		// (e.g. a dropped call). The run is suspended, not failed.
		run.Status = StatusSuspended
		return nil
	}

	if outcome.Kind == interact.OutcomeCompleted {
		keys := make([]string, 0, len(outcome.Fields))
		for k, v := range outcome.Fields {
			run.State[k] = v
			keys = append(keys, k)
		}
		sort.Strings(keys)
		e.emit("state_written", map[string]any{"step": step.ID, "keys": keys}, nil)
		e.emit("step_completed", map[string]any{"step": step.ID, "next": step.Next}, nil)
		run.CurrentStep = step.Next
		return nil
	}

	return e.applyErrorPolicy(run, step, string(outcome.Kind), fmt.Sprintf("interact step outcome: %s (field=%s)", outcome.Kind, outcome.FailedField))
}

// execSubgoal runs a nested step chain to its own completion condition
// (FR-302). v1 keeps this to one level of nesting and applies each
// inner step's own error policy rather than intercepting failures at
// the subgoal boundary — the simplest model that satisfies 003-AS4
// (Constitution Art. V); a future spec can add subgoal-level override
// if a workflow needs it.
func (e *Engine) execSubgoal(ctx context.Context, run *Run, step *Step) error {
	if len(step.Steps) == 0 || step.CompleteWhen == nil {
		return e.applyErrorPolicy(run, step, "subgoal_invalid", "subgoal has no nested steps or no completion condition")
	}
	cur := step.Steps[0].ID
	for {
		if err := ctx.Err(); err != nil {
			run.Status = StatusAborted
			run.Err = &RunError{Step: step.ID, Class: "context_cancelled", Message: err.Error()}
			e.emit("run_finished", map[string]any{"status": string(run.Status), "step": step.ID}, nil)
			return nil
		}
		if step.CompleteWhen.Satisfied(run.State) {
			e.emit("step_completed", map[string]any{"step": step.ID, "next": step.Next}, nil)
			run.CurrentStep = step.Next
			return nil
		}
		nested, ok := run.Def.StepByID(cur)
		if !ok {
			return e.applyErrorPolicy(run, step, "subgoal_incomplete", fmt.Sprintf("subgoal %q exhausted its steps without satisfying its completion condition", step.ID))
		}
		e.emit("step_entered", map[string]any{"step": nested.ID, "kind": string(nested.Kind)}, nil)
		before := run.Status
		if err := e.execStep(ctx, run, nested); err != nil {
			return err
		}
		if run.Status != before {
			// nested step suspended or aborted the whole run
			return nil
		}
		if step.CompleteWhen.Satisfied(run.State) {
			e.emit("step_completed", map[string]any{"step": step.ID, "next": step.Next}, nil)
			run.CurrentStep = step.Next
			return nil
		}
		if run.CurrentStep == "" {
			return e.applyErrorPolicy(run, step, "subgoal_incomplete", fmt.Sprintf("subgoal %q ended without satisfying its completion condition", step.ID))
		}
		cur = run.CurrentStep
	}
}

func (e *Engine) execEnd(run *Run, step *Step) error {
	status := RunStatus(step.Status)
	if status == StatusAchieved && !run.Def.Goal.CompleteWhen.Satisfied(run.State) {
		return e.applyErrorPolicy(run, step, "completion_condition_unsatisfied", "end step asserts achieved but the goal's completion condition is not satisfied (FR-307)")
	}
	outputs := map[string]any{}
	for _, k := range run.Def.Outputs {
		if v, ok := run.State[k]; ok {
			outputs[k] = v
		}
	}
	run.Status = status
	run.Outputs = outputs
	run.CurrentStep = ""
	e.emit("run_finished", map[string]any{"status": string(status), "outputs": outputs}, nil)
	return nil
}

func (e *Engine) applyErrorPolicy(run *Run, step *Step, class, message string) error {
	e.emit("step_failed", map[string]any{"step": step.ID, "error_class": class, "error_message": message, "policy": string(step.OnError.Mode)}, nil)
	if step.OnError.Mode == ErrorFallback && step.OnError.FallbackStep != "" {
		run.CurrentStep = step.OnError.FallbackStep
		return nil
	}
	run.Status = StatusAborted
	run.Err = &RunError{Step: step.ID, Class: class, Message: message}
	e.emit("run_finished", map[string]any{"status": string(run.Status), "step": step.ID, "error_class": class, "error_message": message}, nil)
	return nil
}

func backoffDuration(kind string, attempt int) time.Duration {
	base := 5 * time.Millisecond
	if kind != "exponential" {
		return base
	}
	d := base
	for i := 1; i < attempt; i++ {
		d *= 2
		if d > 200*time.Millisecond {
			return 200 * time.Millisecond
		}
	}
	return d
}

func isNameIn(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}
