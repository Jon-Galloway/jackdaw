# Spec 001 — Agent Core

**Status**: Approved (2026-08-15)
**Constitution check**: Articles I, II, III, V, VI
**Depends on**: none | **Depended on by**: 002, 003, 004

## Purpose

Jackdaw is a Go agent that pursues a goal by executing a workflow. At
each step the agent may invoke a registered tool, request information from
the user (e.g., via an IVR service), or evaluate whether the goal is met.
This spec defines the agent's core behavior; tools, workflows, and IVR
interaction are specified in 002–004.

## User Scenarios

### Primary story

An operator starts the agent with a workflow definition and a goal
statement. The agent works through the workflow's steps, calling tools and
pausing for user input as required, and terminates with a structured
result: goal achieved (with outputs), goal not achievable (with reason),
or aborted (with the failing step and error).

### Acceptance scenarios

1. **Given** a valid workflow and reachable tools, **when** the agent
   runs, **then** it executes steps in the order the workflow dictates and
   exits with `achieved` and the workflow's declared outputs.
2. **Given** a workflow referencing an unregistered tool, **when** the
   agent reaches that step, **then** it exits with `aborted`, naming the
   step and the missing tool, and executes no further steps.
3. **Given** an agent killed mid-workflow, **when** it is restarted with
   the same run ID, **then** it resumes from the last recorded step
   without re-executing completed steps' side effects.
4. **Given** any completed run, **when** the operator requests the run
   transcript, **then** every step transition, tool call (with arguments
   and result), and user exchange is present in order with timestamps.

### Edge cases

- Goal already satisfied by the workflow's inputs → exit `achieved`
  without executing tool steps whose outputs are unneeded.
- Context cancelled (operator abort, deadline) → agent stops at the next
  step boundary, records `aborted`, and releases any held resources.
- Two concurrent runs of the same workflow → fully isolated state; no
  shared mutable data between runs.

## Functional Requirements

- **FR-001**: The agent MUST accept a workflow definition, a goal, and
  initial inputs, and produce a terminal result of exactly one of:
  `achieved`, `not_achievable`, `aborted`.
- **FR-002**: The agent MUST only interact with the outside world through
  two seams: the tool registry (spec 002) and interaction channels
  (spec 004). No direct network or file side effects from the core.
- **FR-003**: The agent MUST persist an append-only event log per run
  (step entered, tool invoked, tool result, user prompt, user answer,
  terminal result) sufficient to replay the run deterministically.
- **FR-004**: The agent MUST be resumable: given a run ID and the event
  log, it reconstructs state and continues from the first incomplete step.
- **FR-005**: The agent MUST enforce per-run and per-step timeouts
  supplied by the workflow, defaulting to values set at agent start.
- **FR-006**: The agent MUST be operable headlessly from a CLI: start a
  run, resume a run, inspect a run's transcript, list registered tools —
  each producing JSON on stdout.
- **FR-007**: A step failure MUST NOT crash the agent process; it is
  captured as an event and handled per the workflow's error policy
  (spec 003, FR-303).

## Key Entities

- **Run** — one execution of a workflow toward a goal: run ID, workflow
  reference, goal, inputs, status, event log.
- **Goal** — operator-stated objective plus a machine-checkable
  completion condition (required output fields present / predicate over
  workflow state).
- **Event** — immutable record: run ID, sequence number, timestamp, kind,
  payload.
- **Result** — terminal status plus outputs or a structured error.

## Non-Goals

- Multi-agent coordination, LLM planning, or dynamic workflow synthesis.
- A network API surface (CLI-first per Article II; a server can wrap the
  library later).

## Review Checklist

- [x] No implementation detail (Go types, packages) in this spec
- [x] All FRs testable via acceptance scenarios
- [x] No `[NEEDS CLARIFICATION]` markers remain
