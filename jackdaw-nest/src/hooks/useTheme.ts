import { useCallback, useEffect, useState } from 'react'

export type ThemeChoice = 'system' | 'light' | 'dark'

const STORAGE_KEY = 'jackdaw-nest.theme'

function applyTheme(choice: ThemeChoice) {
  const root = document.documentElement
  if (choice === 'system') {
    root.removeAttribute('data-theme')
  } else {
    root.setAttribute('data-theme', choice)
  }
}

function readStored(): ThemeChoice {
  const stored = typeof window !== 'undefined' ? window.localStorage.getItem(STORAGE_KEY) : null
  return stored === 'light' || stored === 'dark' ? stored : 'system'
}

// useTheme persists an explicit light/dark override, defaulting to the
// OS preference (FR-506). It never itself decides *what* light/dark
// look like — that's theme.css; this hook only ever toggles the
// data-theme attribute those rules key off.
export function useTheme(): [ThemeChoice, (choice: ThemeChoice) => void] {
  const [choice, setChoice] = useState<ThemeChoice>(readStored)

  useEffect(() => {
    applyTheme(choice)
    window.localStorage.setItem(STORAGE_KEY, choice)
  }, [choice])

  const set = useCallback((next: ThemeChoice) => setChoice(next), [])

  return [choice, set]
}
