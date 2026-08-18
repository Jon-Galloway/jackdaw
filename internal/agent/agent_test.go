package agent

import (
	"context"
	"testing"

	"jackdaw/internal/eventlog"
	"jackdaw/internal/interact"
	"jackdaw/internal/interact/ivr"
	"jackdaw/internal/interact/ivr/fake"
	"jackdaw/internal/schema"
	"jackdaw/internal/tool"
	"jackdaw/internal/workflow"
)

func echoRegistry(t *testing.T) *tool.Registry {
	t.Helper()
	r := tool.NewRegistry(nil)
	r.Register(tool.Definition{
		Name:        "echo",
		Description: "copies 'in' to 'out'",
		Input:       schema.Schema{Fields: []schema.Field{{Name: "in", Type: schema.TypeString, Required: true}}},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "out", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"out": args["in"]}, nil
	})
	return r
}

const linearDoc = `
workflow: linear/v1
goal: { description: "reach the end", complete_when: { all_present: [out] } }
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

func TestAgent_StartAchievesGoal(t *testing.T) { // 001-AS1
	dir := t.TempDir()
	events, err := eventlog.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	def, err := workflow.Load([]byte(linearDoc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatal(err)
	}
	a := New(events, echoRegistry(t), nil)
	res, err := a.Start(context.Background(), def, "reach the end", map[string]any{"in": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != workflow.StatusAchieved {
		t.Fatalf("expected achieved, got %v (%+v)", res.Status, res.Error)
	}
	if res.Outputs["out"] != "hi" {
		t.Fatalf("expected out=hi, got %v", res.Outputs)
	}
}

func TestAgent_UnregisteredToolAbortsRun(t *testing.T) { // 001-AS2
	dir := t.TempDir()
	events, _ := eventlog.NewFileStore(dir)
	doc := `
workflow: x/v1
goal: { description: "x", complete_when: { all_present: [never_reached] } }
steps:
  - id: step1
    kind: tool
    tool: ghost
    next: done
  - id: done
    kind: end
    status: not_achievable
