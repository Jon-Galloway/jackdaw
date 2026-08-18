# Jackdaw

Jackdaw is a Go agent that pursues an operator-supplied goal by executing
a declarative workflow: it calls registered tools, and — when a step
needs information only a human has — pauses to fill a schema of fields
through a pluggable interaction channel (IVR by default) before
continuing. Every step transition, tool call, and human exchange is
recorded to an append-only, encrypted-at-rest event log, so any run is
replayable and any suspended run is durably resumable, across a dropped
call or a process restart.

**jackdaw-nest** is a browser test harness for the same agent: write or
paste a workflow document, drive its `interact` steps from a form
instead of a phone call, watch the event transcript fill in live, and
export the session as one artifact file.

## Repository layout

```
.memory/constitution.md   governing principles for this project
specs/                    spec-001…005 + plan.md (SpecKit)
docs/                     architecture documentation for reviewers
cmd/jackdaw/               CLI (run/resume/transcript/tools/validate/serve)
internal/                 agent, tool, workflow, interact (+ivr/cli/web), api, eventlog, schema
jackdaw-nest/              browser test harness (React/TypeScript)
```

Start with `docs/architecture.md` for the shape of the system, then
`docs/getting-started.md` to run it.

## Quick start

```sh
# build and try the CLI against a bundled example tool
go build ./...
go test ./...
go run ./cmd/jackdaw tools

# run the full browser test harness (two terminals)
go run ./cmd/jackdaw serve
cd jackdaw-nest && npm install && npm run dev
```

See `docs/getting-started.md` for a walkthrough, including driving a
workflow's `interact` step end to end from jackdaw-nest.

## Specs & governance

This project follows [SpecKit](https://github.com/github/spec-kit)
discipline: every capability starts as a spec under `specs/` (WHAT and
WHY, checked against `.memory/constitution.md`), then a plan
(`specs/plan.md`, HOW), then implementation with contract tests written
from the spec's acceptance scenarios first. `docs/verification.md` is
the checklist tying each requirement back to a concrete, re-runnable
check — not just a claim.

| Spec | Covers |
|---|---|
| [001](specs/spec-001-agent-core.md) | Agent run lifecycle, event log, replay/resume |
| [002](specs/spec-002-tool-registry.md) | Tool registration, validation, fail-closed execution |
| [003](specs/spec-003-workflow-engine.md) | Workflow documents, step engine, error policies |
| [004](specs/spec-004-ivr-interaction.md) | Channel contract & IVR schema filling |
| [005](specs/spec-005-test-harness-ui.md) | jackdaw-nest browser test harness |

## Status

All five specs are Approved and implemented; see `specs/plan.md`
"Definition of Done" and `docs/verification.md` for what's been verified
and how to re-verify it yourself.
