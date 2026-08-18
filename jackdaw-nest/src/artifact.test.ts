import { describe, expect, it } from 'vitest'
import { buildArtifact } from './artifact'

describe('buildArtifact', () => {
  it('bundles the workflow, inputs, result, and transcript together', () => {
    const artifact = buildArtifact(
      'workflow: x/v1',
      'do the thing',
      { a: 1 },
      { run_id: 'run-1', status: 'achieved', outputs: { out: 'y' } },
      [{ seq: 1, timestamp: 't', kind: 'run_started', payload: {} }],
    )

    expect(artifact.jackdaw_artifact_version).toBe(1)
    expect(artifact.workflow).toBe('workflow: x/v1')
    expect(artifact.goal).toBe('do the thing')
    expect(artifact.inputs).toEqual({ a: 1 })
    expect(artifact.result?.status).toBe('achieved')
    expect(artifact.transcript).toHaveLength(1)
    expect(typeof artifact.exported_at).toBe('string')
  })
})
