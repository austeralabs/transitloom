/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it } from 'vitest'
import { addressIn, showLang, type Lang } from '../i18n'
import { tr } from '../i18n.tr'
import { reports } from './content'

const read = (path: string) => readFileSync(join(import.meta.dirname, '../..', path), 'utf8')

/** Every number a reader sees, without the separators, which differ between the languages. */
const numbers = (text: { result: string; short: React.ReactNode; body: React.ReactNode }) =>
  (renderToStaticMarkup(<>{text.result}{text.short}{text.body}</>).replace(/<[^>]+>/g, ' ').match(/\d[\d.,]*/g) ?? []).map((number) => number.replace(/[.,]/g, '')).sort()

describe.each(reports)('the $id report', ({ text }) => {
  it('gives the same numbers in both languages', () => {
    expect(numbers(text.en).length).toBeGreaterThan(20)
    expect(numbers(text.tr)).toEqual(numbers(text.en))
  })

  it('has a title and description that fit the page head as they are', () => {
    expect(text.en.title + text.en.description + text.tr.title + text.tr.description).not.toMatch(/[<>&"$]/)
  })
})

describe('the report pages', () => {
  afterEach(() => showLang('en'))

  it('are all in the sitemap, in both languages', () => {
    const listed = [...read('public/sitemap.xml').matchAll(/<loc>https:\/\/transitloom\.com(.*reports.*)<\/loc>/g)].map((match) => match[1])
    const paths = ['/reports.html', ...reports.map(({ id }) => `/reports/${id}.html`)]
    expect(listed).toEqual((['en', 'tr'] as Lang[]).flatMap((lang) => paths.map((path) => addressIn(lang, path))))
  })

  it('have a Turkish text for each one in the head that prerender.mjs translates', () => {
    const head = [/<title>(.+) · Transitloom</, /name="description" content="(.+?)"/, /og:image:alt" content="(.+?)"/].map((text) => text.exec(read('reports.html'))![1])
    expect(head.filter((text) => !(text in tr))).toEqual([])
  })

  it('link to pages in their own language, and the language switch to the same page in the other one', async () => {
    Object.assign(globalThis, {
      window: { location: { origin: 'https://example.test' }, matchMedia: () => ({ matches: false }) },
      document: { documentElement: { dataset: {}, lang: 'en' } },
    })
    const { ReportsPage } = await import('./ReportsPage')
    const links = (lang: Lang, id?: string) => {
      showLang(lang)
      return [...renderToStaticMarkup(<ReportsPage id={id} />).matchAll(/href="([^"]*\/reports[^"]*)"/g)].map((match) => match[1])
    }
    expect(links('en', 'tokyo')).toEqual(['/tr/reports/tokyo.html', '/reports.html'])
    expect(links('tr', 'tokyo')).toEqual(['/reports/tokyo.html', '/tr/reports.html'])
    expect(links('tr')).toEqual(['/reports.html', ...reports.map(({ id }) => `/tr/reports/${id}.html`)])
  })
})
