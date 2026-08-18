import { useEffect, useRef, useState } from 'react'
import { getEvents, getPending, getRun } from '../api'
import type { PendingField, RunResult, TranscriptEvent } from '../types'

const POLL_MS = 400

export interface RunPollState {
  result: RunResult | null
  events: TranscriptEvent[]
  pending: PendingField | null
  isActive: boolean
}

// Polls a run's status, transcript, and pending interact field while it
// is in flight (spec 005 AS2/AS3: the transcript "fills in live"). Stops
// once the run reaches a terminal status. Deliberately poll-based, not
// a websocket/SSE stream — the simplest thing that satisfies the spec
// (Constitution Art. V) for a local test harness.
export function useRunPolling(runId: string | null): RunPollState {
  const [state, setState] = useState<RunPollState>({ result: null, events: [], pending: null, isActive: false })

  // Tracks the current runId so a stale in-flight poll from a previous
  // run can't clobber state after the user starts a new one.
  const currentRun = useRef<string | null>(null)

  useEffect(() => {
    currentRun.current = runId
    if (!runId) {
      setState({ result: null, events: [], pending: null, isActive: false })
      return
    }
    setState({ result: null, events: [], pending: null, isActive: true })

    let cancelled = false
    const tick = async () => {
      if (cancelled || currentRun.current !== runId) return
      try {
        const [result, events, pendingResp] = await Promise.all([getRun(runId), getEvents(runId), getPending(runId)])
        if (cancelled || currentRun.current !== runId) return
        const terminal = result.status !== 'running'
        setState({
          result,
          events,
          pending: pendingResp.pending ? pendingResp.field ?? null : null,
          isActive: !terminal,
        })
        if (!terminal) {
          setTimeout(tick, POLL_MS)
        }
      } catch {
        if (!cancelled && currentRun.current === runId) {
          setTimeout(tick, POLL_MS)
        }
      }
    }
    tick()

    return () => {
      cancelled = true
    }
  }, [runId])

  return state
}
