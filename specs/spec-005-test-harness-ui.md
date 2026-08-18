# Spec 005 — jackdaw-nest Browser Test Harness

**Status**: Approved (2026-08-15)
**Constitution check**: Articles II, VI, VIII, IX
**Depends on**: 001, 003, 004 | **Depended on by**: —

## Purpose

Give a person authoring or reviewing a workflow a way to exercise Jackdaw
without a phone call or a terminal: a browser application, **jackdaw-nest**,
where they write or paste a workflow document, drive it field by field the
same way an IVR caller would, watch the agent's event log render live as a
transcript, and export the whole session — workflow, inputs, and outcome —
as a single artifact file. Execution is real, not mocked: jackdaw-nest talks
to the same `agent`/`workflow`/`tool` stack the CLI drives, over a new
`web` interaction channel that behaves like `cli`/`ivr` but answers over
HTTP instead of stdin or a phone line.

## User Scenarios

### Primary story

A workflow author pastes a YAML workflow document into jackdaw-nest,
supplies a goal and initial inputs, and starts a simulation. The harness
shows the run's event log filling in live, styled as a scrolling
terminal. When the run reaches an `interact` step, the harness renders a
form for the field currently being asked — matching that field's type and
constraints — the author answers it, and the run continues, exactly as it
would over IVR or the `cli` channel. When the run reaches a terminal
status, the author can export the workflow document, the inputs they
supplied, and the full transcript as one downloadable artifact file for
sharing or archival.

### Acceptance scenarios

1. **Given** a valid workflow document pasted into the editor, **when**
   the author clicks Validate, **then** the harness reports valid/invalid
   using the same validation `internal/workflow.Load` performs — no
   separate client-side validation logic.
2. **Given** a validated workflow with only `tool` steps, **when** the
   author starts a run, **then** the transcript fills in with each tool
   invocation's request/response and the run reaches a terminal status
   without further input.
3. **Given** a workflow with an `interact` step, **when** the run reaches
   that step, **then** the harness renders a field-appropriate prompt
   (text, number, boolean, enum, date), accepts an answer, shows
   validation errors and re-prompts inline on an invalid answer, and
   shows a confirmation readback when the field is `confirm: true`.
4. **Given** an in-progress run reaches a terminal status (`achieved`,
   `not_achievable`, or `aborted`), **then** the harness offers an export
   producing a single artifact file containing the workflow document, the
   inputs used, and the ordered, redacted event transcript.
5. **Given** the harness is reloaded (or the browser tab is closed and
   reopened) while a run is mid-`interact`, **when** the author returns
   and re-opens that run, **then** the harness shows the same pending
   field, not a re-ask of an already-confirmed one (durable suspension,
   spec 004 FR-405, over the `web` channel).
6. **Given** the harness in either light or dark mode, **then** every
   interactive element is keyboard-operable, has a visible focus state,
   and meets WCAG 2.1 AA contrast — verified by an automated accessibility
   check in the test suite, not by visual inspection alone.

### Edge cases

- Workflow document fails to load (schema error, unreachable step, unknown
  tool) → the harness shows the exact validation error message the
  backend produced; the run is never started.
- Author submits an answer that fails the field's constraint → inline
  re-prompt with the constraint explained, up to the field's retry limit;
  on exhaustion the harness shows `fill_failed` and the run's resulting
  error policy outcome.
- Author clicks "cancel" on a pending field → `user_declined` outcome,
  surfaced like any other terminal status.
- No pending field and no active run → export/answer actions are
  disabled, not silently ignored.

## Functional Requirements

- **FR-501**: jackdaw-nest MUST be a browser (React) application backed by
  a small HTTP API exposed by the `jackdaw` binary (`jackdaw serve`); it
  MUST NOT re-implement workflow loading, validation, execution, or field
  validation client-side — those stay server-side, in the existing
  `workflow`/`interact`/`tool` packages.
- **FR-502**: The API MUST expose: listing registered tools; validating a
  workflow document; starting a run (returning a run ID immediately, not
  after the run finishes or suspends); polling a run's status, outputs,
  and full event transcript; reading the field currently pending an
  answer (if any); and submitting an answer for that field.
- **FR-503**: A new `web` interaction channel MUST implement the
  `interact.Channel` contract from spec 004 (FR-401) with no changes to
  that contract, proving it channel-agnostic a second time. It MUST
  support the same per-field lifecycle as `ivr`: prompt, validate,
  re-prompt on invalid input up to the field's retry limit, confirmation
  readback when `confirm: true`, decline/cancel, and deadline timeout.
- **FR-504**: A run's `interact` progress MUST be durable across a browser
  disconnect the same way it is durable across a dropped IVR call
  (spec 004 FR-405): reloading the harness and resuming the same run
  resumes at the first unfilled field, never re-asking a confirmed one.
- **FR-505**: The harness MUST let the author export the current run as a
  single artifact file containing the workflow document, the inputs
  supplied, and the ordered event transcript with `sensitive` fields
  redacted exactly as the CLI's `transcript` command redacts them
  (spec 004 FR-407) — never the raw encrypted-at-rest values.
- **FR-506**: The harness MUST render in both a light and a dark theme,
  switchable by the user and defaulting to the operating system
  preference, with an explicit ASCII/box-drawing "BBS terminal" visual
  style. The visual style MUST be decorative only: no state or meaning
  may be conveyed by decorative characters or color alone (Constitution
  Art. IX).
- **FR-507**: Every interactive control MUST be reachable and operable by
  keyboard alone, have a visible focus indicator, use correct semantic
  HTML/ARIA roles, and meet WCAG 2.1 AA contrast in both themes. This
  MUST be checked by an automated accessibility test (e.g. axe), not left
  to manual review.
- **FR-508**: The API MUST require no authentication and MUST NOT be
  exposed beyond localhost by anything this spec delivers — it is a
  local development/test harness, not a hosted product (see Non-Goals).

## Key Entities

- **jackdaw-nest** — the React application: workflow editor, run
  console/transcript, interact-field form, theme toggle, artifact export.
- **Harness API** (`internal/api`, served by `jackdaw serve`) — the thin
  HTTP surface over `agent`/`workflow`/`tool`; owns no business logic of
  its own beyond request/response translation (Constitution Art. I).
- **web channel** (`internal/interact/web`) — the `interact.Channel`
  implementation the harness's `interact` steps run over.
- **Session artifact** — the exported bundle: workflow document + inputs
  + redacted transcript + terminal result, as one file.

## Non-Goals

- Authentication, multi-user access control, or any deployment topology
  beyond a single operator running `jackdaw serve` locally next to
  jackdaw-nest's dev server or static build.
- A visual/drag-and-drop workflow builder — the editor is a workflow
  document (YAML) editor, not a graphical designer.
- Real-time collaboration between multiple browser tabs on the same run
  beyond what durable suspension already provides (a second tab resuming
  the same run sees the same pending field; it does not stream live to
  a first tab).
- Replacing or extending the IVR channel — `web` is a sibling
  implementation of the same contract, delivered for the harness only.

## Review Checklist

- [x] Every capability the UI needs traces to an existing or newly
      specified backend contract — no client-side re-implementation of
      validation or execution logic
- [x] Accessibility (Art. IX) is a testable requirement (FR-507), not an
      aspiration
- [x] `web` channel changes nothing about the spec 004 `interact.Channel`
      contract
- [x] No `[NEEDS CLARIFICATION]` markers remain
