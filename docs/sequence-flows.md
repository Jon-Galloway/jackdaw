# Sequence Flows

The flows a reviewer must be able to trace through the code. Step
numbers reference the event kinds in `data-and-events.md`.

## Flow 1 — IVR schema fill inside a workflow

Workflow `book-table/v1` (see `data-and-events.md`) reaching the
`collect` interact step:

```
 Engine              Interact/Exchange           IVR Channel        IVRProvider          User
   │  reach `collect`        │                        │                 │                 │
   ├─ fill_requested ───────▶│ create Exchange        │                 │                 │
   ├─ write suspension row   │                        │                 │                 │
   │  (run parked, durable)  ├─ BeginFill ───────────▶│                 │                 │
   │                         │                        ├─ PlaceCall ────▶│── ring ────────▶│
   │                         │                        │◀─ CallSession ──│                 │
   │                         │   field: date          ├─ Play(prompt) ─▶│── "Which date?"▶│
   │                         │                        ├─ Capture ──────▶│◀─ "Friday" ─────│
   │                         │◀─ validate: OK         │                 │                 │
   │                         │   confirm:true         ├─ Play(readback)▶│── "Fri 21st?" ─▶│
   │                         │                        ├─ Capture ──────▶│◀─ "yes" ────────│
   │                         │  field_confirmed(date) │                 │                 │
   │                         │   field: party_size    ├─ Play ─────────▶│── "How many?" ─▶│
   │                         │                        ├─ Capture ──────▶│◀─ "fourteen" ───│
   │                         │◀─ validate: FAIL (>12) ├─ Play(reprompt)▶│── "Up to 12…" ─▶│
   │                         │   attempt 2/3          ├─ Capture ──────▶│◀─ "four" ───────│
   │                         │◀─ validate: OK         │                 │                 │
   │                         │   field: phone (DTMF)  ├─ Play ─────────▶│── "Enter #…" ──▶│
   │                         │                        ├─ Capture ──────▶│◀─ digits ───────│
   │                         │◀─ all fields filled    ├─ End call ─────▶│                 │
   │◀─ FillOutcome:          │                        │                 │                 │
   │   completed(fields)     │                        │                 │                 │
   ├─ delete suspension      │                        │                 │                 │
   ├─ merge fields → state (state_written)            │                 │                 │
   └─ next step: `book` (tool via registry)           │                 │                 │
```

Checkpoints for review:
- The Exchange, not the engine, owns prompting/retry/confirmation logic.
- Validation happens at capture time (FR-403); the engine only ever sees
  completed, valid fields.
- The suspension row exists for the whole call — the engine holds no
  goroutine hostage to the phone call.
- `phone` is `sensitive`: `answer_captured` logs a redaction marker.

## Flow 2 — Crash during the call, then resume

Same run; the agent process dies after `date` was confirmed:

```
 t0  date confirmed            → exchange_state in suspension row: {date: …}
 t1  agent process killed      → call drops; user hears disconnect
 t2  `jackdaw resume --run <id>`
       agent replays event log → state & step position reconstructed
       suspension row found    → Exchange rebuilt: date filled,
                                 current field = party_size, attempts reset per policy
       IVR channel re-initiates (outbound) or awaits callback w/ code (inbound)
 t3  call connects             → event: exchange_resumed(party_size)
       user is NOT asked for the date again (004-AS4)
 t4  remaining fields filled   → completed(fields) → run continues to `book`
```

Checkpoints for review:
- Resume is one mechanism for both crash-restart (001-AS3) and
  call-drop (004-AS4): reload suspension, continue at first unfilled
  field.
- Replay of the event log alone reproduces state and position — no other
  hidden state (FR-004, FR-308).

## Flow 3 — Failure escalation (compressed)

`book` tool errors twice with `retry: 2` → third failure escalates:
`step_failed(book, tool_timeout, policy=abort)` → transactional state
unchanged by the failed step → `run_finished(aborted, step=book)`.
The registry emitted one `tool_invoked`/`tool_completed` pair per
attempt, so the transcript shows all three attempts.

## Flow 4 — jackdaw-nest drives an interact step over HTTP (spec 005)

Same `collect` step as Flow 1, this time with `channel: web` and no
telephony at all — the browser is the "phone":

```
 Browser (jackdaw-nest)      internal/api           web.Channel          Engine
   │  POST /api/runs ───────▶│                          │                  │
   │◀─ 202 {run_id} ─────────│  agent.StartWithID       │                  │
   │                         │  (backgrounded) ────────────────────────────▶ reach `collect`
   │                         │                          │◀── Fill(req) ────┤ (blocks in the
   │                         │                          │                  │  background
   │  poll GET .../pending ─▶│── Pending(run_id) ──────▶│  ask(date)       │  goroutine)
   │◀─ {field: date, ...} ───│                          │  (blocked)       │
   │  user fills the form    │                          │                  │
   │  POST .../answer ──────▶│── Answer(run_id,date,v) ▶│  consumes        │
   │                         │                          │  pending +       │
   │                         │                          │  wakes ask()     │
   │  poll .../pending ─────▶│                          │  ask(confirm)    │
   │◀─ {field: date,         │                          │  (blocked)       │
   │    Confirm: true} ──────│                          │                  │
   │  POST .../answer "yes" ▶│─────────────────────────▶│  field filled    │
   │  … party_size, phone …  │                          │                  │
   │  poll GET /api/runs/id ▶│── getRun ────────────────────────────────────▶ completed(fields)
   │◀─ {status: achieved} ───│                                              → state_written →
   │                         │                                                book → notify → done
```

Checkpoints for review:
- `internal/api` never touches field validation, prompting, or retry
  logic — it only calls `web.Channel.Pending`/`Answer`, which run the
  exact same Exchange state machine as `ivr`/`cli` (FR-503).
- `Answer` consumes the pending entry atomically with validating it —
  see `verification.md` §8 for the deadlock this prevents.
- The browser never talks to `agent`/`workflow`/`tool` directly, only
  to `/api/*` — proven by `jackdaw-nest` having zero Go imports and
  `internal/api` being the only importer of `interact/web` outside its
  own tests.
- Reload the harness mid-fill and it resumes at the same pending field —
  the same durable-suspension mechanism as Flow 2, over `ExchangeStore`
  rather than a dropped call (FR-504).
