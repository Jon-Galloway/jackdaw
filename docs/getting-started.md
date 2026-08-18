# Getting Started

A hands-on walkthrough, not a reference — see `architecture.md` and
`components.md` for the design, `verification.md` for how each claim
below was checked.

## Prerequisites

- Go 1.23+
- Node 20+ / npm (only if you want jackdaw-nest, the browser harness)

## 1. Build and test

```sh
go build ./...
go vet ./...
go test -race ./...
```

All nine Go packages should build and pass, including the race detector.

## 2. Run a workflow from the CLI

`examples/hello.yaml` is the smallest possible workflow: one tool step,
no human interaction.

```sh
go run ./cmd/jackdaw run --workflow examples/hello.yaml --goal add --input a=3 --input b=4
```

```json
{ "run_id": "run-...", "status": "achieved", "outputs": { "sum": 7 } }
```

`examples/book-table.yaml` (the same document walked through in
`data-and-events.md` and `sequence-flows.md` Flow 1) has an `interact`
step over the `cli` channel — it will prompt you on stdin:

```sh
go run ./cmd/jackdaw run --workflow examples/book-table.yaml --goal book --input restaurant_id=rst-42
```

Answer the prompts (a date, `yes` to confirm it, a party size, a phone
number) and the run proceeds through `book` and `notify` to `achieved`.
Inspect what actually happened, redacted the same way a `sensitive`
field always is:

```sh
go run ./cmd/jackdaw transcript --run <run-id-from-above>
```

You'll see `arg_phone` rendered as `«redacted:arg_phone»` — the plaintext
is encrypted at rest and only ever reappears via `Event.Redact()`'s
placeholder in `answer_captured`/`tool_invoked` payloads, never in the
clear.

## 3. Run jackdaw-nest, the browser test harness

jackdaw-nest talks to nothing but a small HTTP API (`internal/api`) that
`jackdaw serve` exposes over the same `agent`/`workflow`/`tool` stack the
CLI uses — see `architecture.md`'s system diagram and spec
[005](../specs/spec-005-test-harness-ui.md).

**Development** (two terminals):

```sh
# terminal 1 — the API, on :8080 by default
go run ./cmd/jackdaw serve

# terminal 2 — Vite dev server, proxies /api to :8080
cd jackdaw-nest
npm install
npm run dev
```

Open the printed `http://localhost:5173` URL. The editor is pre-loaded
with the `book-table` workflow from `examples/book-table.yaml` (with
`channel: web` instead of `cli`). Click **Validate**, then **Start
simulation** — the transcript panel fills in live, and when the run
reaches the `collect` interact step, a form appears for whichever field
is currently pending (matching that field's type: a date picker, a
number input, the `confirm: true` readback as Yes/No buttons, and so
on). Answer each field and watch the run proceed through `book` and
`notify` to `achieved`.

Once a run reaches a terminal status, **Export artifact** downloads a
single JSON file — the workflow document, the inputs you supplied, and
the full redacted transcript — everything needed to understand or
replay the session later (spec 005 FR-505).

Try reloading the page mid-fill: the pending field comes back exactly
where you left it, never re-asking an already-confirmed field — the same
durable-suspension guarantee `book-table` gets over a dropped IVR call
(spec 004 FR-405), now over a browser disconnect (spec 005 FR-504).

**Single-process deployment**: build the frontend and point `jackdaw
serve` at it — one binary serves both the API and the UI:

```sh
cd jackdaw-nest && npm run build && cd ..
go run ./cmd/jackdaw serve --static jackdaw-nest/dist
```

**Accessibility & theme**: jackdaw-nest defaults to your OS light/dark
preference; the theme selector in the header (AUTO/DAY/NIGHT) overrides
it and persists the choice. Every screen is checked against WCAG 2.1 AA
by an automated test (`jest-axe`), not just eyeballed — see
`jackdaw-nest/src/App.test.tsx` and Constitution Article IX.

```sh
cd jackdaw-nest
npm run test    # component tests + accessibility checks
npm run lint    # oxlint
npm run build   # type-check + production build
```

## 4. Where to go next

- `architecture.md` — the shape of the system and its seams
- `components.md` — each package's owns/must-not
- `data-and-events.md` — state, event kinds, persistence, the full
  `book-table` workflow document annotated
- `sequence-flows.md` — four traced flows: IVR fill, crash/resume,
  failure escalation, and jackdaw-nest driving the same fill over HTTP
- `verification.md` — the checklist; re-run any command in it yourself
