// Writes each public page's first render into its built HTML, so a crawler that runs no JavaScript still reads the text.
// The browser's createRoot replaces this markup on load, so a page in another language or theme needs no hydration match.
import { readFile, writeFile } from 'node:fs/promises'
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
  for (const [file, [module, name]] of Object.entries(pages)) {
    const markup = renderToString(createElement((await vite.ssrLoadModule(module))[name]))
    const path = `dist/${file}`
    const html = await readFile(path, 'utf8')
    const root = '<div id="root"></div>'
    if (!html.includes(root) || !markup) throw new Error(`${file}: no empty root to fill, or nothing rendered`)
    await writeFile(path, html.replace(root, `<div id="root">${markup}</div>`))
    console.log(`prerendered ${file} (${markup.length} characters)`)
  }
} finally {
  await vite.close()
}
