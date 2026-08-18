import { useEffect, useId, useState } from 'react'
import type { PendingField } from '../types'

interface Props {
  field: PendingField
  onAnswer: (value: string, declined: boolean) => void
  submitting: boolean
}

function inputTypeFor(type: string): string {
  switch (type) {
    case 'int':
    case 'decimal':
      return 'number'
    case 'date':
      return 'date'
    case 'time':
      return 'time'
    case 'e164':
      return 'tel'
    default:
      return 'text'
  }
}

export function InteractPrompt({ field, onAnswer, submitting }: Props) {
  const [value, setValue] = useState('')
  const inputId = useId()

  // A field is a genuinely new question once its identity (run/step/
  // field/attempt) changes — reset the draft so a stale answer from the
  // previous prompt never lingers into the next one.
  useEffect(() => {
    setValue('')
  }, [field.RunID, field.StepID, field.Field, field.Attempt, field.Confirm])

  if (field.Confirm) {
    return (
      <div className="interact-prompt" role="group" aria-label={field.Prompt}>
        <p>{field.Prompt}</p>
        <div className="interact-prompt__actions">
          <button type="button" disabled={submitting} onClick={() => onAnswer('yes', false)}>
            Yes, confirm
          </button>
          <button type="button" disabled={submitting} onClick={() => onAnswer('no', false)}>
            No, re-enter
          </button>
        </div>
      </div>
    )
  }

  return (
    <form
      className="interact-prompt"
      onSubmit={(e) => {
        e.preventDefault()
        if (value.trim() !== '') onAnswer(value, false)
      }}
    >
      <label htmlFor={inputId}>
        {field.Prompt}
        {field.Sensitive && <span className="muted"> (sensitive — redacted in transcript)</span>}
        {field.Attempt > 1 && <span className="muted"> — attempt {field.Attempt} of {field.MaxAttempt}</span>}
      </label>

      {field.Type === 'enum' && field.EnumValues ? (
        <select id={inputId} value={value} onChange={(e) => setValue(e.target.value)} required>
          <option value="" disabled>
            Choose…
          </option>
          {field.EnumValues.map((v) => (
            <option key={v} value={v}>
              {v}
            </option>
          ))}
        </select>
      ) : field.Type === 'bool' ? (
        <select id={inputId} value={value} onChange={(e) => setValue(e.target.value)} required>
          <option value="" disabled>
            Choose…
          </option>
          <option value="yes">Yes</option>
          <option value="no">No</option>
        </select>
      ) : (
        <input
          id={inputId}
          type={inputTypeFor(field.Type)}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          autoComplete="off"
          required
        />
      )}

      <div className="interact-prompt__actions">
        <button type="submit" disabled={submitting}>
          Submit
        </button>
        <button type="button" disabled={submitting} onClick={() => onAnswer('cancel', true)}>
          Cancel
        </button>
      </div>
    </form>
  )
}
