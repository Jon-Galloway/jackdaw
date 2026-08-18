# Data Model, Events & Persistence

## State bag

Each run owns a `StateBag`: a flat, typed key-value map. Every key is
declared — either a workflow input or some step's declared output.
Undeclared writes are runtime errors (spec 003 edge case). Step
mutations are transactional: a failed step leaves the bag untouched
(FR-305).

## Event log (the source of truth)

Append-only, per run, persisted to an encrypted-at-rest JSONL file (see
Storage summary below). Replaying a run's events
reconstructs its exact state and step position (FR-003/004, FR-308) —
resume, transcript, and audit are all reads of this one log.

| Kind | Payload (summary) | Emitted by |
|---|---|---|
| `run_started` | workflow ref+version, goal, inputs | agent |
| `step_entered` | step ID, kind | engine |
| `tool_invoked` | tool, args (redacted) | registry |
| `tool_completed` | result (redacted) / error class, duration | registry |
| `state_written` | step ID, keys written | engine |
| `fill_requested` | step ID, field names, channel, deadline | engine |
| `prompt_played` | field, attempt # | channel |
| `answer_captured` | field, valid?, value (redacted if sensitive) | channel |
| `field_confirmed` | field | channel |
| `exchange_resumed` | resume point (first unfilled field) | channel |
| `fill_completed` | outcome kind (+ failed field if any) | channel |
| `step_completed` / `step_failed` | step ID, error class, policy applied | engine |
| `run_finished` | `achieved` \| `not_achievable` \| `aborted`, outputs/error | agent |

Events carry `(run_id, seq, timestamp, kind, payload)`; `seq` is a gapless
per-run sequence enforced by the store.

## Redaction & sensitive fields

Any schema field marked `sensitive` (tool I/O or interact fields) is
stored encrypted and rendered as `«redacted:<field>»` in transcripts
(FR-205, FR-407). Redaction happens at event-append time — plaintext
sensitive values never reach the log.

## Suspensions

Parking a run on an `interact` step writes one `suspensions` row:

```
run_id · step_id · fill_request (JSON) · exchange_state (JSON) · deadline
```

`exchange_state` holds filled+confirmed fields, current field, and
attempt counts — this is what makes call-drop resume (004-AS4) and
process-restart resume (001-AS3) the same mechanism: reload the row,
continue at the first unfilled field. The row is deleted on fill outcome;
a sweeper turns past-deadline rows into `fill_timeout` outcomes.

## Workflow documents

YAML, validated against a versioned schema at load (FR-301/304). Shape:

```yaml
workflow: book-table/v1
goal:
  description: "Book a table and confirm by SMS"
  complete_when: { all_present: [booking_ref, sms_sid] }
inputs: { restaurant_id: string }
outputs: [booking_ref]
steps:
  - id: collect
    kind: interact
    channel: ivr
    fields:
      - { name: date, type: date, prompt: "Which date?", confirm: true }
      - { name: party_size, type: int, min: 1, max: 12, retries: 3,
          prompt: "How many people?" }
      - { name: phone, type: e164, sensitive: true, prompt: "Your number?" }
    next: book
  - id: book
    kind: tool
    tool: restaurant.book
    args_from: [restaurant_id, date, party_size]
    writes: [booking_ref]
    on_error: { mode: retry, retry_count: 2, backoff: exponential }
    next: notify
  - id: notify
    kind: tool
    tool: sms.send
    args_from: [phone, booking_ref]
    writes: [sms_sid]
    next: done
  - id: done
    kind: end
    status: achieved
```

## Storage summary

Persistence is plain files, not a database (Constitution Art. V — the
implementation uses no external database dependency): one append-only,
AES-GCM-encrypted-at-rest JSONL file per run under `events/` (the event
log), and one atomically-written JSON file per parked `(run_id, step_id)`
under `exchanges/` (the suspension/exchange state). Workflow documents
are files on disk; tool definitions live in code (compiled-in
registrations). Nothing else is persisted.
