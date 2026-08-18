# Spec 003 — Workflow Engine

**Status**: Approved (2026-08-15)
**Constitution check**: Articles I, III, V, VI, VIII
**Depends on**: 001, 002 | **Depended on by**: 004

## Purpose

Define the workflow model the agent executes: an ordered graph of steps
that call tools, collect information from the user, branch on state, and
declare when the run's goal is achieved. Workflows may embed additional
goals or requested activities — e.g., "use the IVR service to fill the
`claim` schema, then continue".

## User Scenarios

### Primary story

An author defines a workflow as a declarative document: named steps, each
of one kind (`tool`, `interact`, `branch`, `subgoal`, `end`), wired by
transitions. The engine walks the graph, maintaining a typed state bag;
each step reads inputs from state and writes outputs back to state. When
an `interact` step needs user-supplied fields, the engine suspends the
run durably until the interaction channel (spec 004) delivers them.

### Acceptance scenarios

1. **Given** a linear workflow of three tool steps, **when** run, **then**
   steps execute in order, each seeing the accumulated state of its
   predecessors, and the run ends `achieved` with the declared outputs.
2. **Given** a `branch` step on a state field, **when** the field matches
   a case, **then** only that case's target step executes next.
3. **Given** an `interact` step requiring fields `{date, party_size}`,
   **when** the engine reaches it, **then** the run suspends, a fill
   request is handed to the interaction channel, and on completion the
   validated fields appear in state and the next step runs.
4. **Given** a `subgoal` step ("collect payment details"), **when**
   executed, **then** its inner steps run to the subgoal's completion
   condition before the outer workflow continues; failure of the subgoal
   follows the step's error policy.
5. **Given** a tool step that fails and declares `retry: 2, backoff`,
   **when** the tool errors, **then** it is retried up to twice before
   the error policy escalates.

### Edge cases

- Workflow document with an unreachable step or a transition to a
  nonexistent step → rejected at load time with a validation report; it
  never starts.
- Cycle without an exit condition → rejected at load time.
- Step writes a state key it did not declare → runtime error, run
  aborts (state writes are declared, per determinism).
- Suspended run whose interaction expires (spec 004 timeout policy
  exhausted) → engine applies the step's error policy as if the step
  failed.

## Functional Requirements

- **FR-301**: A workflow MUST be expressible as a declarative document
  (versioned schema) containing: metadata, goal/completion condition,
  input declarations, output declarations, steps, transitions.
- **FR-302**: Step kinds MUST include at minimum: `tool` (invoke a
  registered tool), `interact` (fill schema fields via a channel),
  `branch` (route on state), `subgoal` (nested goal with own completion
  condition), `end` (terminal, declares result status).
- **FR-303**: Every non-terminal step MUST have an error policy — one of
  `abort`, `retry(n, backoff)`, `fallback(step)` — with `abort` the
  default.
- **FR-304**: The engine MUST validate a workflow document fully at load
  time: schema conformance, step reachability, transition integrity,
  declared state reads/writes, referenced tools exist in the registry.
- **FR-305**: All state mutations MUST be declared per step and applied
  transactionally: a failed step leaves state exactly as it found it.
- **FR-306**: On an `interact` step the engine MUST suspend the run
  durably (survives restart) and resume automatically when the channel
  delivers the completed fields.
- **FR-307**: The completion condition MUST be machine-evaluated over
  state; `end` steps assert it, and an `achieved` result with an
  unsatisfied condition is impossible.
- **FR-308**: Given the same workflow, inputs, tool results, and user
  answers (replayed from the event log), the engine MUST reproduce the
  identical sequence of step transitions (Article VI).

## Key Entities

- **WorkflowDefinition** — the validated declarative document.
- **Step** — kind, input/output declarations, error policy, transitions.
- **StateBag** — the run's typed key-value state; every key declared by
  the workflow's inputs or some step's outputs.
- **Suspension** — durable record that a run is parked on an `interact`
  step: run ID, step ID, requested schema, channel, deadline.
- **CompletionCondition** — predicate over the StateBag defining goal
  achievement.

## Non-Goals

- Parallel step execution (single active step per run in v1; revisit
  with justification per Article V).
- Workflow authoring UI; documents are files in v1.

## Review Checklist

- [x] Load-time vs. runtime failure separation is explicit
- [x] Suspension/resume behavior fully specified before 004 builds on it
- [x] No `[NEEDS CLARIFICATION]` markers remain
