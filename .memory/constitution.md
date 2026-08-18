# Jackdaw Constitution

Governing principles for all specification and implementation work in this
project. Every spec, plan, and code change MUST be checked against this
document. Amendments require a version bump and a dated entry in the
amendment log at the bottom.

## Article I — Library-First

Every capability (tool registry, workflow engine, IVR channel, schema
filling) is built as a standalone Go package under `internal/` or `pkg/`
with a clear public surface. The agent binary is a thin composition of
libraries; no business logic lives in `main`.

## Article II — CLI & Contract Interface

Every package exposes its behavior through a testable interface, and the
agent as a whole is drivable from the command line (text in / structured
JSON out) so any workflow can be exercised without a live IVR provider.
External integrations (IVR, tools) sit behind Go interfaces defined in
this repository — never behind vendor SDK types.

## Article III — Test-First (non-negotiable)

Contract and integration tests are written from the spec and MUST fail
before implementation begins. A feature is complete only when its spec's
acceptance scenarios are covered by passing tests. Red → Green → Refactor.

## Article IV — Specification Discipline

- Specs live in `specs/` and describe WHAT and WHY, never HOW.
- Implementation detail (Go types, package layout, frontend framework
  choices) belongs in plans and in `docs/`, not in specs.
- Ambiguities are marked `[NEEDS CLARIFICATION: …]` and MUST be resolved
  before a plan is approved.
- `docs/` MUST always contain enough architecture documentation for a
  reviewer to verify the implementation matches the specs without reading
  the source first.

## Article V — Simplicity & Anti-Abstraction

Start with the fewest moving parts that satisfy the spec. No speculative
plugin systems, no more than three top-level packages per feature at the
outset, no wrapper layers around the standard library, no UI component
frameworks or build tooling beyond what the chosen stack needs out of the
box. Complexity beyond this requires written justification in the plan.

## Article VI — Determinism & Observability

Workflow execution MUST be replayable: every step transition, tool call,
and human-interaction exchange is recorded as a structured event. Given
the same event log, the engine reproduces the same state. All errors are
values (no panics across package boundaries); every external call has a
timeout and a context.

## Article VII — Safety of Tool Execution

Tools run only if registered, only with arguments validated against their
declared schema, and only within the permissions declared at registration.
Unregistered or schema-invalid calls fail closed with a structured error
returned to the caller — never silently dropped, never executed "best
effort".

## Article VIII — Human Interaction Is a First-Class Step

User interaction (IVR, CLI, or browser) is modeled as a workflow step with
a schema of fields to fill, not as ad-hoc I/O. The engine treats "waiting
on a human" as a durable, resumable state that survives process restart.

## Article IX — Accessible & Legible Interfaces

Any interface a human directly operates (including the browser-based test
harness) MUST meet WCAG 2.1 AA: sufficient color contrast in every theme
it ships, full keyboard operability, visible focus states, and correct
semantic/ARIA structure for assistive technology. Visual style choices
(e.g. a monospace/ASCII aesthetic) MUST NOT come at the expense of this —
decorative characters and box-drawing are supplementary, never the sole
carrier of meaning or state.

---

**Version**: 1.1.0 | **Ratified**: 2026-08-14

## Amendment Log

- 1.0.0 (2026-08-14) — Initial ratification as the Auditorium Constitution.
- 1.1.0 (2026-08-15) — Project renamed Auditorium → Jackdaw. Added Article IX
  (Accessible & Legible Interfaces) ahead of the jackdaw-nest browser test
  harness. Article VIII broadened from "IVR" to "IVR, CLI, or browser".
