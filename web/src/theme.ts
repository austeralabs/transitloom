import { useSyncExternalStore } from 'react'

export type Theme = 'light' | 'dark'

const KEY = 'transitloom-theme'
const system = window.matchMedia('(prefers-color-scheme: dark)')
const listeners = new Set<() => void>()

// Each page's head applies a saved choice before the first paint; without one, the stylesheet follows the system.
export const getTheme = (): Theme => (document.documentElement.dataset.theme as Theme | undefined) ?? (system.matches ? 'dark' : 'light')

export function toggleTheme() {
  const next = getTheme() === 'dark' ? 'light' : 'dark'
  document.documentElement.dataset.theme = next
  try {
    localStorage.setItem(KEY, next)
  } catch {
    // The choice then lasts until the page is left.
  }
  listeners.forEach((listener) => listener())
}

export function useTheme() {
  return useSyncExternalStore((listener) => {
    listeners.add(listener)
    system.addEventListener('change', listener)
    return () => {
      listeners.delete(listener)
      system.removeEventListener('change', listener)
    }
  }, getTheme, getTheme)
}
