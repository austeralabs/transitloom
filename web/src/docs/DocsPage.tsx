import { useEffect, useMemo, useRef, useState } from 'react'
import { ArrowUpRight, BookOpen, ChevronDown, Code2, Database, Link2, Search, Server, X } from 'lucide-react'
import { msg, t, useLang } from '../i18n'
import { ApiExamples } from './ApiExamples'
import { DocsHeader, REPOSITORY } from './DocsHeader'
import { docs } from './content'
import { searchDocs } from './search'

const groups = [
  { title: msg('Start here'), ids: ['getting-started', 'requirements', 'install', 'setup-wizard'] },
  { title: msg('Publish data'), ids: ['data-panel', 'using-the-panel', 'realtime-data'] },
  { title: msg('Operate Transitloom'), ids: ['updating', 'backups', 'certificates', 'monitoring', 'license', 'troubleshooting'] },
  { title: msg('Develop and contribute'), ids: ['api', 'contributing'] },
]

const shortcuts = [
  { id: 'install', icon: Server, label: msg('Install Transitloom'), detail: msg('Requirements and first setup') },
  { id: 'data-panel', icon: Database, label: msg('Publish your first feed'), detail: msg('GTFS, the panel and live data') },
  { id: 'api', icon: Code2, label: msg('Explore the API'), detail: msg('Endpoints and request examples') },
]

export function DocsPage() {
  const lang = useLang()
  const sections = useMemo(() => groups.flatMap((group) => group.ids.map((id) => docs[lang].find((section) => section.id === id)!)), [lang])
  const [active, setActive] = useState('getting-started')
  const [query, setQuery] = useState('')
  const dialog = useRef<HTMLDialogElement>(null)
  const searchInput = useRef<HTMLInputElement>(null)
  const firstResult = useRef<HTMLAnchorElement>(null)
  const mobileNav = useRef<HTMLDetailsElement>(null)
  const matching = useMemo(() => searchDocs(sections, query), [sections, query])

  function openSearch() {
    setQuery('')
    dialog.current?.showModal()
    searchInput.current?.focus()
  }

  useEffect(() => {
    document.title = t('Transitloom docs: installation, updates and API')
  }, [lang])

  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'k') return
      event.preventDefault()
      if (!dialog.current?.open) openSearch()
    }

    const ids = groups.flatMap((group) => group.ids)
    let frame = 0
    function update() {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        const current = ids.findLast((id) => (document.getElementById(id)?.getBoundingClientRect().top ?? Infinity) <= 123)
        setActive(current ?? ids[0])
      })
    }
    const hash = window.location.hash.slice(1)
    if (ids.includes(hash)) {
      document.getElementById(hash)?.scrollIntoView({ behavior: 'instant' })
    }
    update()
    window.addEventListener('scroll', update, { passive: true })
    window.addEventListener('resize', update)
    window.addEventListener('hashchange', update)
    window.addEventListener('keydown', shortcut)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('scroll', update)
      window.removeEventListener('resize', update)
      window.removeEventListener('hashchange', update)
      window.removeEventListener('keydown', shortcut)
    }
  }, [])

  const navigation = groups.map((group) => (
    <div className="docs-nav-group" key={group.title}>
      <p>{t(group.title)}</p>
      {sections.filter((section) => group.ids.includes(section.id)).map((section) => (
        <a key={section.id} href={`#${section.id}`} aria-current={section.id === active ? 'location' : undefined} onClick={() => {
          if (mobileNav.current) mobileNav.current.open = false
        }}>{section.title}</a>
      ))}
    </div>
  ))

  return (
    <div className="site docs-site">
      <a className="skip-link" href="#docs-content">{t('Skip to content')}</a>
      <DocsHeader openSearch={openSearch} />
      <div className="site-wrap docs">
        <aside className="docs-sidebar">
          <details className="docs-mobile-nav" ref={mobileNav}>
            <summary><BookOpen size={16} aria-hidden="true" />{t('Sections')}<ChevronDown size={16} aria-hidden="true" /></summary>
            <nav aria-label={t('Sections')}>{navigation}</nav>
          </details>
          <nav className="docs-desktop-nav" aria-label={t('Sections')}>{navigation}</nav>
        </aside>
        <main className="docs-article" id="docs-content">
          <header className="docs-intro">
            <p className="section-kicker"><span aria-hidden="true" />{t('Documentation')}</p>
            <h1>{t('Transitloom docs')}</h1>
            <p>{t('Install, publish and integrate open transit data.')}</p>
            <div className="docs-quicklinks">
              {shortcuts.map(({ id, icon: Icon, label, detail }) => (
                <a key={id} href={`#${id}`}><Icon size={19} aria-hidden="true" /><strong>{t(label)}</strong><small>{t(detail)}</small></a>
              ))}
            </div>
          </header>
          {sections.map((section) => (
            <section key={section.id} className="docs-section" id={section.id} aria-labelledby={`heading-${section.id}`}>
              <h2 id={`heading-${section.id}`}>{section.title}<a className="anchor-link" href={`#${section.id}`} aria-label={t('Link to {section}', { section: section.title })}><Link2 size={17} aria-hidden="true" /></a></h2>
              {section.id === 'api' && <ApiExamples />}
              {section.body}
            </section>
          ))}
          <footer className="docs-footer"><a className="text-link" href={`${REPOSITORY}/blob/main/web/src/docs/content.tsx`}>{t('View docs source')}<ArrowUpRight size={16} aria-hidden="true" /></a></footer>
        </main>
      </div>
      <dialog className="docs-search" ref={dialog} aria-labelledby="docs-search-title" onClick={(event) => {
        if (event.target === event.currentTarget) dialog.current?.close()
      }}>
        <div className="docs-search-inner">
          <div className="docs-search-head">
            <label htmlFor="docs-query" id="docs-search-title">{t('Search docs')}</label>
            <button type="button" aria-label={t('Close')} onClick={() => dialog.current?.close()}><X size={19} aria-hidden="true" /></button>
          </div>
          <div className="docs-search-field">
            <Search size={19} aria-hidden="true" />
            <input
              id="docs-query"
              ref={searchInput}
              type="search"
              value={query}
              onChange={(event) => setQuery(event.currentTarget.value)}
              onKeyDown={(event) => {
                if (event.nativeEvent.isComposing) return
                if (event.key === 'Escape') {
                  event.preventDefault()
                  dialog.current?.close()
                } else if (event.key === 'Enter') {
                  firstResult.current?.click()
                }
              }}
              placeholder={t('Try GTFS, backups or /v1/plan')}
            />
          </div>
          {matching.length === 0 ? <p className="docs-search-empty" role="status">{t('No matching sections.')}</p> : (
            <ul className="docs-results">
              {matching.map(({ section, preview }, index) => (
                <li key={section.id}>
                  <a ref={index === 0 ? firstResult : undefined} href={`#${section.id}`} onClick={() => dialog.current?.close()}><strong>{section.title}</strong><small>{preview}</small></a>
                </li>
              ))}
            </ul>
          )}
        </div>
      </dialog>
    </div>
  )
}
