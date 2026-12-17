import { useRef, type ReactNode } from 'react'
import { Building2, ChevronDown, KeyRound, LayoutDashboard, LogOut, Map as MapIcon, Menu, Plus, RadioTower, Settings, X, type LucideIcon } from 'lucide-react'
import { locale, t } from '../i18n'
import { feedHealth } from '../format'
import { Logo } from '../Logo'
import { ROLES, type AdminFeed, type AdminUser } from './adminApi'

type Props = {
  user: AdminUser
  feeds: AdminFeed[] | null
  active: string
  onAdd: () => void
  onPassword: () => void
  onLogout: () => void
}

export function PanelNavigation({ user, feeds, active, onAdd, onPassword, onLogout }: Props) {
  function link(route: string, label: string, Icon: LucideIcon) {
    return (
      <a href={`#${route}`} className="nav-item" aria-current={active === route ? 'page' : undefined}>
        <Icon size={18} aria-hidden="true" />{label}
      </a>
    )
  }

  return (
    <aside className="side">
      <div className="brand"><Logo size={30} /><h1>Transitloom</h1></div>
      <nav className="side-nav" aria-label={t('Panel')}>
        {link('', t('Overview'), LayoutDashboard)}
        {link('preview', t('Route preview'), MapIcon)}
        <p className="nav-title">{t('Agencies')}</p>
        {feeds?.map((feed) => {
          const health = feedHealth(feed)
          return (
            <a key={feed.id} href={`#feed/${feed.id}`} className="nav-item" aria-current={active === `feed/${feed.id}` ? 'page' : undefined} title={`${feed.name} · ${health.label}`}>
              <Building2 size={18} aria-hidden="true" />
              <span className="nav-agency">
                <span className="nav-label">{feed.name}</span>
                <span className="visually-hidden">{health.label}</span>
                {(feed.errors > 0 || health.tone !== 'ok' || feed.unpublished) && (
                  <span className="nav-status">
                    {feed.errors > 0
                      ? <span className="nav-errors">{feed.errors.toLocaleString(locale())}<span className="visually-hidden"> {t('problems')}</span></span>
                      : health.tone !== 'ok' && <span className={`nav-dot dot-${health.tone}`} aria-hidden="true" />}
                    {feed.unpublished && <span className="nav-pending">{t('Draft')}</span>}
                  </span>
                )}
              </span>
            </a>
          )
        })}
        {user.role === 'admin' && (
          <button type="button" className="nav-item nav-add" onClick={onAdd}><Plus size={18} aria-hidden="true" />{t('Add agency')}</button>
        )}
        <p className="nav-title">{t('Administration')}</p>
        {link('publishing', t('Publications'), RadioTower)}
        {user.role === 'admin' && link('settings', t('Settings'), Settings)}
      </nav>
      <details className="side-account">
        <summary className="side-user">
          <span className="avatar" aria-hidden="true">{user.email.charAt(0).toLocaleUpperCase(locale())}</span>
          <span className="side-email" title={user.email}>{user.email}<span className="side-role">{t(ROLES[user.role])}</span></span>
          <ChevronDown size={16} aria-hidden="true" />
        </summary>
        <button type="button" className="nav-item" onClick={onPassword}><KeyRound size={18} aria-hidden="true" />{t('Change password')}</button>
        <button type="button" className="nav-item" onClick={onLogout}><LogOut size={18} aria-hidden="true" />{t('Sign out')}</button>
      </details>
    </aside>
  )
}

export function NavigationDrawer({ children }: { children: ReactNode }) {
  const drawer = useRef<HTMLDialogElement>(null)
  return (
    <>
      <button type="button" className="icon-button" aria-label={t('Open menu')} aria-haspopup="dialog" onClick={() => drawer.current?.showModal()}>
        <Menu size={20} aria-hidden="true" />
      </button>
      <dialog className="nav-drawer" ref={drawer} aria-label={t('Panel')} onClick={(event) => {
        if (event.target === event.currentTarget || (event.target instanceof Element && event.target.closest('a,button'))) event.currentTarget.close()
      }}>
        <button type="button" className="icon-button drawer-close" aria-label={t('Close menu')}><X size={20} aria-hidden="true" /></button>
        {children}
      </dialog>
    </>
  )
}
