// Mirrors the JSON shapes internal/api (Go) produces. Kept intentionally
// close to the wire format rather than re-modeled, since the harness must
// not reinterpret server state client-side (spec 005 FR-501).

export interface ToolField {
  Name: string
  Type: string
  Required: boolean
  Sensitive: boolean
  Enum: string[] | null
  Min: number | null
  Max: number | null
  MinLength: number | null
  MaxLength: number | null
  Pattern: string
}

export interface ToolDefinition {
  Name: string
  Description: string
  Input: { Fields: ToolField[] }
  Output: { Fields: ToolField[] }
  Permissions: string[] | null
}

export interface ValidateResult {
  valid: boolean
  error?: string
}

export interface StartRunResponse {
  run_id: string
}

export type RunStatus = 'running' | 'achieved' | 'not_achievable' | 'aborted' | 'suspended' | 'error'

export interface RunError {
  Step: string
  Class: string
  Message: string
}

export interface RunResult {
  run_id: string
  status: RunStatus
  outputs?: Record<string, unknown>
  error?: RunError | string
}

export interface TranscriptEvent {
  seq: number
  timestamp: string
  kind: string
  payload: Record<string, unknown>
}

export interface PendingField {
  RunID: string
  StepID: string
  Field: string
  Type: string
  Prompt: string
  Confirm: boolean
  Sensitive: boolean
  Attempt: number
  MaxAttempt: number
  EnumValues: string[] | null
}

export interface PendingResponse {
  pending: boolean
  field?: PendingField
}

// The exported session artifact (spec 005 FR-505): everything needed to
// understand and reproduce a run, in one file.
export interface SessionArtifact {
  jackdaw_artifact_version: 1
  exported_at: string
  workflow: string
  goal: string
  inputs: Record<string, unknown>
  result: RunResult | null
  transcript: TranscriptEvent[]
}
