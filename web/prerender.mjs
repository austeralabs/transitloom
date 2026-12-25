// Writes each public page's first render into its built HTML, so a crawler that runs no JavaScript still reads the text.
// The browser's createRoot replaces this markup on load, so a page in another language or theme needs no hydration match.
import { mkdir, readFile, writeFile } from 'node:fs/promises'
import { dirname } from 'node:path'
import { createElement } from 'react'
import { renderToString } from 'react-dom/server'
import { createServer } from 'vite'

// shortcut: only what the pages read while rendering; a page that reads more fails the build here, so extend this then.
const element = { dataset: {}, lang: 'en' }
globalThis.window = {
  location: { origin: 'http://localhost', hash: '' },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
}
globalThis.document = { documentElement: element, getElementById: () => null }

const pages = {
  'docs.html': ['/src/docs/DocsPage.tsx', 'DocsPage'],
  'site.html': ['/src/site/SitePage.tsx', 'SitePage'],
}

const vite = await createServer({ server: { middlewareMode: true, hmr: false, ws: false }, optimizeDeps: { noDiscovery: true }, appType: 'custom', logLevel: 'error' })
try {
  const write = async (file, html, page) => {
    const markup = renderToString(page)
    const root = '<div id="root"></div>'
    if (!html.includes(root) || !markup) throw new Error(`${file}: no empty root to fill, or nothing rendered`)
    await mkdir(dirname(`dist/${file}`), { recursive: true })
    await writeFile(`dist/${file}`, html.replace(root, `<div id="root">${markup}</div>`))
    console.log(`prerendered ${file} (${markup.length} characters)`)
  }

  for (const [file, [module, name]] of Object.entries(pages)) {
    await write(file, await readFile(`dist/${file}`, 'utf8'), createElement((await vite.ssrLoadModule(module))[name]))
  }

  // The list of reports and each report, in both languages, are copies of reports.html with their own words and address in the head.
  const { addressIn, showLang, t } = await vite.ssrLoadModule('/src/i18n.ts')
  const { ReportsPage } = await vite.ssrLoadModule('/src/city-reports/ReportsPage.tsx')
  const { reports } = await vite.ssrLoadModule('/src/city-reports/content.tsx')
  const list = await readFile('dist/reports.html', 'utf8')
  const [title, description, picture] = [/<title>(.+) · Transitloom</, /name="description" content="(.+?)"/, /og:image:alt" content="(.+?)"/].map((text) => text.exec(list)[1])
  for (const lang of ['en', 'tr']) {
    showLang(lang)
    for (const report of [undefined, ...reports]) {
      const path = report ? `/reports/${report.id}.html` : '/reports.html'
      const text = report?.text[lang] ?? { title: t(title), description: t(description) }
      let html = list.replaceAll(title, text.title).replaceAll(description, text.description).replaceAll('/reports.html"', `${path}"`)
      if (lang === 'tr') {
        html = html
          .replace('<html lang="en">', '<html lang="tr">')
          .replace('en_GB', 'tr_TR')
          .replace(picture, t(picture))
          .replace('/share.png', '/share-tr.png')
          .replace(/(rel="canonical" href="|og:url" content=")https:\/\/transitloom\.com/g, '$&/tr')
      }
      await write(addressIn(lang, path).slice(1), html, createElement(ReportsPage, { id: report?.id }))
    }
  }
} finally {
  await vite.close()
}
