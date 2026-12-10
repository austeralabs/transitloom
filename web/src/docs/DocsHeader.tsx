import { ArrowUpRight, Search } from 'lucide-react'
import { t } from '../i18n'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'

export const REPOSITORY = 'https://github.com/austeralabs/transitloom'

export function DocsHeader({ openSearch }: { openSearch: () => void }) {
  const host = window.location.hostname || ''
  const publicSite = !host || ['transitloom.com', 'www.transitloom.com'].includes(host)

  return (
    <header className="site-header">
      <div className="site-wrap">
        <a className="wordmark" href="/docs.html" aria-label={t('Transitloom docs')}><Logo size={32} />Transitloom</a>
        <span className="docs-header-label">{t('Docs')}</span>
        <button className="docs-search-open" type="button" aria-haspopup="dialog" onClick={openSearch}>
          <Search size={17} aria-hidden="true" /><span>{t('Search docs')}</span><kbd aria-hidden="true">Ctrl / ⌘ K</kbd>
        </button>
        <div className="site-tools">
          {publicSite && <a className="docs-header-extra" href="/">{t('Home')}</a>}
          {!publicSite && <a className="docs-header-extra" href="/panel.html">{t('Organization sign-in')}</a>}
          <a className="header-source" href={REPOSITORY}>GitHub <ArrowUpRight size={14} aria-hidden="true" /></a>
          <Preferences />
        </div>
      </div>
    </header>
  )
}
