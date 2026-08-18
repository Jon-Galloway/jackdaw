import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { axe } from 'jest-axe'
import { describe, expect, it, vi } from 'vitest'
import { InteractPrompt } from './InteractPrompt'
import type { PendingField } from '../types'

const baseField: PendingField = {
  RunID: 'run-1',
  StepID: 'collect',
  Field: 'party_size',
  Type: 'int',
  Prompt: 'How many people?',
  Confirm: false,
  Sensitive: false,
  Attempt: 1,
  MaxAttempt: 3,
  EnumValues: null,
}

describe('InteractPrompt', () => {
  it('submits the typed value for a plain field', async () => {
    const onAnswer = vi.fn()
    render(<InteractPrompt field={baseField} onAnswer={onAnswer} submitting={false} />)

    const input = screen.getByLabelText(/how many people/i)
    await userEvent.type(input, '4')
    await userEvent.click(screen.getByRole('button', { name: /submit/i }))

    expect(onAnswer).toHaveBeenCalledWith('4', false)
  })

  it('cancel sends a declined answer', async () => {
    const onAnswer = vi.fn()
    render(<InteractPrompt field={baseField} onAnswer={onAnswer} submitting={false} />)

    await userEvent.click(screen.getByRole('button', { name: /cancel/i }))
    expect(onAnswer).toHaveBeenCalledWith('cancel', true)
  })

  it('renders yes/no confirmation controls when Confirm is set, not a text input', () => {
    render(<InteractPrompt field={{ ...baseField, Confirm: true, Prompt: 'Confirm party_size = 4?' }} onAnswer={vi.fn()} submitting={false} />)

    expect(screen.getByRole('button', { name: /yes, confirm/i })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /no, re-enter/i })).toBeInTheDocument()
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('declining a confirmation answers "no" without the declined flag', async () => {
    const onAnswer = vi.fn()
    render(<InteractPrompt field={{ ...baseField, Confirm: true }} onAnswer={onAnswer} submitting={false} />)

    await userEvent.click(screen.getByRole('button', { name: /no, re-enter/i }))
    expect(onAnswer).toHaveBeenCalledWith('no', false)
  })

  it('renders an enum field as a select with its declared options', () => {
    render(
      <InteractPrompt
        field={{ ...baseField, Type: 'enum', EnumValues: ['small', 'medium', 'large'] }}
        onAnswer={vi.fn()}
        submitting={false}
      />,
    )
    const select = screen.getByLabelText(/how many people/i)
    expect(select.tagName).toBe('SELECT')
    expect(screen.getByRole('option', { name: 'medium' })).toBeInTheDocument()
  })

  it('has no automatically detectable accessibility violations', async () => {
    const { container } = render(<InteractPrompt field={baseField} onAnswer={vi.fn()} submitting={false} />)
    expect(await axe(container)).toHaveNoViolations()
  })
})
