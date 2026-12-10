import { useEffect, useRef, useState } from 'react'
import { locale, msg, t } from '../i18n'
import { AdminError, UnauthorizedError, type AdminApi, type UpdateStatus, type UpdateStep } from './adminApi'
import { useConfirm } from './Dialog'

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
const INSTALL_COMMAND = 'curl -fsSL https://raw.githubusercontent.com/transitloom/transitloom/main/deploy/install.sh | sudo bash'

const dateOnly = (value: string) => new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(value))
const dateTime = (value: string) => new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' }).format(new Date(value))

/** Lists new releases and lets an admin update the server now or tonight. The server does the update itself. */
export function UpdatesScreen({ api, onUnauthorized }: { api: AdminApi; onUnauthorized: () => void }) {
  const [status, setStatus] = useState<UpdateStatus | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const { confirm, dialog } = useConfirm()
  // The version the page was loaded with: an update to a newer one needs a reload to load the new panel.
  const firstVersion = useRef<string | null>(null)

  useEffect(() => {
    api.updates().then((loaded) => {
      firstVersion.current ??= loaded.current
      setStatus(loaded)
    }, (failure) => {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setLoadError(failure instanceof AdminError ? failure.message : t('The action could not be completed. Try again.'))
    })
  }, [api, onUnauthorized])

  // While the server restarts, requests fail; the poll keeps going and shows nothing for those failures.
  const active = status !== null && (status.request !== null || status.progress?.state === 'running')
  useEffect(() => {
    if (!active) return
    const timer = window.setInterval(() => {
      api.updates().then(setStatus, (failure) => {
        if (failure instanceof UnauthorizedError) onUnauthorized()
      })
    }, 5000)
    return () => window.clearInterval(timer)
  }, [active, api, onUnauthorized])

  useEffect(() => {
    if (status?.progress?.state === 'done' && status.progress.to === status.current && firstVersion.current !== status.current) window.location.reload()
  }, [status])

  async function run(action: () => Promise<UpdateStatus>) {
    setBusy(true)
    setError(null)
    try {
      setStatus(await action())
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

  if (status === null) return loadError ? <p role="alert" className="form-error">{loadError}</p> : <p role="status" className="muted">{t('Loading…')}</p>

  const progress = status.progress
  const recent = progress !== null && Date.now() - new Date(progress.updatedAt).getTime() < WEEK_MS
  const startsSoon = status.request !== null && new Date(status.request.at).getTime() - Date.now() < 60_000
  const canUpdate = status.updater && status.request === null && progress?.state !== 'running'

  return (
    <div className="setup-form">
      {dialog}
      <h3 className="section-title">{t('Version {v0}', { v0: status.current })}</h3>

      {status.current === 'dev' ? (
        <p className="muted">{t('This is a development build; updates from the panel are off.')}</p>
      ) : (
        <>
          {!status.checkEnabled && <p role="status" className="notice">{t('The release check is turned off on this server (TRANSITLOOM_UPDATE_CHECK).')}</p>}
          {status.checkFailed && <p role="status" className="notice">{t('The latest releases could not be checked. The server will try again later.')}</p>}
          {status.checkedAt && <p className="muted">{t('Last checked: {v0}', { v0: new Date(status.checkedAt).toLocaleString(locale()) })}</p>}
          {status.checkedAt && status.releases.length === 0 && progress?.state !== 'running' && <p>{t('Transitloom is up to date.')}</p>}

          {status.releases.map((release, index) => (
            <section key={release.version} className="editor-card">
              <h4>{release.name || release.version}</h4>
              <p className="muted">{dateOnly(release.publishedAt)}</p>
              <a href={release.url} rel="noreferrer" target="_blank">{t('Release notes on GitHub')}</a>
              <p style={{ whiteSpace: 'pre-wrap' }}>{release.notes}</p>
              {index === 0 && canUpdate && (
                <div>
                  <button type="button" className="primary" disabled={busy} onClick={() => void plan(release.version, 'now')}>{t('Update now')}</button>{' '}
                  <button type="button" className="secondary" disabled={busy} onClick={() => void plan(release.version, 'tonight')}>{t('Update tonight at 02:00')}</button>
                </div>
              )}
            </section>
          ))}

          {!status.updater && (
            <>
              <p className="notice">{t('Updates from the panel are not available on this server. Run the install command on the server to update:')}</p>
              <p><code style={{ overflowWrap: 'anywhere' }}>{INSTALL_COMMAND}</code></p>
            </>
          )}

          {status.request && (
            <>
              <p role="status" className="notice">
                {startsSoon
                  ? t('Update to {v0} starts within a minute.', { v0: status.request.version })
                  : t('Update to {v0} is planned for {v1}.', { v0: status.request.version, v1: dateTime(status.request.at) })}
              </p>
              <button type="button" className="secondary" disabled={busy} onClick={() => void run(() => api.cancelUpdate())}>{t('Cancel the update')}</button>
            </>
          )}

          {progress?.state === 'running' && (
            <p role="status" className="notice">{t('Updating from {v0} to {v1}: {step}', { v0: progress.from, v1: progress.to, step: t(STEPS[progress.step]) })}</p>
          )}
          {recent && progress?.state === 'done' && <p role="status" className="form-ok">{t('Updated to {v0}.', { v0: progress.to })}</p>}
          {recent && progress?.state === 'failed' && <p role="alert" className="form-error">{t('The update to {v0} failed before anything changed. The server still runs {v1}.', { v0: progress.to, v1: progress.from })}</p>}
          {recent && progress?.state === 'rolled_back' && <p role="alert" className="form-error">{t('The update to {v0} did not start correctly, so the previous version {v1} was restored.', { v0: progress.to, v1: progress.from })}</p>}
          {recent && progress?.state === 'rollback_failed' && <p role="alert" className="form-error">{t('The update to {v0} failed and the previous version could not be restored automatically. See /opt/transitloom/update.log on the server.', { v0: progress.to })}</p>}
        </>
      )}

      {error && <p role="alert" className="form-error">{error}</p>}
    </div>
  )
}
