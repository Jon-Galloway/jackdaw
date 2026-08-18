package workflow

import (
	"context"
	"testing"

	"jackdaw/internal/interact"
	"jackdaw/internal/schema"
	"jackdaw/internal/tool"
)

func registryWithEcho(t *testing.T) *tool.Registry {
	t.Helper()
	r := tool.NewRegistry(nil)
	err := r.Register(tool.Definition{
		Name:        "echo",
		Description: "copies 'in' to 'out'",
		Input:       schema.Schema{Fields: []schema.Field{{Name: "in", Type: schema.TypeString, Required: true}}},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "out", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"out": args["in"]}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func registryWithFailN(t *testing.T, failCount int) *tool.Registry {
	t.Helper()
	r := tool.NewRegistry(nil)
	calls := 0
	err := r.Register(tool.Definition{
		Name:        "flaky",
		Description: "fails failCount times then succeeds",
		Input:       schema.Schema{},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "ok", Type: schema.TypeBool, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		calls++
		if calls <= failCount {
			return nil, errFlaky
		}
		return map[string]any{"ok": true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var errFlaky = &flakyErr{}

type flakyErr struct{}

func (e *flakyErr) Error() string { return "flaky failure" }

func TestEngine_LinearWorkflowAchieved(t *testing.T) { // 003-AS1
	doc := `
workflow: linear/v1
goal: { description: "x", complete_when: { all_present: [out] } }
inputs: { in: string }
outputs: [out]
steps:
  - id: step1
    kind: tool
    tool: echo
    args_from: [in]
    writes: [out]
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: registryWithEcho(t)})
	run := NewRun("run-1", def, "reach the end", map[string]any{"in": "hello"})
	if err := engine.Drive(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	if run.Status != StatusAchieved {
		t.Fatalf("expected achieved, got %v (%+v)", run.Status, run.Err)
	}
	if run.Outputs["out"] != "hello" {
		t.Fatalf("expected out=hello, got %v", run.Outputs)
	}
}

func TestEngine_UnregisteredToolAborts(t *testing.T) { // 001-AS2
	doc := `
workflow: linear/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: tool
    tool: ghost
    next: done
  - id: done
    kind: end
    status: not_achievable
`
	def, err := Load([]byte(doc), nil) // knownTools nil skips load-time tool check
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: tool.NewRegistry(nil)})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if run.Status != StatusAborted {
		t.Fatalf("expected aborted, got %v", run.Status)
	}
	if run.Err == nil || run.Err.Step != "step1" || run.Err.Class != "tool_not_found" {
		t.Fatalf("expected tool_not_found on step1, got %+v", run.Err)
	}
}

func TestEngine_Branch(t *testing.T) { // 003-AS2
	doc := `
workflow: branch/v1
goal: { description: "x", complete_when: { all_present: [] } }
inputs: { color: string }
steps:
  - id: pick
    kind: branch
    on: color
    cases:
      - { equals: "red", next: red_done }
      - { equals: "blue", next: blue_done }
    default: blue_done
  - id: red_done
    kind: end
    status: achieved
  - id: blue_done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: tool.NewRegistry(nil)})
	run := NewRun("run-1", def, "x", map[string]any{"color": "red"})
	engine.Drive(context.Background(), run)
	if run.Status != StatusAchieved {
		t.Fatalf("expected achieved, got %v (%+v)", run.Status, run.Err)
	}
	if run.CurrentStep != "" {
		t.Fatal("expected run to have finished")
	}
}

type stubChannel struct {
	name    string
	outcome interact.FillOutcome
	err     error
}

func (s *stubChannel) Name() string { return s.name }
func (s *stubChannel) Fill(ctx context.Context, req interact.FillRequest) (interact.FillOutcome, error) {
	return s.outcome, s.err
}

func TestEngine_InteractStepFillsState(t *testing.T) { // 003-AS3
	doc := `
workflow: interact/v1
goal: { description: "x", complete_when: { all_present: [date, party_size] } }
outputs: [date, party_size]
steps:
  - id: collect
    kind: interact
    channel: ivr
    fields:
      - { name: date, type: date, prompt: "which date?" }
      - { name: party_size, type: int, prompt: "how many?" }
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	ch := &stubChannel{name: "ivr", outcome: interact.FillOutcome{
		Kind:   interact.OutcomeCompleted,
		Fields: map[string]any{"date": "2026-08-21", "party_size": int64(4)},
	}}
	engine := NewEngine(Deps{Tools: tool.NewRegistry(nil), Channels: map[string]interact.Channel{"ivr": ch}})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if run.Status != StatusAchieved {
		t.Fatalf("expected achieved, got %v (%+v)", run.Status, run.Err)
	}
	if run.State["date"] != "2026-08-21" {
		t.Fatalf("expected date in state, got %v", run.State)
	}
}

func TestEngine_InteractStepSuspendsOnChannelError(t *testing.T) {
	doc := `
workflow: interact/v1
goal: { description: "x", complete_when: { all_present: [date] } }
steps:
  - id: collect
    kind: interact
    channel: ivr
    fields: [{ name: date, type: date, prompt: "which date?" }]
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	ch := &stubChannel{name: "ivr", err: context.DeadlineExceeded}
	engine := NewEngine(Deps{Tools: tool.NewRegistry(nil), Channels: map[string]interact.Channel{"ivr": ch}})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if run.Status != StatusSuspended {
		t.Fatalf("expected suspended, got %v", run.Status)
	}
}

func TestEngine_SubgoalRunsToCompletion(t *testing.T) { // 003-AS4
	doc := `
workflow: subgoal/v1
goal: { description: "x", complete_when: { all_present: [out] } }
outputs: [out]
steps:
  - id: pay
    kind: subgoal
    complete_when: { all_present: [out] }
    steps:
      - id: charge
        kind: tool
        tool: echo
        args_from: [in]
        writes: [out]
    next: done
  - id: done
    kind: end
    status: achieved
inputs: { in: string }
`
	def, err := Load([]byte(doc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: registryWithEcho(t)})
	run := NewRun("run-1", def, "x", map[string]any{"in": "paid"})
	engine.Drive(context.Background(), run)
	if run.Status != StatusAchieved {
		t.Fatalf("expected achieved, got %v (%+v)", run.Status, run.Err)
	}
	if run.Outputs["out"] != "paid" {
		t.Fatalf("expected out=paid, got %v", run.Outputs)
	}
}

func TestEngine_RetryThenSucceed(t *testing.T) { // 003-AS5
	doc := `
workflow: retry/v1
goal: { description: "x", complete_when: { all_present: [ok] } }
outputs: [ok]
steps:
  - id: step1
    kind: tool
    tool: flaky
    writes: [ok]
    on_error: { mode: retry, retry_count: 2 }
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), map[string]bool{"flaky": true})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: registryWithFailN(t, 2)})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if run.Status != StatusAchieved {
		t.Fatalf("expected achieved after retries, got %v (%+v)", run.Status, run.Err)
	}
}

func TestEngine_RetryExhaustedAborts(t *testing.T) {
	doc := `
workflow: retry/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: tool
    tool: flaky
    on_error: { mode: retry, retry_count: 1 }
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), map[string]bool{"flaky": true})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: registryWithFailN(t, 5)})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if run.Status != StatusAborted {
		t.Fatalf("expected aborted, got %v", run.Status)
	}
}

