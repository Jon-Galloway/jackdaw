import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { useTheme } from './useTheme'

describe('useTheme', () => {
  beforeEach(() => {
    window.localStorage.clear()
    document.documentElement.removeAttribute('data-theme')
  })

  it('defaults to system (no data-theme attribute)', () => {
    renderHook(() => useTheme())
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false)
  })

  it('sets data-theme and persists it across a remount', () => {
    const { result, unmount } = renderHook(() => useTheme())
    act(() => result.current[1]('dark'))
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')

    unmount()
    document.documentElement.removeAttribute('data-theme')
    renderHook(() => useTheme())
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  })

  it('returning to system removes the override attribute', () => {
    const { result } = renderHook(() => useTheme())
    act(() => result.current[1]('light'))
    expect(document.documentElement.getAttribute('data-theme')).toBe('light')
    act(() => result.current[1]('system'))
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false)
  })
})
