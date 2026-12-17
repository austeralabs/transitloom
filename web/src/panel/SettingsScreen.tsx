import { ChevronRight, Download, Globe, KeyRound, Settings, ShieldCheck, Users } from 'lucide-react'
import { locale, t } from '../i18n'
import type { AdminApi, AdminFeed, DomainStatus, LicenseStatus } from './adminApi'
import { DomainScreen } from './DomainScreen'
import { LicenseScreen } from './LicenseScreen'
import { UpdatesScreen } from './UpdatesScreen'
import { UsersScreen } from './enterprise/UsersScreen'

export type SettingsRoute = 'settings' | 'users' | 'domain' | 'updates' | 'license'

type Props = {
  active: SettingsRoute
  api: AdminApi
  feeds: AdminFeed[]
  email: string
  license: LicenseStatus | null
  domain: DomainStatus | null
  onPassword: () => void
  onLicense: (status: LicenseStatus) => void
  onDomain: (status: DomainStatus) => void
  onUnauthorized: () => void
}

export function SettingsScreen({ active, api, feeds, email, license, domain, onPassword, onLicense, onDomain, onUnauthorized }: Props) {
  const sections = [
    { id: 'users', title: t('Users'), icon: Users, text: t('Manage roles, agency access and account history.') },
    ...(domain ? [{ id: 'domain', title: t('Domain'), icon: Globe, text: t('Manage the panel address and HTTPS certificate.'), status: domain.host || t('No domain configured') }] : []),
    { id: 'updates', title: t('Updates'), icon: Download, text: t('Review the installed version and schedule server updates.') },
    ...(license?.required ? [{ id: 'license', title: t('License'), icon: ShieldCheck, text: t('View license details and install a new license.'),
      status: license.inGracePeriod || (license.restricted && license.expiresAt) ? t('Renewal needed') : license.restricted ? t('No license is installed.') : license.organization }] : []),
  ]
  const current = sections.find(section => section.id === active)
  return (
    <section className="transit-screen settings-screen" aria-label={t('Settings')}>
      {current ? (
        <>
          <nav className="tabs settings-links" aria-label={t('Settings')}>
            <a className="tab" href="#settings"><Settings size={16} aria-hidden="true" />{t('Settings')}</a>
            {sections.map(({ id, title, icon: Icon }) => (
              <a key={id} className={`tab ${id === active ? 'selected' : ''}`} aria-current={active === id ? 'page' : undefined} href={`#${id}`}>
                <Icon size={16} aria-hidden="true" />{title}
              </a>
            ))}
          </nav>
          <div className="transit-header"><h2>{current.title}</h2></div>
          {active === 'users' && <UsersScreen api={api} feeds={feeds} canOpenLicense={!!license?.required} onUnauthorized={onUnauthorized} />}
          {active === 'domain' && domain && <DomainScreen api={api} status={domain} onChanged={onDomain} onUnauthorized={onUnauthorized} />}
          {active === 'updates' && <UpdatesScreen api={api} onUnauthorized={onUnauthorized} />}
          {active === 'license' && license?.required && <LicenseScreen api={api} license={license} onChanged={onLicense} onUnauthorized={onUnauthorized} />}
        </>
      ) : (
        <>
          <div className="transit-header"><h2>{t('Settings')}</h2></div>
          <section className="record-card settings-account">
            <span className="avatar" aria-hidden="true">{email.charAt(0).toLocaleUpperCase(locale())}</span>
            <div><strong>{email}</strong><p className="muted">{t('City administrator')}</p></div>
            <button type="button" className="secondary" onClick={onPassword}><KeyRound size={16} aria-hidden="true" />{t('Change password')}</button>
          </section>
          <nav className="settings-grid" aria-label={t('Administration')}>
            {sections.map(section => (
              <a className="record-card settings-link" key={section.id} href={`#${section.id}`}>
                <section.icon size={21} aria-hidden="true" />
                <div>
                  <h3>{section.title}</h3>
                  <p className="muted">{section.text}</p>
                  {'status' in section && section.status && <span>{section.status}</span>}
                </div>
                <ChevronRight size={18} aria-hidden="true" />
              </a>
            ))}
          </nav>
        </>
      )}
    </section>
  )
}
