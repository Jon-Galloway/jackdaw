# Components & Public Surfaces

One section per package. "Owns" is the component's single responsibility;
"Must not" marks the boundary a reviewer should check hasn't been crossed.

## cmd/jackdaw — CLI

**Owns**: argument parsing, wiring packages together, JSON output.
**Must not**: contain business logic (Constitution Art. I).

```
jackdaw run      --workflow f.yaml --goal "…" --input k=v…   → run result JSON
jackdaw resume   --run <id>                                  → run result JSON
jackdaw transcript --run <id>                                → event list JSON
jackdaw tools                                                → registry listing JSON
jackdaw validate --workflow f.yaml                           → validation report JSON
jackdaw serve    [--addr HOST:PORT] [--static DIR]            → runs internal/api (spec 005)
```

## internal/agent — run lifecycle (spec 001)

**Owns**: creating/resuming runs, driving the workflow engine, goal
completion checking, terminal results, the event log write path.
**Must not**: know step kinds' semantics or talk to channels/tools
directly.

```go
type Agent interface {
    Start(ctx, workflow, goal, inputs) (Result, error)
    Resume(ctx, runID) (Result, error)
}
type EventStore interface {
    Append(runID, Event) error
    Stream(runID) ([]Event, error)      // replay source
}
```

## internal/tool — registry & execution (spec 002)

**Owns**: registration (unique names, complete definitions), input/output
schema validation, permission gating, timeouts, panic recovery, per-call
events.
**Must not**: interpret results (that's the workflow's job) or skip
validation on any path.

```go
type Registry interface {
    Register(ToolDefinition, ToolHandler) error   // duplicate name → error
    Invoke(ctx, name string, args map[string]any) (map[string]any, error)
    List() []ToolDefinition
}
```

Error classes: `tool_not_found`, `invalid_arguments`,
`invalid_tool_output`, `permission_denied`, `tool_timeout`,
`tool_crashed`.

## internal/workflow — loader & engine (spec 003)

**Owns**: parsing/validating workflow documents (all structural errors at
load time), step sequencing, transactional state mutation, error
policies (`abort` / `retry` / `fallback`), subgoals, durable suspension
on `interact` steps.
**Must not**: execute tool handlers itself or speak to a channel beyond
the FillRequest/FillOutcome contract.

```go
type Engine interface {
    Load(doc []byte) (WorkflowDefinition, error)   // full validation here
    RunStep(ctx, run *Run) (StepResult, error)     // one transition
}
```

Step kinds: `tool`, `interact`, `branch`, `subgoal`, `end`.

## internal/interact — channels (spec 004)

**Owns**: the channel contract, the per-fill Exchange state machine
(current field, attempt counts, confirmation, resume point), field-level
validation at capture time.
**Must not**: leak channel specifics (telephony, stdin) into the
contract types.

```go
type Channel interface {
    BeginFill(ctx, FillRequest) error       // engine → channel
    // outcome delivered asynchronously:
    Outcomes() <-chan FillOutcome           // channel → engine
}
```

Outcomes: `completed(fields)`, `fill_failed(field)`, `user_declined`,
`fill_timeout`.

### internal/interact/ivr — IVR channel

**Owns**: mapping the Exchange machine onto calls: prompts, speech/DTMF
capture, re-prompts, confirmation readback, call-drop resume, inbound
vs. outbound initiation.
**Must not**: import any vendor SDK — it depends only on `IVRProvider`.

```go
type IVRProvider interface {
    PlaceCall(ctx, e164 string) (CallSession, error)
    AwaitInbound(ctx, code string) (CallSession, error)
}
type CallSession interface {
    Play(ctx, prompt Prompt) error
    Capture(ctx, mode CaptureMode) (Utterance, error)  // speech and/or DTMF
    End(ctx) error
}
```

`ivr/fake` implements `IVRProvider` in memory with scripted user
behavior; every 004 acceptance test runs against it.

### internal/interact/cli — stdin/stdout channel

**Owns**: the same prompt/validate/re-prompt/confirm loop over a
terminal instead of a call, used by the reference CLI binary so `jackdaw
run` is exercisable with no external service.

### internal/interact/web — HTTP-polling channel (spec 005)

**Owns**: the same Exchange machine again, this time answered by
`GET .../pending` + `POST .../answer` HTTP calls instead of a call or a
terminal — proving the `interact.Channel` contract channel-agnostic a
second time, with zero changes to that contract (FR-503).
**Must not**: know about HTTP itself — `internal/api` is the only
package that touches `net/http` on this path; the channel exposes plain
Go methods (`Pending(runID)`, `Answer(runID, field, value, declined)`)
that a handler calls into.

A field stops being "pending" the instant `Answer` accepts it, not
whenever the asking goroutine next wakes up to notice — `Answer` deletes
the entry itself, atomically with validating it. Getting this ordering
wrong was a real bug during development: a fast second answer could
observe the just-answered field as still pending and be delivered into
its (already-drained) channel, hanging forever with nothing left to
receive it. `go test -race` on `internal/interact/web` catches a
reintroduction of this class of bug; see `verification.md`.

## internal/api — HTTP surface for jackdaw-nest (spec 005)

**Owns**: request/response translation only — decode JSON, call straight
into `agent`/`workflow`/`tool`/the `web` channel, encode the result.
**Must not**: validate a workflow document, execute a step, or apply any
field-validation rule itself (FR-501) — every one of those calls into
the existing package that already owns it.

```
GET  /api/tools                    → registered tool definitions
POST /api/workflows/validate       → {valid, error?}                (workflow.Load)
POST /api/runs                     → {run_id}                       (agent.StartWithID, backgrounded)
GET  /api/runs/{id}                → run status/outputs/error
GET  /api/runs/{id}/events         → redacted transcript             (eventlog.Stream + Event.Redact)
GET  /api/runs/{id}/pending        → the field currently awaiting an answer, if any
POST /api/runs/{id}/answer         → deliver an answer for it
```

No authentication; CORS is permissive so the Vite dev server (a
different origin) can call it locally. This is a local test-harness
surface, never a hosted API (FR-508, spec 005 Non-Goals).

## jackdaw-nest — browser test harness (spec 005)

A Vite/React/TypeScript app that talks to nothing but `internal/api`: a
workflow document editor, a live transcript, a form for whatever
`interact` field is currently pending, a light/dark ASCII/BBS-styled
theme, and a session-artifact export (workflow + inputs + redacted
transcript, one JSON file). It re-implements no validation or execution
logic — see `docs/architecture.md` for how its pieces map onto FR-501
through FR-508.

## Dependency rule

`cmd → agent → workflow → {tool, interact}`; `interact/ivr → interact`;
`interact/cli → interact`; `interact/web → interact`; `api → {agent,
tool, workflow, interact/web}`; `jackdaw-nest → api` (over HTTP only —
no shared code). No package imports upward, and nothing outside
`interact/ivr` may mention telephony, nothing outside `internal/api`
may import `net/http` on the server side. A reviewer can check this
mechanically with `go list -deps`.
