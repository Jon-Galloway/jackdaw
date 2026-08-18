# Jackdaw — Architecture Overview

Jackdaw is a Go agent that pursues an operator-supplied goal by
executing a declarative workflow. It has exactly two seams to the outside
world: **registered tools** (things the agent can do) and **interaction
channels** (ways the agent can talk to a human, IVR first). Everything
else is deterministic, event-logged, and replayable. A browser test
harness, **jackdaw-nest**, drives the same agent over a third
channel (`web`) and a thin HTTP surface — it adds no execution logic of
its own (spec 005).

Specs: `../specs/spec-001…005`. Governance: `../.memory/constitution.md`.

## System diagram

```
        ┌──────────────────────┐        ┌──────────────────────────────┐
        │  cmd/jackdaw (CLI)   │        │  jackdaw-nest (React, spec005)│
        │ run · resume ·       │        │  editor · transcript ·        │
        │ transcript · tools   │        │  interact form · export       │
        └──────────┬───────────┘        └───────────────┬────────────────┘
                   │                                    │ HTTP (/api/*)
                   │                     ┌───────────────▼────────────────┐
                   │                     │  internal/api (spec 005)       │
                   │                     │  request/response translation  │
                   │                     │  only — no logic of its own    │
                   │                     └───────────────┬────────────────┘
                   └────────────────────┬─────────────────┘
                                        │
                 ┌───────────────────────▼──────────────────────┐
                 │            internal/agent  (spec 001)        │
                 │   run lifecycle · goal check · results       │
                 │            append-only event log             │
                 └──────┬───────────────────────────────┬───────┘
                        │                               │
        ┌───────────────▼────────────┐    ┌─────────────▼─────────────┐
        │ internal/workflow (003)    │    │  event store (JSONL,       │
        │ loader · engine · state    │    │  encrypted at rest)       │
        └──────┬──────────────┬──────┘    └───────────────────────────┘
               │              │ suspend / resume
   invoke      │              │ (FillRequest / FillOutcome)
        ┌──────▼──────┐  ┌────▼─────────────────────────────────────┐
        │ internal/   │  │ internal/interact (004)                  │
        │ tool (002)  │  │ channel contract · exchange              │
        │ registry    │  │  ├─ cli channel (testing)                │
        │ validation  │  │  ├─ web channel (spec 005, HTTP-polling) │
        │ permissions │  │  └─ ivr channel                          │
        └──────┬──────┘  │      └─ IVRProvider iface ───▶ telephony │
               │         └──────────────────────────────  vendor────┘
        ┌──────▼──────┐                                    adapter
        │ tool        │
        │ handlers    │──▶ external services
        └─────────────┘
```

## Core loop

1. **Load & validate** — the workflow document is fully validated before
   a run starts (schema, reachability, transition integrity, declared
   state reads/writes, referenced tools exist). Invalid documents never
   execute.
2. **Step execution** — the engine holds a single active step per run.
   `tool` steps go through the registry (args validated in, results
   validated out); `branch` routes on state; `subgoal` recurses with its
   own completion condition; `end` asserts the goal's completion
   condition.
3. **Human-in-the-loop** — an `interact` step produces a **FillRequest**
   (the schema of fields to collect) and durably **suspends** the run.
   The channel (IVR) owns the conversation: prompt, validate, re-prompt,
   confirm, per field. On a terminal **FillOutcome** the engine resumes
   the run — success merges fields into state; failure/timeout/decline
   routes into the step's error policy.
4. **Termination** — exactly one of `achieved` (completion condition
   holds), `not_achievable`, or `aborted` (with failing step and error).

## Load-bearing decisions

| Decision | Why | Verified by |
|---|---|---|
| Append-only event log; replay reproduces the run | Determinism & audit (Art. VI) | 001-FR-003/004, `verification.md` §2 |
| Fail-closed tool execution (registration + schema + permission) | Safety (Art. VII) | 002-FR-202/203/204 |
| Suspension is durable state, not an in-process wait | Resumability across restarts (Art. VIII) | 003-FR-306, 004-FR-405 |
| Channel contract is telephony-free; IVR is one implementation | Testability, swappable vendors (Art. II) | 004-FR-401/406 |
| One validation stack (JSON Schema) for tools and interact fields | Simplicity (Art. V) | plan.md Technical Context |
| `internal/api` translates requests only; no workflow logic re-implemented client-side | Single source of truth for execution (Art. I, V) | 005-FR-501 |
| `web` channel proves `interact.Channel` a second, non-telephony way with zero contract changes | Channel-agnosticism actually holds (Art. II) | 005-FR-503 |

## What Jackdaw is not (v1)

No LLM planning, no parallel steps, no dynamic tool discovery, no
free-form dialog. The one network API that exists (`internal/api`, spec
005) is a local, unauthenticated test-harness surface for jackdaw-nest —
not a hosted product API (005-FR-508). Each exclusion is recorded in the
relevant spec's Non-Goals and requires a new spec to change.

## Reading order for reviewers

1. This file — the shape and the seams.
2. `components.md` — each package's responsibility and public surface.
3. `data-and-events.md` — state, event kinds, persistence.
4. `sequence-flows.md` — the IVR fill, resume-after-crash, failure
   escalation, and jackdaw-nest-over-HTTP walks.
5. `verification.md` — the checklist tying code back to specs.

Or skip straight to `getting-started.md` to run the system yourself
before reading further.
