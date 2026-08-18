import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { axe } from 'jest-axe'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'

function jsonResponse(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

function installFetchMock() {
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/tools')) {
      return jsonResponse([{ Name: 'text.uppercase', Description: 'uppercases text', Input: { Fields: [] }, Output: { Fields: [] }, Permissions: null }])
    }
    if (url.endsWith('/api/workflows/validate')) {
      return jsonResponse({ valid: true })
    }
    if (url.endsWith('/api/runs')) {
      return jsonResponse({ run_id: 'run-abc123' }, 202)
    }
    if (url.includes('/api/runs/run-abc123/events')) {
      return jsonResponse([{ seq: 1, timestamp: 't', kind: 'run_started', payload: {} }])
    }
    if (url.includes('/api/runs/run-abc123/pending')) {
      return jsonResponse({ pending: false })
    }
    if (url.includes('/api/runs/run-abc123')) {
      return jsonResponse({ run_id: 'run-abc123', status: 'achieved', outputs: {} })
    }
    return jsonResponse({}, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('App', () => {
  beforeEach(() => {
    installFetchMock()
    window.localStorage.clear()
    document.documentElement.removeAttribute('data-theme')
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders the harness shell and loads the tool catalog', async () => {
    render(<App />)
    expect(screen.getByRole('heading', { name: /jackdaw-nest/i })).toBeInTheDocument()
    expect(await screen.findByText('text.uppercase')).toBeInTheDocument()
  })

  it('switching theme sets data-theme on the document root', async () => {
    render(<App />)
    await userEvent.click(screen.getByRole('radio', { name: /night/i }))
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  })

  it('validating a workflow shows the server result', async () => {
    render(<App />)
    await userEvent.click(screen.getByRole('button', { name: /^validate$/i }))
    expect(await screen.findByText(/valid workflow document/i)).toBeInTheDocument()
  })

  it('starting a run shows the run id and, once terminal, an enabled export button', async () => {
    render(<App />)
    await userEvent.click(screen.getByRole('button', { name: /start simulation/i }))
    expect(await screen.findByText('run-abc123')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('button', { name: /export artifact/i })).toBeEnabled())
  })

  it('has no automatically detectable accessibility violations on first render', async () => {
    const { container } = render(<App />)
    await screen.findByText('text.uppercase')
    expect(await axe(container)).toHaveNoViolations()
  })
})
