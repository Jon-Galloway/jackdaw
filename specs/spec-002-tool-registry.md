# Spec 002 — Tool Registry & Execution

**Status**: Approved (2026-08-15)
**Constitution check**: Articles I, II, III, VII
**Depends on**: 001 | **Depended on by**: 003

## Purpose

Define how tools are registered with the agent and how the agent invokes
them safely. A tool is any named capability with a declared input schema,
output schema, and permission set — e.g., "lookup customer", "send SMS",
"create ticket".

## User Scenarios

### Primary story

A developer registers a tool by providing its name, description, JSON
Schema for inputs and outputs, declared permissions, and a handler. The
workflow engine can then invoke the tool by name; the registry validates
arguments before the handler runs and validates the result before it is
returned to the workflow.

### Acceptance scenarios

1. **Given** a tool registered with an input schema, **when** it is
   invoked with conforming arguments, **then** the handler runs and its
   validated output is returned.
2. **Given** the same tool, **when** invoked with a missing required
   field or wrong type, **then** the handler is NOT called and the caller
   receives a validation error naming each offending field.
3. **Given** a tool name that was never registered, **when** invocation
   is attempted, **then** the registry returns a `tool_not_found` error
   (fail closed, per Article VII).
4. **Given** a tool whose handler exceeds its timeout, **when** invoked,
   **then** the invocation returns a timeout error and the handler's
   context is cancelled.
5. **Given** two tools registered under the same name, **then**
   registration of the second fails — duplicates are rejected, not
   overwritten.

### Edge cases

- Handler panics → recovered at the registry boundary, surfaced as a
  structured `tool_crashed` error (Article VI: errors are values).
- Handler returns output violating its own output schema → invocation
  fails with `invalid_tool_output`; the malformed data is never passed
  into workflow state.
- Registration after the agent has started serving runs → allowed, but
  takes effect only for steps not yet started.

## Functional Requirements

- **FR-201**: Registration MUST require: unique name, human description,
  input schema, output schema, permission tags, default timeout, handler.
  Incomplete registrations are rejected.
- **FR-202**: Every invocation MUST validate arguments against the input
  schema before the handler executes, and validate the handler's result
  against the output schema before returning it.
- **FR-203**: Invocation of an unregistered tool MUST fail closed with a
  structured error; there is no fallback or fuzzy matching.
- **FR-204**: The agent MUST be startable with an allowed-permissions
  set; a tool whose permission tags exceed that set can be registered but
  MUST refuse to execute (`permission_denied`).
- **FR-205**: Every invocation MUST be recorded in the run's event log:
  tool name, arguments, outcome (result / error class), duration.
  Fields marked `sensitive` in the schema are redacted in the log.
- **FR-206**: The registry MUST expose an enumeration (name, description,
  schemas, permissions) so operators and the CLI can list what the agent
  can do.
- **FR-207**: Tool handlers MUST receive a cancellable context carrying
  the run ID and step ID; the registry cancels it on timeout or run abort.

## Key Entities

- **ToolDefinition** — name, description, input schema, output schema,
  permission tags, default timeout.
- **ToolHandler** — the executable behind a definition (opaque to the
  registry beyond its contract).
- **Invocation** — one call: tool name, arguments, context, outcome.
- **PermissionTag** — coarse capability label (`net:outbound`,
  `telephony`, `data:write`, …) checked against the agent's allowed set.

## Non-Goals

- Dynamic tool discovery from remote catalogs.
- Sandboxing handler code beyond context cancellation and permission
  gating (handlers are trusted code compiled into the binary).

## Review Checklist

- [x] Every failure mode has a named error class
- [x] Schema validation is specified for both directions (in and out)
- [x] No `[NEEDS CLARIFICATION]` markers remain
