# Spec 004 — Interaction Channels & IVR Schema Filling

**Status**: Approved (2026-08-15)
**Constitution check**: Articles II, VI, VIII
**Depends on**: 001, 003 | **Depended on by**: —

## Purpose

Define how the agent goes back and forth with a user to fill the fields
of a schema requested by an `interact` step, with IVR (telephony
voice/DTMF) as the first concrete channel. The engine asks the channel to
"fill this schema for this run"; the channel owns the conversation
(prompting, re-prompting, confirmation) and returns validated fields.

## User Scenarios

### Primary story

A workflow reaches an `interact` step needing
`{appointment_date: date, party_size: int (1–12), phone: e164}`.
The engine creates a fill request; the IVR channel places (or accepts) a
call, prompts the user field by field ("Say or enter the date you'd
like…"), validates each answer against the field's schema, re-prompts on
invalid or unclear input, confirms the collected values, and delivers the
completed field set back to the engine — which resumes the workflow.

### Acceptance scenarios

1. **Given** a fill request with three fields, **when** the user answers
   all three validly, **then** the channel returns a completed field set
   and the run resumes with those values in state.
2. **Given** an answer that fails a field's constraint (e.g., party size
   14 with max 12), **when** validation fails, **then** the channel
   re-prompts with the constraint explained, up to the field's retry
   limit.
3. **Given** a field's retry limit exhausted, **when** the last attempt
   fails, **then** the channel returns a `fill_failed` outcome naming the
   field, and the engine applies the step's error policy.
4. **Given** a call dropped mid-fill, **when** the user calls back (or is
   called back) within the suspension deadline, **then** the conversation
   resumes at the first unfilled field — already-confirmed fields are not
   asked again.
5. **Given** a user who says "cancel" / presses the abort key, **then**
   the channel returns `user_declined` and the engine applies the step's
   error policy.
6. **Given** the whole exchange, **then** every prompt and every answer
   (redacted where the schema marks fields `sensitive`) appears in the
   run's event log in order.

### Edge cases

- Ambiguous speech recognition → treated as invalid input: re-prompt,
  count against the field's retry limit.
- Fields marked `confirm: true` → channel reads the value back and
  requires explicit confirmation before the field counts as filled.
- Optional fields → user may skip ("press # to skip"); absent optional
  fields do not block completion.
- Suspension deadline passes with no completed fill → channel exchange
  is closed, engine sees `fill_timeout` (workflow error policy applies,
  per spec 003).

## Functional Requirements

- **FR-401**: The engine-to-channel contract MUST be channel-agnostic: a
  fill request (run ID, step ID, field schema with prompts/constraints/
  retry limits, deadline, locale) and a fill outcome (`completed(fields)`,
  `fill_failed(field)`, `user_declined`, `fill_timeout`). IVR is one
  implementation of this contract.
- **FR-402**: Each schema field MUST support: name, type (string, int,
  decimal, bool, date, time, enum, e164 phone, digits-of-length-n),
  constraints (range, pattern, enum values), prompt text, re-prompt text,
  required/optional, `confirm`, `sensitive`, retry limit.
- **FR-403**: The channel MUST validate every answer against the field
  schema at capture time; only validated, confirmed values are delivered
  to the engine.
- **FR-404**: The IVR channel MUST accept both speech and DTMF where the
  field type permits (digits, dates, enum menus), per field
  configuration.
- **FR-405**: Fill progress MUST be durable: a resumed exchange (new
  call, process restart) continues from the first unfilled field.
- **FR-406**: The IVR provider integration MUST sit behind a Go interface
  owned by this project (place call, play prompt, capture speech/DTMF,
  end call); no provider SDK types cross into the channel logic, so
  providers are swappable and the channel is testable with a fake.
- **FR-407**: All exchange events MUST be logged to the run's event log
  with `sensitive` fields redacted (stored values encrypted at rest,
  transcript shows placeholders).
- **FR-408**: Outbound vs. inbound initiation MUST be configurable per
  interact step: the agent may place the call or wait for the user to
  call a number with a reference code.

## Key Entities

- **FillRequest** — what the engine asks a channel to collect.
- **FieldSchema** — one field's type, constraints, prompts, and policies.
- **Exchange** — the durable conversation state for one fill request:
  filled fields, current field, attempt counts.
- **FillOutcome** — terminal channel result delivered back to the engine.
- **IVRProvider** — the project-owned interface a telephony vendor
  adapter implements.

## Non-Goals

- Natural-language free-form dialog or LLM-driven conversation; prompting
  is schema-driven and deterministic in v1.
- Channels beyond IVR and the CLI test channel (SMS, web forms) — the
  contract admits them, this spec does not deliver them.

## Review Checklist

- [x] Contract is expressible without any telephony concept (channel-agnostic)
- [x] Every outcome the engine can receive maps to spec 003 error handling
- [x] No `[NEEDS CLARIFICATION]` markers remain
