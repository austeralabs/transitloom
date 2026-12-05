import { useEffect, useState, type FormEvent } from 'react'
import { t } from '../i18n'
import { AdminError, UnauthorizedError, type AdminApi, type DomainStatus } from './adminApi'

/** Moves a self-hosted install from its IP address to a domain. The cloud's API answers 404, which hides this screen. */
export function DomainScreen({ api, onUnauthorized }: { api: AdminApi; onUnauthorized: () => void }) {
  const [status, setStatus] = useState<DomainStatus | null>(null)
  const [host, setHost] = useState('')
  const [own, setOwn] = useState(false)
  const [certificate, setCertificate] = useState('')
  const [privateKey, setPrivateKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    api.domain().then((loaded) => { setStatus(loaded); setHost(loaded.host ?? '') }, () => setError(t('The action could not be completed. Try again.')))
  }, [api])

  async function run(action: () => Promise<void>) {
    setBusy(true)
    setError(null)
    setSaved(false)
    try {
      await action()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failure instanceof AdminError ? failure.message : t('The action could not be completed. Try again.'))
    } finally {
      setBusy(false)
    }
  }

  function bind(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      const next = await api.setDomain(host, own)
      setStatus(next)
      setSaved(true)
      // With its own certificate the site is not on HTTPS until that is uploaded below.
      if (!own && !next.secure) window.location.assign(`https://${next.host}/panel.html`)
    })
  }

  function upload(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      await api.setDomainCertificate(certificate, privateKey)
      setCertificate('')
      setPrivateKey('')
      setSaved(true)
    })
  }

  if (status === null) return error ? <p role="alert" className="form-error">{error}</p> : <p role="status" className="muted">{t('Loading…')}</p>

  return (
    <div className="setup-form">
      {!status.secure && <p role="alert" className="form-error">{t('This connection is not encrypted. Bind a domain to protect your password.')}</p>}
      <form className="setup-form" onSubmit={bind}>
        <label className="field">
          <span>{t('Domain')}</span>
          <input value={host} required placeholder="map.example.com" autoComplete="off" onChange={(event) => setHost(event.target.value)} />
          <small>{t('First point this name’s DNS record at this server. The addresses given to Google and Moovit depend on it; if you change it later, you must send them the new address.')}</small>
        </label>
        <label className="check-row">
          <input type="checkbox" checked={own} onChange={(event) => setOwn(event.target.checked)} />
          <span>{t('I will upload my own certificate (if the server is not on the internet). Otherwise a certificate is obtained automatically; ports 80 and 443 must be open.')}</span>
        </label>
        <button type="submit" className="primary" disabled={busy}>{busy ? t('Checking') : t('Bind the domain')}</button>
      </form>

      {status.host && (
        <form className="setup-form" onSubmit={upload}>
          <h3 className="section-title">{t('Your own certificate')}</h3>
          <label className="field"><span>{t('Certificate (PEM)')}</span><textarea rows={5} value={certificate} required onChange={(event) => setCertificate(event.target.value)} /></label>
          <label className="field"><span>{t('Private key (PEM)')}</span><textarea rows={5} value={privateKey} required autoComplete="off" onChange={(event) => setPrivateKey(event.target.value)} /></label>
          <button type="submit" className="secondary" disabled={busy}>{t('Upload the certificate')}</button>
        </form>
      )}

      {status.host && status.secure && (
        <p className="muted">{t('If the first-run port is still open, close it:')} <code>cd /opt/transitloom &amp;&amp; sed -i '/^PROXY_PORT=/d' .env &amp;&amp; docker compose up -d</code></p>
      )}
      {saved && <p role="status" className="form-ok">{t('Saved.')}</p>}
      {error && <p role="alert" className="form-error">{error}</p>}
    </div>
  )
}
