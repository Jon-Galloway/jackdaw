import { ArtifactExport } from './ArtifactExport'
import { InteractPrompt } from './InteractPrompt'
import type { PendingField, RunResult, TranscriptEvent } from '../types'

interface Props {
  workflow: string
  goal: string
  inputs: Record<string, unknown>
  runId: string | null
  result: RunResult | null
  events: TranscriptEvent[]
  pending: PendingField | null
  onAnswer: (value: string, declined: boolean) => void
  answering: boolean
}

function statusLabel(result: RunResult | null): string {
  if (!result) return 'idle'
  return result.status
}

export function RunConsole({ workflow, goal, inputs, runId, result, events, pending, onAnswer, answering }: Props) {
  return (
    <div className="run-console">
      <div className="run-console__status">
        <span>
          run: <code>{runId ?? '—'}</code>
        </span>
        <span>
          status: <strong className={`status status--${statusLabel(result)}`}>{statusLabel(result)}</strong>
        </span>
        <ArtifactExport workflow={workflow} goal={goal} inputs={inputs} result={result} transcript={events} />
      </div>

      {pending && <InteractPrompt field={pending} onAnswer={onAnswer} submitting={answering} />}

      {result?.status === 'aborted' && result.error && (
        <p className="error" role="alert">
          Aborted at step <code>{typeof result.error === 'string' ? result.error : result.error.Step}</code>:{' '}
          {typeof result.error === 'string' ? result.error : result.error.Message}
        </p>
      )}

      <div className="transcript" role="log" aria-label="Run transcript">
        <ol className="transcript__list">
          {events.map((e) => (
            <li key={e.seq} className="transcript__event">
              <span className="transcript__seq">{String(e.seq).padStart(3, '0')}</span>
              <span className="transcript__kind">{e.kind}</span>
              <pre className="transcript__payload">{JSON.stringify(e.payload)}</pre>
            </li>
          ))}
        </ol>
      </div>
      {events.length === 0 && <p className="muted">No events yet — start a simulation to see the transcript fill in.</p>}
    </div>
  )
}