func TestEngine_FailedStepLeavesStateUnchanged(t *testing.T) { // 003-FR-305
	doc := `
workflow: retry/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: tool
    tool: flaky
    writes: [ok]
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), map[string]bool{"flaky": true})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: registryWithFailN(t, 5)})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if _, present := run.State["ok"]; present {
		t.Fatal("failed step must not have written state")
	}
}

func TestEngine_FallbackErrorPolicyReroutes(t *testing.T) { // FR-303 fallback
	doc := `
workflow: fallback/v1
goal: { description: "x", complete_when: { all_present: [recovered] } }
inputs: { in: string }
outputs: [recovered]
steps:
  - id: step1
    kind: tool
    tool: flaky
    on_error: { mode: fallback, fallback_step: safe }
    next: unreachable_if_ok
  - id: safe
    kind: tool
    tool: echo
    args_from: [in]
    writes: [recovered]
    next: done
  - id: unreachable_if_ok
    kind: end
    status: achieved
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), map[string]bool{"flaky": true, "echo": true})
	if err != nil {
		t.Fatal(err)
	}
	tools := registryWithFailN(t, 99) // flaky always fails
	echoDefReg := tool.Definition{
		Name: "echo", Description: "x",
		Input:  schema.Schema{Fields: []schema.Field{{Name: "in", Type: schema.TypeString}}},
		Output: schema.Schema{Fields: []schema.Field{{Name: "recovered", Type: schema.TypeString}}},
	}
	if err := tools.Register(echoDefReg, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"recovered": "ok"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: tools})
	run := NewRun("run-1", def, "x", map[string]any{"in": "x"})
	engine.Drive(context.Background(), run)
	if run.Status != StatusAchieved {
		t.Fatalf("expected achieved via fallback step, got %v (%+v)", run.Status, run.Err)
	}
	if run.Outputs["recovered"] != "ok" {
		t.Fatalf("expected fallback step's output, got %v", run.Outputs)
	}
}

func TestEngine_GoalAchievedWithUnsatisfiedConditionRejected(t *testing.T) { // FR-307
	doc := `
workflow: bad/v1
goal: { description: "x", complete_when: { all_present: [never_set] } }
steps:
  - id: done
    kind: end
    status: achieved
`
	def, err := Load([]byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Deps{Tools: tool.NewRegistry(nil)})
	run := NewRun("run-1", def, "x", nil)
	engine.Drive(context.Background(), run)
	if run.Status == StatusAchieved {
		t.Fatal("must not report achieved when completion condition is unsatisfied")
	}
}
