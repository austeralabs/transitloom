import { locale, t, msg } from '../i18n'
import { Check, KeyRound, ShieldCheck } from 'lucide-react'
import { useLeaveWarning } from './useLeaveWarning'
import { useState, type FormEvent } from 'react'
import { AdminError, UnauthorizedError, type AdminApi, type LicenseStatus } from './adminApi'

const FEATURES = [msg('Multiple users'), msg('Action history'), msg('Multiple cities'), msg('Support and update assurance')]
// The server keeps a license usable for this many days after it expires.
const GRACE_DAYS = 14
const dateFormat = () => new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' })

/** Shown where a feature needs a license. Admins are pointed to the license screen. */
export function LicenseNotice({ canOpenLicense }: { canOpenLicense: boolean }) {
  return (
    <p role="status" className="notice">{t('This feature needs a license.')}{canOpenLicense && <>{' '}<a href="#license">{t('Go to the license screen')}</a></>}
    </p>
  )
}

export function LicenseScreen({ api, license, onChanged, onUnauthorized }: { api: AdminApi; license: LicenseStatus; onChanged: (license: LicenseStatus) => void; onUnauthorized: () => void }) {
  const [token, setToken] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const [busy, setBusy] = useState(false)

  useLeaveWarning(!!token.trim())

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    setSaved(false)
    try {
      const updated = await api.installLicense(token.trim())
      setToken('')
      setSaved(true)
      onChanged(updated)
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failure instanceof AdminError ? failure.message : t('The license could not be installed. Try again.'))
    } finally {
      setBusy(false)
    }
  }

  const expires = license.expiresAt ? new Date(license.expiresAt) : null
  const graceEnds = expires ? new Date(expires.getTime() + GRACE_DAYS * 24 * 60 * 60 * 1000) : null

  return (
    <div className="settings-columns">
      <section className="record-card settings-card">
        <h3><ShieldCheck size={18} aria-hidden="true" />{t('License status')}</h3>
        {license.restricted ? (
          <p className="notice">{license.expiresAt ? t('License expired') : t('No license is installed.')}</p>
        ) : license.inGracePeriod && graceEnds ? (
          <p className="notice">{t('The license has expired. All features stay open until {v1}.', { v1: dateFormat().format(graceEnds) })}</p>
        ) : (
          <dl className="facts">
            <div><dt>{t('Organization')}</dt><dd>{license.organization}</dd></div>
            {expires && <div><dt>{t('Validity')}</dt><dd>{t('Until {v0}', { v0: dateFormat().format(expires) })}</dd></div>}
          </dl>
        )}
        <h4>{t('Licensed features')}</h4>
        <ul className="license-options">
          {FEATURES.map(feature => <li key={feature}><Check size={16} aria-hidden="true" />{t(feature)}</li>)}
        </ul>
      </section>

      <form className="record-card settings-card" onSubmit={submit}>
        <h3><KeyRound size={18} aria-hidden="true" />{license.restricted ? t('Install the license') : t('Renew license')}</h3>
        <label className="field">
          <span>{t('License text')}</span>
          <textarea
            rows={6} disabled={busy} autoComplete="off" spellCheck={false}
            value={token}
            required
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'license-error' : undefined}
            onChange={(event) => { setToken(event.target.value); setSaved(false); setError(null) }}
          />
        </label>
        {error && <p id="license-error" role="alert" className="form-error">{error}</p>}
        {saved && <p role="status" className="form-ok">{t('License installed.')}</p>}
        <button type="submit" className="primary" disabled={busy || token.trim() === ''}>{busy ? t('Loading…') : t('Install the license')}</button>
      </form>
    </div>
  )
}
