import type { ValidateResult } from '../types'

interface Props {
  workflow: string
  onWorkflowChange: (v: string) => void
  goal: string
  onGoalChange: (v: string) => void
  inputsText: string
  onInputsChange: (v: string) => void
  onValidate: () => void
  onStart: () => void
  validation: ValidateResult | null
  validating: boolean
  starting: boolean
  runInFlight: boolean
}

export function WorkflowEditor({
  workflow,
  onWorkflowChange,
  goal,
  onGoalChange,
  inputsText,
  onInputsChange,
  onValidate,
  onStart,
  validation,
  validating,
  starting,
  runInFlight,
}: Props) {
  return (
    <form
      className="workflow-editor"
      onSubmit={(e) => {
        e.preventDefault()
        onStart()
      }}
    >
      <label htmlFor="workflow-doc">Workflow document (YAML)</label>
      <textarea
        id="workflow-doc"
        className="workflow-editor__doc"
        spellCheck={false}
        rows={18}
        value={workflow}
        onChange={(e) => onWorkflowChange(e.target.value)}
      />

      <div className="workflow-editor__row">
        <div className="workflow-editor__field">
          <label htmlFor="workflow-goal">Goal</label>
          <input id="workflow-goal" type="text" value={goal} onChange={(e) => onGoalChange(e.target.value)} />
        </div>
        <div className="workflow-editor__field">
          <label htmlFor="workflow-inputs">Inputs (one key=value per line)</label>
          <textarea
            id="workflow-inputs"
            rows={3}
            value={inputsText}
            onChange={(e) => onInputsChange(e.target.value)}
          />
        </div>
      </div>

      <div className="workflow-editor__actions">
        <button type="button" onClick={onValidate} disabled={validating}>
          {validating ? 'Validating…' : 'Validate'}
        </button>
        <button type="submit" disabled={starting || runInFlight}>
          {starting ? 'Starting…' : runInFlight ? 'Run in progress…' : 'Start simulation'}
        </button>
      </div>

      <div role="status" aria-live="polite" className="workflow-editor__validation">
        {validation && (
          <p className={validation.valid ? 'ok' : 'error'}>
            {validation.valid ? 'Valid workflow document.' : `Invalid: ${validation.error}`}
          </p>
        )}
      </div>
    </form>
  )
}
