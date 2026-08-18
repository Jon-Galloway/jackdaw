# Implementation Plan — Jackdaw Go Agent

**Input specs**: 001–005 | **Constitution**: `.memory/constitution.md` v1.1.0
**Status**: Implemented (2026-08-15) — all six phases complete, see
Definition of Done.

## Constitution Gate

- Library-first (Art. I): each capability its own package, thin `cmd/`
  binary; `internal/api` owns request/response translation only, no
  workflow logic — PASS
- CLI & contracts (Art. II): `jackdaw` CLI + `jackdaw serve` HTTP surface
  + fake channel/provider, all driving the same library code — PASS
- Test-first (Art. III): contract tests enumerated below, written first — PASS
- Simplicity (Art. V): no plugin system, files as workflow store, plain
  encrypted files for events (no database dependency), no client-side
  reimplementation of server validation/execution logic — PASS
- Accessible interfaces (Art. IX): `jackdaw-nest` meets WCAG 2.1 AA in
  both themes, verified by an automated `jest-axe` check per screen, not
  by inspection — PASS

## Technical Context

- **Language**: Go 1.23, standard library first
- **Persistence**: no database — one append-only, AES-GCM-encrypted-at-rest
  JSONL file per run (`internal/eventlog`), and one atomically-written
  JSON file per parked interact exchange (`internal/interact`'s
  `FileExchangeStore`). Simpler than a SQL store for this shape of data
  and drops an external dependency (Art. V); replayable per Article VI.
- **Schemas**: a small JSON-Schema-flavored subset implemented directly
  in `internal/schema` (types, required, enum, range, length, pattern) —
  not a full draft 2020-12 implementation, chosen to avoid an external
  validation library for the constrained shape tool I/O actually needs.
- **Workflow documents**: YAML (`gopkg.in/yaml.v3`), validated fully at
  load time by `internal/workflow.Load`.
- **jackdaw-nest**: Vite + React + TypeScript, no UI component library
  (Art. V) — the ASCII/BBS look is plain CSS custom properties and a
  system monospace font stack, no external fonts or icon sets. Testing
  is Vitest + Testing Library + `jest-axe`. State sync with the backend
  is plain polling (`GET /api/runs/{id}/...` every ~400ms while a run is
  active), not a websocket — the simplest thing that satisfies FR-502
  for a local test harness.

## Package Layout

```
jackdaw/
├── cmd/jackdaw/          # CLI + serve: run, resume, transcript, tools, validate, serve
├── internal/agent/          # spec 001 — run lifecycle, event log, results
├── internal/tool/           # spec 002 — registry, validation, permissions
├── internal/workflow/       # spec 003 — document loading, engine, state
├── internal/interact/       # spec 004 — channel contract, exchange state
│   ├── ivr/                 #           IVR channel + provider interface
│   │   └── fake/            #           in-memory provider for tests
│   ├── cli/                 #           stdin/stdout channel (reference binary)
│   └── web/                 # spec 005 — HTTP-polling channel for jackdaw-nest
├── internal/api/             # spec 005 — HTTP surface jackdaw-nest talks to
├── jackdaw-nest/             # spec 005 — React browser test harness
└── docs/                    # architecture verification documents
```

## Phases

### Phase 0 — Contracts & failing tests (Art. III)

1. Define Go interfaces: `tool.Registry`, `workflow.Engine`,
   `interact.Channel`, `agent.EventStore`.
2. Write contract tests straight from each spec's acceptance scenarios
   (001-AS1…4, 002-AS1…5, 003-AS1…5, 004-AS1…6). All red.

### Phase 1 — Tool registry (spec 002)

Registration, dual-direction schema validation, permission gating, panic
recovery, timeouts, event emission. Green 002 tests.

### Phase 2 — Agent core + event log (spec 001)

Run lifecycle, encrypted JSONL event store, replay/resume, CLI skeleton.
Green 001 tests.

### Phase 3 — Workflow engine (spec 003)

Document loader with full load-time validation; step executors for
`tool`, `branch`, `end`; transactional state; error policies; then
`subgoal`; then durable suspension for `interact`. Green 003 tests.

### Phase 4 — Interaction & IVR (spec 004)

Channel contract; exchange state machine (field iteration, retries,
confirmation, resume); CLI test channel; IVR channel over the
`IVRProvider` interface with the fake provider. Green 004 tests.

### Phase 5 — Integration & docs verification

End-to-end test: workflow with tool steps + IVR fill (fake provider) run
from the CLI, killed and resumed mid-fill. Reconcile `docs/` against the
built system; every docs claim must be checkable.

### Phase 6 — jackdaw-nest browser test harness (spec 005)

`internal/interact/web`: a second `interact.Channel` implementation
proving the spec 004 contract channel-agnostic a second time, over HTTP
polling instead of a phone call. `internal/api`: a thin HTTP surface
(`jackdaw serve`) over the existing `agent`/`workflow`/`tool` stack — no
business logic duplicated client-side. `jackdaw-nest`: a Vite/React/
TypeScript app (workflow editor, live transcript, interact-field forms,
session-artifact export, light/dark ASCII/BBS theme) that talks to
nothing but that HTTP surface. Green 005 acceptance scenarios; an
automated accessibility check (`jest-axe`) on every screen per
Constitution Art. IX.

## Risks

- **Suspension correctness** (engine ↔ channel handoff) is the riskiest
  seam → covered first by 003-AS3 and 004-AS4 before any provider work.
- **Real IVR provider** (Twilio et al.) is deliberately out of plan; the
  fake proves the interface. Adapter lands as a follow-up spec.
- **Concurrent field delivery** (spec 005): the `web` channel's
  poll/answer rendezvous had a real race — a fast second `Answer` call
  could land in an already-drained channel and hang its sender forever.
  Fixed by making `Answer` atomically consume the pending entry under
  the same lock that validates it (`internal/interact/web/web.go`), not
  as a side effect the asker gets around to later; caught by
  `go test -race`, not by inspection.

## Definition of Done

All acceptance-scenario tests green; `go vet` and race detector clean;
`docs/verification.md` checklist fully checkable against the code.

**Result**: `go build ./...`, `go vet ./...`, and `go test -race ./...`
all pass across all nine Go packages; every acceptance scenario in specs
001–005 has a named test (see `docs/verification.md` for the mapping).
The CLI (`cmd/jackdaw`) was smoke-tested end to end: `run` against a
tool-only workflow, `run` against an interact workflow over the `cli`
channel, `transcript` showing the full documented event sequence, and
`resume` on an already-finished run returning the stored result
idempotently without re-invoking tools. `jackdaw serve` was smoke-tested
end to end against the compiled binary: tool listing, workflow
validation, a tool-only run, and a full `interact` run driven purely
through `/api/runs/*` (start → poll pending → answer × 4, including a
`confirm` field) to an `achieved` result with a correctly redacted
transcript. `jackdaw-nest`'s own test suite (15 tests: components, the
theme hook, the artifact builder, and a full-app integration test
against a mocked API) and `npm run build`/`npm run lint` are clean; every
rendered screen passes an automated `jest-axe` accessibility check.
