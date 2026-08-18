// Package agent owns run lifecycle: starting, resuming, and driving a
// workflow to a terminal or suspended result, with every transition
// recorded through the event log (spec 001). It is the only package
// that depends on eventlog directly — workflow and interact see it only
// through the interact.EventSink interface.
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"jackdaw/internal/eventlog"
	"jackdaw/internal/interact"
	"jackdaw/internal/tool"
	"jackdaw/internal/workflow"
)

// Result is the terminal (or suspended) outcome of a run (FR-001).
type Result struct {
	RunID   string             `json:"run_id"`
	Status  workflow.RunStatus `json:"status"`
	Outputs map[string]any     `json:"outputs,omitempty"`
	Error   *workflow.RunError `json:"error,omitempty"`
}

// Agent ties the event log, tool registry, and interaction channels
// together to drive workflow runs (spec 001).
type Agent struct {
	Events   eventlog.Store
	Tools    *tool.Registry
	Channels map[string]interact.Channel
}

func New(events eventlog.Store, tools *tool.Registry, channels map[string]interact.Channel) *Agent {
	return &Agent{Events: events, Tools: tools, Channels: channels}
}

func newRunID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "run-" + hex.EncodeToString(b)
}

// NewRunID generates a run identifier using the same scheme Start uses
// internally. It exists so a caller that must know the run ID before a
// (possibly long-suspending) run completes — e.g. an HTTP handler that
// wants to respond immediately with the ID a client will poll — can
// generate one up front and pass it to StartWithID.
func NewRunID() string { return newRunID() }

// runSink adapts eventlog.Store to interact.EventSink for one run, and
// applies field-level sensitivity redaction by name at storage time.
type runSink struct {
	store eventlog.Store
	runID string
}

func (s *runSink) Emit(kind string, payload map[string]any, sensitive []string) {
	s.store.Append(s.runID, eventlog.Kind(kind), payload, sensitive)
}

// Start creates a new run from a validated workflow definition and
// drives it to completion or suspension (FR-001). The full definition
// is embedded in the run_started event so Resume needs only the event
// log, never the original document (FR-004).
func (a *Agent) Start(ctx context.Context, def *workflow.Definition, goal string, inputs map[string]any) (Result, error) {
	return a.StartWithID(ctx, newRunID(), def, goal, inputs)
}

// StartWithID is Start with a caller-supplied run ID. See NewRunID.
func (a *Agent) StartWithID(ctx context.Context, runID string, def *workflow.Definition, goal string, inputs map[string]any) (Result, error) {
	sink := &runSink{store: a.Events, runID: runID}

	defJSON, err := json.Marshal(def)
	if err != nil {
		return Result{}, fmt.Errorf("agent: marshal workflow definition: %w", err)
	}
	inputsJSON, _ := json.Marshal(inputs)
	a.Events.Append(runID, eventlog.KindRunStarted, map[string]any{
		"goal": goal, "inputs": inputs, "definition": string(defJSON), "inputs_json": string(inputsJSON),
	}, nil)

	run := workflow.NewRun(runID, def, goal, inputs)

	// 001 edge case: goal already satisfied by the initial inputs ->
	// achieve immediately without executing any steps.
	if def.Goal.CompleteWhen.Satisfied(run.State) {
		outputs := map[string]any{}
		for _, k := range def.Outputs {
			if v, ok := run.State[k]; ok {
				outputs[k] = v
			}
		}
		run.Status = workflow.StatusAchieved
		run.Outputs = outputs
		sink.Emit("run_finished", map[string]any{"status": string(run.Status), "outputs": outputs, "reason": "goal_satisfied_by_inputs"}, nil)
		return a.toResult(run), nil
	}

	engine := workflow.NewEngine(workflow.Deps{Tools: a.Tools, Channels: a.Channels, Events: sink})
	if err := engine.Drive(ctx, run); err != nil {
		return Result{}, err
	}
	return a.toResult(run), nil
}

