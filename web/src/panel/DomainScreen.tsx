import { Globe, LockKeyhole, ShieldCheck, TriangleAlert } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { t } from '../i18n'
import { type AdminApi, type DomainStatus } from './adminApi'
import { Feedback, useRunner } from './FeedEditors'
import { useConfirm } from './Dialog'
import { useLeaveWarning } from './useLeaveWarning'

type Props = { api: AdminApi; status: DomainStatus; onChanged: (next: DomainStatus) => void; onUnauthorized: () => void }

/** The secure flag describes this browser connection, not the certificate on the destination host. */
export function DomainScreen({ api, status, onChanged, onUnauthorized }: Props) {
  const [host, setHost] = useState(status.host ?? '')
  const [own, setOwn] = useState(false)
  const [redirect, setRedirect] = useState<string | null>(null)
  const [certificate, setCertificate] = useState('')
  const [privateKey, setPrivateKey] = useState('')
  const uploadTask = useRunner(onUnauthorized)
  const { confirm, dialog } = useConfirm()
  const { run, busy: binding, message, setMessage } = useRunner(onUnauthorized)
  const busy = binding || uploadTask.busy
  const changed = host.trim() !== (status.host ?? '')
  useLeaveWarning(!!(changed || certificate || privateKey) && !redirect)

  useEffect(() => {
    if (redirect) window.location.assign(redirect)
  }, [redirect])

  async function bind(event: FormEvent) {
    event.preventDefault()
    if ((certificate || privateKey) && !await confirm({
      title: t('You have unsaved changes'), body: t('Binding the domain will clear the certificate fields.'),
      action: t('Bind the domain'), danger: true,
    })) return
    void run(async () => {
      const next = await api.setDomain(host.trim(), own)
      setCertificate('')
      setPrivateKey('')
      uploadTask.setMessage(null)
      setHost(next.host ?? '')
      onChanged(next)
      if (!own && !next.secure && next.host) setRedirect(`https://${next.host}/panel.html`)
    }, t('Saved.'))
  }

  function upload(event: FormEvent) {
    event.preventDefault()
    void uploadTask.run(async () => {
      await api.setDomainCertificate(certificate, privateKey)
      setCertificate('')
      setPrivateKey('')
    }, t('Saved.'))
  }

  return (
    <div className="settings-stack">
      {dialog}
      {!status.secure && <p role="alert" className="notice settings-warning"><TriangleAlert size={18} aria-hidden="true" />{t('This connection is not encrypted. Bind a domain to protect your password.')}</p>}
      <div className="settings-columns">
        <form className="record-card settings-card" onSubmit={bind}>
          <div className="management-heading">
            <h3><Globe size={18} aria-hidden="true" />{t('Panel address')}</h3>
            <span className={`badge ${status.secure ? 'badge-ok' : 'badge-warning'}`}>{status.secure ? 'HTTPS' : 'HTTP'}</span>
          </div>
          <label className="field">
            <span>{t('Domain')}</span>
            <input value={host} required disabled={busy} placeholder="map.example.com" autoComplete="off" spellCheck={false}
              onChange={event => { setHost(event.target.value); setMessage(null) }} />
          </label>
          <p className="muted">{t('First point this name’s DNS record at this server. The addresses given to Google and Moovit depend on it; if you change it later, you must send them the new address.')}</p>
          <label className="check-row">
            <input type="checkbox" disabled={busy} checked={own} onChange={event => { setOwn(event.target.checked); setMessage(null) }} />
            <span>{t('I will upload my own certificate (if the server is not on the internet). Otherwise a certificate is obtained automatically; ports 80 and 443 must be open.')}</span>
          </label>
          <Feedback message={message} />
          <button type="submit" className="primary" disabled={busy || !host.trim()}>{binding ? t('Checking…') : t('Bind the domain')}</button>
        </form>
        {status.host ? (
          <form className="record-card settings-card" onSubmit={upload}>
            <h3><LockKeyhole size={18} aria-hidden="true" />{t('Your own certificate')}</h3>
            <p className="muted">{status.host}</p>
            <label className="field"><span>{t('Certificate (PEM)')}</span><textarea rows={4} value={certificate} required disabled={busy || changed} spellCheck={false} onChange={event => { setCertificate(event.target.value); uploadTask.setMessage(null) }} /></label>
            <label className="field"><span>{t('Private key (PEM)')}</span><textarea rows={4} value={privateKey} required disabled={busy || changed} spellCheck={false} autoComplete="off" onChange={event => { setPrivateKey(event.target.value); uploadTask.setMessage(null) }} /></label>
            <Feedback message={uploadTask.message} />
            <button type="submit" className="secondary" disabled={busy || changed || !certificate.trim() || !privateKey.trim()}>{uploadTask.busy ? t('Checking…') : t('Upload the certificate')}</button>
          </form>
        ) : (
          <section className="record-card settings-card">
            <h3><ShieldCheck size={18} aria-hidden="true" />{t('Certificate')}</h3>
            <p className="muted">{own ? t('Bind the domain first, then upload its certificate and private key here.') : t('Transitloom will check HTTPS when you bind the domain.')}</p>
          </section>
        )}
      </div>
      {status.host && status.secure && (
        <div className="record-card settings-card">
          <p>{t('If the first-run port is still open, close it:')}</p>
          <pre className="code-sample"><code>cd /opt/transitloom &amp;&amp; sed -i '/^PROXY_PORT=/d' .env &amp;&amp; docker compose up -d</code></pre>
        </div>
      )}
    </div>
  )
}
