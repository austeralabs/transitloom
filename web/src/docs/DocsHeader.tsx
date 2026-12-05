import { t } from '../i18n'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'

export function DocsHeader() {
  return (
    <header className="site-header">
      <div className="site-wrap">
        <a className="wordmark" href="/docs.html"><Logo size={30} />{t('Transitloom docs')}</a>
        <div className="site-tools">
          <a className="secondary" href="/panel.html">{t('Organization sign-in')}</a>
          {/* Last, so that changing language never moves the button just clicked. */}
          <Preferences />
        </div>
      </div>
    </header>
  )
}
