import type { RunResult, SessionArtifact, TranscriptEvent } from './types'

export function buildArtifact(
  workflow: string,
  goal: string,
  inputs: Record<string, unknown>,
  result: RunResult | null,
  transcript: TranscriptEvent[],
): SessionArtifact {
  return {
    jackdaw_artifact_version: 1,
    exported_at: new Date().toISOString(),
    workflow,
    goal,
    inputs,
    result,
    transcript,
  }
}

// Triggers a browser download of the artifact as a single JSON file
// (spec 005 FR-505). Kept as a thin wrapper so it's easy to swap for a
// different delivery mechanism without touching callers.
export function downloadArtifact(artifact: SessionArtifact) {
  const blob = new Blob([JSON.stringify(artifact, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `jackdaw-run-${artifact.result?.run_id ?? 'session'}.json`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}
