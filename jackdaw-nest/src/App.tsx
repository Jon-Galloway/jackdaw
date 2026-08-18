import { useEffect, useState } from 'react'
import { answer, listTools, startRun, validateWorkflow } from './api'
import { ThemeToggle } from './components/ThemeToggle'
import { ToolCatalog } from './components/ToolCatalog'
import { WorkflowEditor } from './components/WorkflowEditor'
import { RunConsole } from './components/RunConsole'
import { TerminalPanel } from './components/TerminalPanel'
import { useTheme } from './hooks/useTheme'
import { useRunPolling } from './hooks/useRunPolling'
import type { ToolDefinition, ValidateResult } from './types'

const DEFAULT_WORKFLOW = `workflow: book-table/v1
goal:
  description: "Book a table and confirm by SMS"
  complete_when: { all_present: [booking_ref, sms_sid] }
inputs: { restaurant_id: string }
outputs: [booking_ref]
steps:
  - id: collect
    kind: interact
    channel: web
    fields:
      - { name: date, type: date, prompt: "Which date?", confirm: true }
      - { name: party_size, type: int, min: 1, max: 12, retries: 3,
          prompt: "How many people?" }
      - { name: phone, type: e164, sensitive: true, prompt: "Your number?" }
    next: book
  - id: book
    kind: tool
    tool: restaurant.book
    args_from: [restaurant_id, date, party_size]
    writes: [booking_ref]
    on_error: { mode: retry, retry_count: 2, backoff: exponential }
    next: notify
  - id: notify
    kind: tool
    tool: sms.send
    args_from: [phone, booking_ref]
    writes: [sms_sid]
    next: done
  - id: done
    kind: end
    status: achieved
`

// Best-effort typed guess for an input value, matching the same
// bool/number/string fallback cmd/jackdaw's --input flag parsing uses,
// so a value typed here behaves the same as it would over the CLI.
function guessValue(raw: string): unknown {
  if (raw === 'true') return true
  if (raw === 'false') return false
  const n = Number(raw)
  if (raw !== '' && !Number.isNaN(n)) return n
  return raw
}

function parseInputs(text: string): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const line of text.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const eq = trimmed.indexOf('=')
    if (eq === -1) continue
    out[trimmed.slice(0, eq)] = guessValue(trimmed.slice(eq + 1))
  }
  return out
}

export function App() {
  const [theme, setTheme] = useTheme()
  const [tools, setTools] = useState<ToolDefinition[]>([])
  const [workflow, setWorkflow] = useState(DEFAULT_WORKFLOW)
  const [goal, setGoal] = useState('Book a table and confirm by SMS')
  const [inputsText, setInputsText] = useState('restaurant_id=rst-42')
  const [validation, setValidation] = useState<ValidateResult | null>(null)
  const [validating, setValidating] = useState(false)
  const [starting, setStarting] = useState(false)
  const [runId, setRunId] = useState<string | null>(null)
  const [answering, setAnswering] = useState(false)
  const [startError, setStartError] = useState<string | null>(null)

  const { result, events, pending } = useRunPolling(runId)

  useEffect(() => {
    listTools().then(setTools).catch(() => setTools([]))
  }, [])

  const handleValidate = async () => {
    setValidating(true)
    try {
      setValidation(await validateWorkflow(workflow))
    } catch (err) {
      setValidation({ valid: false, error: err instanceof Error ? err.message : String(err) })
    } finally {
      setValidating(false)
    }
  }

  const handleStart = async () => {
    setStarting(true)
    setStartError(null)
    try {
      const { run_id } = await startRun(workflow, goal, parseInputs(inputsText))
      setRunId(run_id)
    } catch (err) {
      setStartError(err instanceof Error ? err.message : String(err))
    } finally {
      setStarting(false)
    }
  }

  const handleAnswer = async (value: string, declined: boolean) => {
    if (!runId || !pending) return
    setAnswering(true)
    try {
      await answer(runId, pending.Field, value, declined)
    } finally {
      setAnswering(false)
    }
  }

  return (
    <div className="app">
      <header className="app__header">
        <h1>
          <span aria-hidden="true">▓▒░ </span>jackdaw-nest<span aria-hidden="true"> ░▒▓</span>
        </h1>
        <p className="app__tagline">a browser test harness for the jackdaw agent</p>
        <ThemeToggle value={theme} onChange={setTheme} />
      </header>

      <main className="app__layout">
        <div className="app__column">
          <TerminalPanel title="Workflow">
            <WorkflowEditor
              workflow={workflow}
              onWorkflowChange={setWorkflow}
              goal={goal}
              onGoalChange={setGoal}
              inputsText={inputsText}
              onInputsChange={setInputsText}
              onValidate={handleValidate}
              onStart={handleStart}
              validation={validation}
              validating={validating}
              starting={starting}
              runInFlight={result !== null && result.status === 'running'}
            />
            {startError && (
              <p className="error" role="alert">
                {startError}
              </p>
            )}
          </TerminalPanel>

          <TerminalPanel title="Registered tools">
            <ToolCatalog tools={tools} />
          </TerminalPanel>
        </div>

        <div className="app__column">
          <TerminalPanel title="Run console">
            <RunConsole
              workflow={workflow}
              goal={goal}
              inputs={parseInputs(inputsText)}
              runId={runId}
              result={result}
              events={events}
              pending={pending}
              onAnswer={handleAnswer}
              answering={answering}
            />
          </TerminalPanel>
        </div>
      </main>
    </div>
  )
}

export default App
