import { useSyncExternalStore } from 'react'
import { server, tr } from './i18n.tr'

export type Lang = 'tr' | 'en'
type Params = Record<string, string | number>

const KEY = 'transitloom-lang'
const listeners = new Set<() => void>()

function initialLang(): Lang {
  try {
    const saved = localStorage.getItem(KEY)
    if (saved === 'tr' || saved === 'en') return saved
  } catch {
    // Private windows may refuse storage; the default then applies.
  }
  return 'en'
}

let lang = initialLang()
if (typeof document !== 'undefined') document.documentElement.lang = lang

export const getLang = () => lang
/** en-GB keeps the 24-hour clock and day-first dates that a timetable reader expects. */
export const locale = () => (lang === 'en' ? 'en-GB' : 'tr-TR')

/** Changes the language of this page alone, for a page whose address decides it. */
export function showLang(next: Lang) {
  lang = next
  if (typeof document !== 'undefined') document.documentElement.lang = next
  listeners.forEach((listener) => listener())
}

export function rememberLang(next: Lang) {
  try {
    localStorage.setItem(KEY, next)
  } catch {
    // The choice then lasts until the page is left.
  }
}

export function setLang(next: Lang) {
  rememberLang(next)
  showLang(next)
}

/** The address, in this language, of a page that has one per language. */
export const addressIn = (lang: Lang, path: string) => (lang === 'tr' ? `/tr${path}` : path)

/** The root of each page calls this, so that a change re-renders it in place and keeps what was typed into forms. */
export function useLang() {
  return useSyncExternalStore((listener) => {
    listeners.add(listener)
    return () => listeners.delete(listener)
  }, getLang, getLang)
}

/** Marks text in a table outside any component; it is translated where shown, by t(), because the language can change later. */
export const msg = (text: string) => text

/** `one|many` in a translation picks by the first number among the parameters. */
function fill(text: string, params?: Params) {
  let chosen = text
  if (text.includes('|')) {
    const count = Object.values(params ?? {}).find((value) => /^[\d.,]+$/.test(String(value)))
    const [one, many] = text.split('|')
    chosen = String(count) === '1' ? one : many
  }
  return chosen.replace(/\{(\w+)\}/g, (hole, name) => String(params?.[name] ?? hole))
}

/** The English text is the key, so a missing translation shows English rather than a code. */
export function t(key: string, params?: Params) {
  return fill(lang === 'tr' ? tr[key] ?? key : key, params)
}

const patterns = Object.keys(server)
  .filter((key) => key.includes('{'))
  .map((key) => ({ key, pattern: new RegExp(`^${key.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replace(/\{\w+\}/g, '(.+?)')}$`, 's') }))

/** Translates a message the API sent in English, whose values sit in the holes and may be messages themselves. */
export function serverText(text: string): string {
  if (lang !== 'tr') return text
  if (server[text]) return server[text]
  for (const { key, pattern } of patterns) {
    const match = pattern.exec(text)
    if (!match) continue
    let index = 1
    return fill(server[key], Object.fromEntries((key.match(/\{\w+\}/g) ?? []).map((hole) => [hole.slice(1, -1), serverText(match[index++])])))
  }
  return text
}
