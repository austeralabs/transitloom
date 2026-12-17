import { useEffect, useRef, useState } from 'react'
import { locale, msg, t } from '../i18n'
import { AdminError, UnauthorizedError, type AdminApi, type UpdateStatus, type UpdateStep } from './adminApi'
import { useConfirm } from './Dialog'
import { Download, ExternalLink, Package, RefreshCw } from 'lucide-react'
import { installCommand } from '../docs/Command'

const STEPS: Record<UpdateStep, string> = {
  verify: msg('checking the release signature'),
  backup: msg('taking a backup'),
  pull: msg('downloading the new version'),
  restart: msg('restarting the server'),
  check: msg('checking the new version'),
  rollback: msg('returning to the previous version'),
  restore: msg('restoring the backup'),
}
const WEEK_MS = 7 * 24 * 60 * 60 * 1000

const dateOnly = (value: string) => new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(value))
const dateTime = (value: string) => new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' }).format(new Date(value))

/** Lists new releases and lets an admin update the server now or tonight. The server does the update itself. */
export function UpdatesScreen({ api, onUnauthorized }: { api: AdminApi; onUnauthorized: () => void }) {
  const [now, setNow] = useState(Date.now)
  const [attempt, setAttempt] = useState(0)
  const [status, setStatus] = useState<UpdateStatus | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const { confirm, dialog } = useConfirm()
  // The version the page was loaded with: an update to a newer one needs a reload to load the new panel.
  const firstVersion = useRef<string | null>(null)

  useEffect(() => {
    let current = true
    api.updates().then((loaded) => {
      if (!current) return
      setNow(Date.now())
      firstVersion.current ??= loaded.current
      setStatus(loaded)
    }, (failure) => {
      if (!current) return
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setLoadError(failure instanceof AdminError ? failure.message : t('The action could not be completed. Try again.'))
    })
    return () => { current = false }
  }, [api, onUnauthorized, attempt])

  // While the server restarts, requests fail; the poll keeps going and shows nothing for those failures.
  const active = status !== null && (status.request !== null || status.progress?.state === 'running')
  useEffect(() => {
    if (!active || busy) return
    let current = true
    let pending = false
    const timer = window.setInterval(async () => {
      if (pending) return
      pending = true
      try {
        const loaded = await api.updates()
        if (current) {
          setStatus(loaded)
          setNow(Date.now())
        }
      } catch (failure) {
        if (current && failure instanceof UnauthorizedError) onUnauthorized()
      } finally {
        pending = false
      }
    }, 5000)
    return () => {
      current = false
      window.clearInterval(timer)
    }
  }, [active, busy, api, onUnauthorized])

  useEffect(() => {
    if (status?.progress?.state === 'done' && status.progress.to === status.current && firstVersion.current !== status.current) window.location.reload()
  }, [status])

  async function run(action: () => Promise<UpdateStatus>) {
    setBusy(true)
    setError(null)
    try {
      setStatus(await action())
      setNow(Date.now())
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failure instanceof AdminError ? failure.message : t('The action could not be completed. Try again.'))
    } finally {
      setBusy(false)
    }
  }

  async function plan(version: string, when: 'now' | 'tonight') {
    const yes = await confirm({
      title: t('Update to {v0}?', { v0: version }),
      body: t('Route planning stops for a few minutes during the update. A backup is taken first. If the new version does not start correctly, the previous version and its data are restored automatically.'),
      action: when === 'now' ? t('Update now') : t('Update tonight at 02:00'),
    })
    if (yes) void run(() => api.planUpdate(version, when))
  }

  if (status === null) return loadError ? (
    <div className="record-card settings-card">
      <p role="alert" className="form-error">{loadError}</p>
      <button type="button" className="secondary" onClick={() => { setLoadError(null); setAttempt(attempt + 1) }}><RefreshCw size={16} aria-hidden="true" />{t('Try again')}</button>
    </div>
  ) : <p role="status" className="muted">{t('Loading…')}</p>

  return (
    <>
      {dialog}
      <UpdateDetails status={status} busy={busy} now={now} error={error} onPlan={plan} onCancel={() => void run(() => api.cancelUpdate())} />
    </>
  )
}

type UpdateDetailsProps = {
  status: UpdateStatus
  now: number
  busy: boolean
  error: string | null
  onPlan: (version: string, when: 'now' | 'tonight') => void
  onCancel: () => void
}

