/// <reference types="node" />
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { getLang, serverText, setLang, t } from './i18n'
import { server, tr } from './i18n.tr'

const files = (dir: string, match: RegExp): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name)
    if (entry.isDirectory()) return /^(bin|obj)$/.test(entry.name) ? [] : files(path, match)
    return match.test(entry.name) ? [path] : []
  })

/** String literals of a Go file, with each fmt verb reduced to {}. */
function goStrings(source: string) {
  const found: { text: string; line: string }[] = []
  for (let i = 0; i < source.length; i++) {
    if (source[i] === '/' && source[i + 1] === '/') {
      i = source.indexOf('\n', i)
      if (i < 0) break
    } else if (source[i] === "'") {
      i = source.indexOf("'", i + (source[i + 1] === '\\' ? 3 : 2))
    } else if (source[i] === '"' || source[i] === '`') {
      const quote = source[i]
      const start = i
      let text = ''
      for (i++; i < source.length && source[i] !== quote; i++) {
        text += quote === '"' && source[i] === '\\' ? source[++i] : source[i]
      }
      found.push({ text: text.replace(/%[-+# 0-9.]*[a-zA-Z]/g, '{}'), line: source.slice(source.lastIndexOf('\n', start) + 1, source.indexOf('\n', start)) })
    }
  }
  return found
}

const holesGone = (text: string) => text.replace(/\{\w+\}/g, '{}')

describe('translations', () => {
  afterEach(() => setLang('en'))

  it('covers every text the interface asks for', () => {
    const missing = files(import.meta.dirname, /\.tsx?$/)
      .filter((path) => !/i18n/.test(path))
      .flatMap((path) => [...readFileSync(path, 'utf8').matchAll(/\b(?:t|msg)\(\s*(['"])((?:\\.|(?!\1).)*)\1/g)].map((match) => match[2].replaceAll("\\'", "'")))
      .filter((key) => !(key in tr))
    expect([...new Set(missing)]).toEqual([])
  })

  it('covers every message the API can send to a screen', () => {
    const root = join(import.meta.dirname, '../..')
    const known = new Set(Object.keys(server).map(holesGone))
    const missing = ['internal', 'ee']
      .flatMap((dir) => files(join(root, dir), /(?<!_test)\.go$/))
      .filter((path) => !/[\\/]migrations[\\/]/.test(path))
      .flatMap((path) => goStrings(readFileSync(path, 'utf8')))
      // A message is a sentence; logs, errors for developers and the command line's output never reach the browser.
      .filter(({ text, line }) => /^[A-Z{].* .*[.!?]$/.test(text) && !/slog\.|fmt\.(Errorf|Print|Fprint|Sprint)|errors\.New|panic\(|t\.(Fatal|Error)/.test(line))
      .map(({ text }) => text)
      .filter((text) => !known.has(text))
    expect([...new Set(missing)]).toEqual([])
  })

  it('shows English as it is and fills holes', () => {
    expect(t('{length} route found|{length} routes found', { length: 3 })).toBe('3 routes found')
    expect(t('{length} route found|{length} routes found', { length: 1 })).toBe('1 route found')
    expect(serverText('The file is empty.')).toBe('The file is empty.')
  })

  it('translates into Turkish', () => {
    setLang('tr')
    expect(getLang()).toBe('tr')
    expect(t('{length} route found|{length} routes found', { length: 3 })).toBe('3 rota bulundu')
  })

  it('falls back to the English text when no translation exists', () => {
    setLang('tr')
    expect(t('Unknown text {x}', { x: 1 })).toBe('Unknown text 1')
    expect(serverText('Unknown server message')).toBe('Unknown server message')
  })

  it('translates server messages with values, also when a value is a message itself', () => {
    setLang('tr')
    expect(serverText('The certificate expired on 01.01.2026.')).toBe('Sertifikanın süresi 01.01.2026 tarihinde dolmuş.')
    expect(serverText('Otobüs: the source data was rejected. The file exceeds the allowed size. The last good data, if any, stays published.')).toBe('Otobüs: kaynak veri reddedildi. Dosya izin verilen boyutu aşıyor. Son uygun veri varsa yayında kalır.')
    expect(serverText('Resolved: Server down: node-1.')).toBe('Düzeldi: Sunucu kapalı: node-1.')
  })
})

describe('documentation', () => {
  it('has the same sections in both languages', async () => {
    Object.assign(globalThis, { window: { location: { origin: 'https://example.test' }, matchMedia: () => ({ matches: false }) } })
    const { docs } = await import('./docs/content')
    expect(docs.en.map((section) => section.id)).toEqual(docs.tr.map((section) => section.id))
  })
})
