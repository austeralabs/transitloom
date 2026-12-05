import { locale, t, msg } from '../i18n'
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
    <div className="editor-list">
      <section className="editor-card" aria-label={t('License status')}>
        {license.restricted ? (
          <>
            <p className="notice">{t('No license is installed.')}</p>
            <p>{t('A license opens the following:')}</p>
            <ul className="license-features">
              {FEATURES.map((feature) => <li key={feature}>{t(feature)}</li>)}
            </ul>
          </>
        ) : license.inGracePeriod && graceEnds ? (
          <p className="notice">{t('The license has expired. All features stay open until {v1}.', { v1: dateFormat().format(graceEnds) })}</p>
        ) : (
          <dl className="facts">
            <div><dt>{t('Organization')}</dt><dd>{license.organization}</dd></div>
            {expires && <div><dt>{t('Validity')}</dt><dd>{t('Until {v0}', { v0: dateFormat().format(expires) })}</dd></div>}
          </dl>
        )}
      </section>

      <form className="editor-card" onSubmit={submit}>
        <label className="field field-grow">
          <span>{t('License text')}</span>
          <textarea
            className="license-text"
            rows={4}
            value={token}
            required
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'license-error' : undefined}
            onChange={(event) => setToken(event.target.value)}
          />
        </label>
        {error && <p id="license-error" role="alert" className="form-error">{error}</p>}
        {saved && <p role="status" className="form-ok">{t('License installed.')}</p>}
        <button type="submit" className="primary" disabled={busy || token.trim() === ''}>{busy ? t('Loading…') : t('Install the license')}</button>
      </form>
    </div>
  )
}
