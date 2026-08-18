import type {
  PendingResponse,
  RunResult,
  StartRunResponse,
  ToolDefinition,
  TranscriptEvent,
  ValidateResult,
} from './types'

async function asJSON<T>(res: Response): Promise<T> {
  const body = await res.json().catch(() => ({}))
  if (!res.ok && res.status !== 200) {
    const message = typeof body === 'object' && body && 'error' in body ? String((body as { error: unknown }).error) : res.statusText
    throw new Error(message)
  }
  return body as T
}

export function listTools(): Promise<ToolDefinition[]> {
  return fetch('/api/tools').then(asJSON<ToolDefinition[]>)
}

export function validateWorkflow(workflow: string): Promise<ValidateResult> {
  return fetch('/api/workflows/validate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ workflow }),
  }).then(asJSON<ValidateResult>)
}

export function startRun(workflow: string, goal: string, inputs: Record<string, unknown>): Promise<StartRunResponse> {
  return fetch('/api/runs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ workflow, goal, inputs }),
  }).then(asJSON<StartRunResponse>)
}

export function getRun(runId: string): Promise<RunResult> {
  return fetch(`/api/runs/${encodeURIComponent(runId)}`).then(asJSON<RunResult>)
}

export function getEvents(runId: string): Promise<TranscriptEvent[]> {
  return fetch(`/api/runs/${encodeURIComponent(runId)}/events`).then(asJSON<TranscriptEvent[]>)
}

export function getPending(runId: string): Promise<PendingResponse> {
  return fetch(`/api/runs/${encodeURIComponent(runId)}/pending`).then(asJSON<PendingResponse>)
}

export function answer(runId: string, field: string, value: string, declined = false): Promise<{ ok: boolean }> {
  return fetch(`/api/runs/${encodeURIComponent(runId)}/answer`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ field, value, declined }),
  }).then(asJSON<{ ok: boolean }>)
}
