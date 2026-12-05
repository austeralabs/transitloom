import { useEffect } from 'react'
import { t, useLang } from '../i18n'
import { DocsHeader } from './DocsHeader'
import { docs } from './content'

export function DocsPage() {
  const lang = useLang()
  const sections = docs[lang]

  useEffect(() => {
    document.title = t('Transitloom docs: installation, updates and API')
  })

  // The article is drawn after the browser has looked for the address's section.
  useEffect(() => {
    document.getElementById(window.location.hash.slice(1))?.scrollIntoView()
  }, [])

  return (
    <div className="site">
      <DocsHeader />
      <div className="site-wrap docs">
        <nav className="docs-nav" aria-label={t('Sections')}>
          {sections.map((section) => <a key={section.id} href={`#${section.id}`}>{section.title}</a>)}
        </nav>
        <main className="docs-article">
          <h1>{t('Transitloom docs')}</h1>
          {sections.map((section) => (
            <section key={section.id} id={section.id}>
              <h2>{section.title}</h2>
              {section.body}
            </section>
          ))}
        </main>
      </div>
    </div>
  )
}