`
	def, err := workflow.Load([]byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	a := New(events, tool.NewRegistry(nil), nil)
	res, err := a.Start(context.Background(), def, "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != workflow.StatusAborted {
		t.Fatalf("expected aborted, got %v", res.Status)
	}
	if res.Error == nil || res.Error.Step != "step1" {
		t.Fatalf("expected error naming step1, got %+v", res.Error)
	}

	// no further steps should have executed
	evs, _ := events.Stream(res.RunID)
	for _, e := range evs {
		if e.Kind == eventlog.KindStepEntered && e.Payload["step"] == "done" {
			t.Fatal("workflow must not proceed past the aborting step")
		}
	}
}

func TestAgent_ResumeAfterRestartDoesNotReexecuteCompletedSteps(t *testing.T) { // 001-AS3
	dir := t.TempDir()
	events, err := eventlog.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	def, err := workflow.Load([]byte(linearDoc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatal(err)
	}
	callCount := 0
	r := tool.NewRegistry(nil)
	r.Register(tool.Definition{
		Name:        "echo",
		Description: "copies 'in' to 'out'",
		Input:       schema.Schema{Fields: []schema.Field{{Name: "in", Type: schema.TypeString, Required: true}}},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "out", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		callCount++
		return map[string]any{"out": args["in"]}, nil
	})

	a := New(events, r, nil)
	res, err := a.Start(context.Background(), def, "reach the end", map[string]any{"in": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != workflow.StatusAchieved {
		t.Fatalf("expected achieved, got %v", res.Status)
	}
	if callCount != 1 {
		t.Fatalf("expected exactly 1 tool call, got %d", callCount)
	}

	// Simulate a fresh process: new Agent/Store over the same directory.
	events2, err := eventlog.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a2 := New(events2, r, nil)
	res2, err := a2.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Status != workflow.StatusAchieved {
		t.Fatalf("expected achieved on resume, got %v", res2.Status)
	}
	if callCount != 1 {
		t.Fatalf("resume of an already-finished run must not re-invoke tools, got %d calls", callCount)
	}
}

func TestAgent_ReplayIsDeterministic(t *testing.T) { // 003-FR-308
	// Two independent runs of the same workflow, same inputs, same
	// (deterministic) tool must produce the identical sequence of event
	// kinds and step positions — replaying one is indistinguishable
	// from having driven it live.
	def, err := workflow.Load([]byte(linearDoc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatal(err)
	}

	dir1, dir2 := t.TempDir(), t.TempDir()
	events1, _ := eventlog.NewFileStore(dir1)
	events2, _ := eventlog.NewFileStore(dir2)

	a1 := New(events1, echoRegistry(t), nil)
	a2 := New(events2, echoRegistry(t), nil)

	res1, err := a1.Start(context.Background(), def, "reach the end", map[string]any{"in": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := a2.Start(context.Background(), def, "reach the end", map[string]any{"in": "hi"})
	if err != nil {
		t.Fatal(err)
	}

	evs1, _ := events1.Stream(res1.RunID)
	evs2, _ := events2.Stream(res2.RunID)
	if len(evs1) != len(evs2) {
		t.Fatalf("expected identical event counts, got %d vs %d", len(evs1), len(evs2))
	}
	for i := range evs1 {
		if evs1[i].Kind != evs2[i].Kind {
			t.Fatalf("event %d: kind mismatch %s vs %s", i, evs1[i].Kind, evs2[i].Kind)
		}
		if evs1[i].Seq != evs2[i].Seq {
			t.Fatalf("event %d: seq mismatch %d vs %d", i, evs1[i].Seq, evs2[i].Seq)
		}
	}

	// reconstruct() (the replay path Resume uses) must independently
	// arrive at the same terminal state from either log.
	run1, terminal1, err := reconstruct(res1.RunID, evs1)
	if err != nil || !terminal1 {
		t.Fatalf("reconstruct run1: terminal=%v err=%v", terminal1, err)
	}
	run2, terminal2, err := reconstruct(res2.RunID, evs2)
	if err != nil || !terminal2 {
		t.Fatalf("reconstruct run2: terminal=%v err=%v", terminal2, err)
	}
	if run1.Status != run2.Status || run1.Outputs["out"] != run2.Outputs["out"] {
		t.Fatalf("replayed runs diverged: %+v vs %+v", run1, run2)
	}
}

func TestAgent_TranscriptContainsFullHistory(t *testing.T) { // 001-AS4
	dir := t.TempDir()
	events, _ := eventlog.NewFileStore(dir)
	def, _ := workflow.Load([]byte(linearDoc), map[string]bool{"echo": true})
	a := New(events, echoRegistry(t), nil)
	res, err := a.Start(context.Background(), def, "reach the end", map[string]any{"in": "hi"})
	if err != nil {
		t.Fatal(err)
	}

	evs, err := events.Stream(res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := []eventlog.Kind{
		eventlog.KindRunStarted, eventlog.KindStepEntered, eventlog.KindToolInvoked,
		eventlog.KindToolCompleted, eventlog.KindStateWritten, eventlog.KindStepCompleted,
		eventlog.KindStepEntered, eventlog.KindRunFinished,
	}
	if len(evs) != len(wantKinds) {
		t.Fatalf("expected %d events, got %d: %+v", len(wantKinds), len(evs), evs)
	}
	for i, k := range wantKinds {
		if evs[i].Kind != k {
			t.Fatalf("event %d: expected kind %s, got %s", i, k, evs[i].Kind)
		}
		if evs[i].Timestamp.IsZero() {
			t.Fatalf("event %d missing timestamp", i)
		}
	}
}

func TestAgent_GoalAlreadySatisfiedSkipsSteps(t *testing.T) {
	dir := t.TempDir()
	events, _ := eventlog.NewFileStore(dir)
	def, err := workflow.Load([]byte(linearDoc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	r := tool.NewRegistry(nil)
	r.Register(tool.Definition{
		Name: "echo", Description: "x",
		Input:  schema.Schema{Fields: []schema.Field{{Name: "in", Type: schema.TypeString}}},
		Output: schema.Schema{Fields: []schema.Field{{Name: "out", Type: schema.TypeString}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		called = true
		return map[string]any{"out": "unused"}, nil
	})
	a := New(events, r, nil)
	res, err := a.Start(context.Background(), def, "reach the end", map[string]any{"in": "hi", "out": "already-there"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != workflow.StatusAchieved {
		t.Fatalf("expected achieved, got %v", res.Status)
	}
	if called {
		t.Fatal("tool step must not run when goal is already satisfied by inputs")
	}
}

// TestAgent_IVRFillSurvivesDropAndResume exercises Flow 2 from
// docs/sequence-flows.md end to end: a workflow with an interact step
// whose call drops mid-fill, the agent process is simulated restarting,
// and resume completes the run without re-asking a confirmed field.
func TestAgent_IVRFillSurvivesDropAndResume(t *testing.T) {
	dir := t.TempDir()
	events, err := eventlog.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	exDir := dir + "/exchanges"
	exStore, err := interact.NewFileExchangeStore(exDir)
	if err != nil {
		t.Fatal(err)
	}

	doc := `
workflow: book/v1
goal: { description: "collect booking details", complete_when: { all_present: [date, party_size] } }
outputs: [date, party_size]
steps:
  - id: collect
    kind: interact
    channel: ivr
    fields:
      - { name: date, type: date, prompt: "Which date?" }
      - { name: party_size, type: int, prompt: "How many?", max: 12 }
    next: done
  - id: done
    kind: end
    status: achieved
`
	def, err := workflow.Load([]byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}

	dropProvider := fake.New([]fake.Turn{
		{Text: "2026-08-21"},
		{Drop: true},
	})

	ch1 := ivr.New(dropProvider, exStore, nil)
	a1 := New(events, tool.NewRegistry(nil), map[string]interact.Channel{"ivr": ch1})
	res1, err := a1.Start(context.Background(), def, "collect booking details", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res1.Status != workflow.StatusSuspended {
		t.Fatalf("expected suspended after drop, got %v (%+v)", res1.Status, res1.Error)
	}

	resumeProvider := fake.New([]fake.Turn{{Text: "4"}})
	ch2 := ivr.New(resumeProvider, exStore, nil)
	a2 := New(events, tool.NewRegistry(nil), map[string]interact.Channel{"ivr": ch2})
	res2, err := a2.Resume(context.Background(), res1.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Status != workflow.StatusAchieved {
		t.Fatalf("expected achieved after resume, got %v (%+v)", res2.Status, res2.Error)
	}
	if res2.Outputs["date"] != "2026-08-21" {
		t.Fatalf("expected date preserved across resume, got %v", res2.Outputs)
	}
	for _, p := range resumeProvider.Played {
		if p == "Which date?" {
			t.Fatal("date field must not be re-prompted after resume")
		}
	}
}