export function UpdateDetails({ status, now, busy, error, onPlan, onCancel }: UpdateDetailsProps) {
  const progress = status.progress
  const recent = progress !== null && now - new Date(progress.updatedAt).getTime() < WEEK_MS
  const startsSoon = status.request !== null && new Date(status.request.at).getTime() - now < 60_000
  const active = status.request !== null || progress?.state === 'running'
  const canUpdate = status.updater && !active

  const upToDate = status.checkEnabled && !status.checkFailed && status.checkedAt && !status.releases.length && !active

  return (
    <div className="settings-stack">
      <section className="record-card settings-card">
        <div className="management-heading">
          <h3><Package size={18} aria-hidden="true" />{t('Installed version')}</h3>
          <span className="badge badge-edit">{t('Version {v0}', { v0: status.current })}</span>
        </div>
        {status.current === 'dev' ? (
          <p className="muted">{t('This is a development build; updates from the panel are off.')}</p>
        ) : <>
          {status.checkedAt && <p className="muted">{t('Last checked: {v0}', { v0: dateTime(status.checkedAt) })}</p>}
          {!status.checkEnabled && <p role="status" className="notice">{t('The release check is turned off on this server (TRANSITLOOM_UPDATE_CHECK).')}</p>}
          {status.checkFailed && <p role="status" className="notice">{t('The latest releases could not be checked. The server will try again later.')}</p>}
          {upToDate && <p className="form-ok">{t('Transitloom is up to date.')}</p>}
          {status.request && (
            <>
              <p role="status" className="notice">
                {startsSoon
                  ? t('Update to {v0} starts within a minute.', { v0: status.request.version })
                  : t('Update to {v0} is planned for {v1}.', { v0: status.request.version, v1: dateTime(status.request.at) })}
              </p>
              <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t('Cancel the update')}</button>
            </>
          )}

          {progress?.state === 'running' && (
            <p role="status" className="notice">{t('Updating from {v0} to {v1}: {step}', { v0: progress.from, v1: progress.to, step: t(STEPS[progress.step]) })}</p>
          )}
          {recent && progress?.state === 'done' && <p role="status" className="form-ok">{t('Updated to {v0}.', { v0: progress.to })}</p>}
          {recent && progress?.state === 'failed' && <p role="alert" className="form-error">{t('The update to {v0} failed before anything changed. The server still runs {v1}.', { v0: progress.to, v1: progress.from })}</p>}
          {recent && progress?.state === 'rolled_back' && <p role="alert" className="form-error">{t('The update to {v0} did not start correctly, so the previous version {v1} was restored.', { v0: progress.to, v1: progress.from })}</p>}
          {recent && progress?.state === 'rollback_failed' && <p role="alert" className="form-error">{t('The update to {v0} failed and the previous version could not be restored automatically. See /opt/transitloom/update.log on the server.', { v0: progress.to })}</p>}
        </>}
        {error && <p role="alert" className="form-error">{error}</p>}
      </section>
      {status.current !== 'dev' && <>
        {status.releases.map((release, index) => (
          <section key={release.version} className="record-card settings-card update-release">
            <div className="management-heading">
              <h3><Download size={17} aria-hidden="true" />{release.name || release.version}</h3>
              <time dateTime={release.publishedAt} className="muted">{dateOnly(release.publishedAt)}</time>
            </div>
            {index === 0 && canUpdate && (
              <div className="card-actions">
                <button type="button" className="primary" disabled={busy} onClick={() => onPlan(release.version, 'now')}>{t('Update now')}</button>
                <button type="button" className="secondary" disabled={busy} onClick={() => onPlan(release.version, 'tonight')}>{t('Update tonight at 02:00')}</button>
              </div>
            )}
            {release.notes && <details open={index === 0}><summary>{t('Release notes')}</summary><p>{release.notes}</p></details>}
            <a href={release.url} rel="noreferrer" target="_blank">{t('Release notes on GitHub')} <ExternalLink size={14} aria-hidden="true" /></a>
          </section>
        ))}
        {!status.updater && <div className="record-card settings-card">
          <p>{t('Updates from the panel are not available on this server. Run the install command on the server to update:')}</p>
          <pre className="code-sample"><code>{installCommand()}</code></pre>
        </div>}
      </>}
    </div>
  )
}
