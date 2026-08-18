package tool

import (
	"context"
	"testing"
	"time"

	"jackdaw/internal/schema"
)

func echoDef() Definition {
	return Definition{
		Name:        "echo",
		Description: "echoes the message field back",
		Input:       schema.Schema{Fields: []schema.Field{{Name: "message", Type: schema.TypeString, Required: true}}},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "message", Type: schema.TypeString, Required: true}}},
	}
}

func TestInvoke_Success(t *testing.T) { // 002-AS1
	r := NewRegistry(nil)
	if err := r.Register(echoDef(), func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"message": args["message"]}, nil
	}); err != nil {
		t.Fatal(err)
	}
	out, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{"message": "hi"})
	if tErr != nil {
		t.Fatalf("unexpected error: %v", tErr)
	}
	if out["message"] != "hi" {
		t.Fatalf("expected echoed message, got %v", out)
	}
}

func TestInvoke_InvalidArguments_HandlerNotCalled(t *testing.T) { // 002-AS2
	r := NewRegistry(nil)
	called := false
	r.Register(echoDef(), func(ctx context.Context, args map[string]any) (map[string]any, error) {
		called = true
		return map[string]any{"message": "x"}, nil
	})
	_, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{})
	if tErr == nil || tErr.Class != ErrInvalidArguments {
		t.Fatalf("expected invalid_arguments, got %v", tErr)
	}
	if _, ok := tErr.Fields["message"]; !ok {
		t.Fatalf("expected 'message' named in error fields, got %v", tErr.Fields)
	}
	if called {
		t.Fatal("handler must not be called on invalid arguments")
	}
}

func TestInvoke_ToolNotFound(t *testing.T) { // 002-AS3
	r := NewRegistry(nil)
	_, _, tErr := r.Invoke(context.Background(), "missing", nil)
	if tErr == nil || tErr.Class != ErrToolNotFound {
		t.Fatalf("expected tool_not_found, got %v", tErr)
	}
}

func TestInvoke_Timeout(t *testing.T) { // 002-AS4
	r := NewRegistry(nil)
	def := echoDef()
	def.Timeout = 20 * time.Millisecond
	r.Register(def, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	_, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{"message": "hi"})
	if tErr == nil || tErr.Class != ErrToolTimeout {
		t.Fatalf("expected tool_timeout, got %v", tErr)
	}
}

func TestRegister_DuplicateRejected(t *testing.T) { // 002-AS5
	r := NewRegistry(nil)
	h := func(ctx context.Context, args map[string]any) (map[string]any, error) { return nil, nil }
	if err := r.Register(echoDef(), h); err != nil {
		t.Fatal(err)
	}
	err := r.Register(echoDef(), h)
	if err == nil {
		t.Fatal("expected duplicate registration to fail")
	}
}

func TestInvoke_PanicRecovered(t *testing.T) {
	r := NewRegistry(nil)
	r.Register(echoDef(), func(ctx context.Context, args map[string]any) (map[string]any, error) {
		panic("boom")
	})
	_, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{"message": "hi"})
	if tErr == nil || tErr.Class != ErrToolCrashed {
		t.Fatalf("expected tool_crashed, got %v", tErr)
	}
}

func TestInvoke_InvalidOutputNeverReachesCaller(t *testing.T) {
	r := NewRegistry(nil)
	r.Register(echoDef(), func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{}, nil // missing required "message"
	})
	out, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{"message": "hi"})
	if tErr == nil || tErr.Class != ErrInvalidToolOutput {
		t.Fatalf("expected invalid_tool_output, got %v", tErr)
	}
	if out != nil {
		t.Fatalf("malformed output must not be returned, got %v", out)
	}
}

func TestInvoke_PermissionDenied(t *testing.T) {
	r := NewRegistry(nil) // no permissions granted
	def := echoDef()
	def.Permissions = []PermissionTag{"net:outbound"}
	r.Register(def, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"message": "x"}, nil
	})
	_, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{"message": "hi"})
	if tErr == nil || tErr.Class != ErrPermissionDenied {
		t.Fatalf("expected permission_denied, got %v", tErr)
	}
}

func TestInvoke_PermissionGranted(t *testing.T) {
	r := NewRegistry([]PermissionTag{"net:outbound"})
	def := echoDef()
	def.Permissions = []PermissionTag{"net:outbound"}
	r.Register(def, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"message": "x"}, nil
	})
	_, _, tErr := r.Invoke(context.Background(), "echo", map[string]any{"message": "hi"})
	if tErr != nil {
		t.Fatalf("unexpected error: %v", tErr)
	}
}

func TestList(t *testing.T) {
	r := NewRegistry(nil)
	r.Register(echoDef(), func(ctx context.Context, args map[string]any) (map[string]any, error) { return nil, nil })
	defs := r.List()
	if len(defs) != 1 || defs[0].Name != "echo" {
		t.Fatalf("expected [echo], got %v", defs)
	}
}