// Resume reconstructs a run's definition and state from its event log
// and continues driving it (FR-004). It is a no-op that returns the
// stored result if the run already reached a terminal status.
func (a *Agent) Resume(ctx context.Context, runID string) (Result, error) {
	events, err := a.Events.Stream(runID)
	if err != nil {
		return Result{}, fmt.Errorf("agent: stream events: %w", err)
	}
	if len(events) == 0 {
		return Result{}, fmt.Errorf("agent: no such run %q", runID)
	}

	run, terminal, err := reconstruct(runID, events)
	if err != nil {
		return Result{}, err
	}
	if terminal {
		return a.toResult(run), nil
	}

	sink := &runSink{store: a.Events, runID: runID}
	engine := workflow.NewEngine(workflow.Deps{Tools: a.Tools, Channels: a.Channels, Events: sink})
	if err := engine.Drive(ctx, run); err != nil {
		return Result{}, err
	}
	return a.toResult(run), nil
}

func (a *Agent) toResult(run *workflow.Run) Result {
	return Result{RunID: run.ID, Status: run.Status, Outputs: run.Outputs, Error: run.Err}
}

// reconstruct replays a run's event log into a workflow.Run without
// re-executing any completed step's side effects (FR-004, 001-AS3): the
// definition and initial inputs come from run_started, state is built
// up from state_written events, and position comes from the last
// step_entered/step_completed pair. terminal is true if run_finished
// already occurred, in which case the caller should not drive further.
func reconstruct(runID string, events []eventlog.Event) (*workflow.Run, bool, error) {
	if events[0].Kind != eventlog.KindRunStarted {
		return nil, false, fmt.Errorf("agent: run %q's first event is not run_started", runID)
	}
	defJSON, _ := events[0].Payload["definition"].(string)
	var def workflow.Definition
	if err := json.Unmarshal([]byte(defJSON), &def); err != nil {
		return nil, false, fmt.Errorf("agent: unmarshal workflow definition: %w", err)
	}

	goal, _ := events[0].Payload["goal"].(string)
	var inputs map[string]any
	if raw, ok := events[0].Payload["inputs"].(map[string]any); ok {
		inputs = raw
	}

	loaded, verr := workflow.LoadFromDefinition(&def)
	if verr != nil {
		return nil, false, fmt.Errorf("agent: reload workflow definition: %w", verr)
	}

	run := workflow.NewRun(runID, loaded, goal, inputs)

	for _, ev := range events[1:] {
		switch ev.Kind {
		case eventlog.KindStateWritten:
			// The authoritative values live on state-producing events
			// (tool_completed / fill outcomes are not replayed directly;
			// instead we trust the *_completed step transitions below,
			// which is why state_written itself only carries key names).
		case eventlog.KindToolCompleted:
			applyToolOutputs(run, ev.Payload)
		case eventlog.KindFillRequested:
			// no state change yet; the terminal fill outcome (if any)
			// is applied when its step_completed/state keys arrive via
			// tool_completed-equivalent — interact steps write state
			// directly, captured below via step_completed's "next".
		case eventlog.KindStepEntered:
			run.CurrentStep = strField(ev.Payload, "step")
		case eventlog.KindStepCompleted:
			run.CurrentStep = strField(ev.Payload, "next")
		case eventlog.KindStepFailed:
			// handled by the following run_finished (abort) or fallback
			// step_entered; no direct state effect.
		case eventlog.KindRunFinished:
			status := workflow.RunStatus(strField(ev.Payload, "status"))
			run.Status = status
			if outputs, ok := ev.Payload["outputs"].(map[string]any); ok {
				run.Outputs = outputs
			}
			if status == workflow.StatusAborted {
				run.Err = &workflow.RunError{
					Step:    strField(ev.Payload, "step"),
					Class:   strField(ev.Payload, "error_class"),
					Message: strField(ev.Payload, "error_message"),
				}
			}
			return run, true, nil
		}
	}
	// Interact-step state (fields the IVR channel filled) is recovered
	// not from the event log but from interact.ExchangeStore when the
	// channel's Fill is called again — the event log only needed to
	// tell us which step to resume at, which KindStepEntered/step
	// tracking above already provides.
	return run, false, nil
}

func applyToolOutputs(run *workflow.Run, payload map[string]any) {
	if _, failed := payload["error_class"]; failed {
		return
	}
	step := strField(payload, "step")
	s, ok := run.Def.StepByID(step)
	if !ok {
		return
	}
	for _, w := range s.Writes {
		if v, ok := payload["out_"+w]; ok {
			run.State[w] = v
		}
	}
}

func strField(payload map[string]any, key string) string {
	s, _ := payload[key].(string)
	return s
}
