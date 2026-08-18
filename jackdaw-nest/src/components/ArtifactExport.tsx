import { buildArtifact, downloadArtifact } from '../artifact'
import type { RunResult, TranscriptEvent } from '../types'

interface Props {
  workflow: string
  goal: string
  inputs: Record<string, unknown>
  result: RunResult | null
  transcript: TranscriptEvent[]
}

// Lets the author export the workflow document, inputs, and redacted
// transcript as one artifact file once a run reaches a terminal status
// (spec 005 FR-505). Disabled while a run is still in flight so nobody
// exports a half-finished session by mistake.
export function ArtifactExport({ workflow, goal, inputs, result, transcript }: Props) {
  const ready = result !== null && result.status !== 'running'
  return (
    <button
      type="button"
      disabled={!ready}
      onClick={() => downloadArtifact(buildArtifact(workflow, goal, inputs, result, transcript))}
    >
      Export artifact
    </button>
  )
}
