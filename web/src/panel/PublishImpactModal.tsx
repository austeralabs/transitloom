import { useEffect, useState } from 'react'
import { locale, t } from '../i18n'
import type { AdminApi, PublishImpactPreview } from './adminApi'
import { Modal } from './Dialog'

type Props = {
  api: AdminApi
  approvingFrom?: string | null
  onConfirm: () => void
  onCancel: () => void
}

/** Shows how lines, served stops and trip counts change before an administrator publishes. */
export function PublishImpactModal({ api, ...props }: Props) {
  const [preview, setPreview] = useState<PublishImpactPreview | null>()
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let active = true
    api.publishPreview()
      .then((loaded) => {
        if (active) setPreview(loaded)
      })
      .catch(() => {
        if (active) setPreview(null)
      })
    return () => {
      active = false
    }
  }, [api, attempt])

  function retry() {
    setPreview(undefined)
    setAttempt((value) => value + 1)
  }

  return <PublishImpactDialog {...props} preview={preview} onRetry={retry} />
}

type DialogProps = Omit<Props, 'api'> & {
  preview: PublishImpactPreview | null | undefined
  onRetry: () => void
}

export function PublishImpactDialog({ preview, approvingFrom, onConfirm, onCancel, onRetry }: DialogProps) {
  return (
    <Modal title={t('Publish the changes?')} onClose={onCancel}>
      <p>{t('The changes are checked and opened to riders. If some data has problems, its old version is used; the new routing engine is tested first, and if that fails the running engine stays.')}</p>

      <section aria-label={t('Rider impact preview')} className="editor-list">
        <h3>{t('Rider impact preview')}</h3>
        {preview === undefined && <p role="status" className="muted">{t('Loading…')}</p>}
        {preview === null && <p role="alert" className="form-error">{t('Could not load the rider impact preview. Try again before publishing.')}</p>}
        {preview?.feeds.length === 0 && (
          <p className="muted">{t('No line or stop differences from the running release.')}</p>
        )}
        {preview?.feeds.map((item) => (
          <div key={item.feed} className="editor-card">
            <div className="calendar-head">
              <strong>{item.feed}</strong>
              {item.isNew
                ? <span className="badge badge-ok">{t('First publish')}</span>
                : <span className="muted">{t('Trips: {before} → {after}', { before: item.tripsBefore.toLocaleString(locale()), after: item.tripsAfter.toLocaleString(locale()) })}</span>}
            </div>
            {item.linesAdded.length > 0 && (
              <p className="muted">{t('Added lines: {lines}', { lines: item.linesAdded.join(', ') })}</p>
            )}
            {item.linesRemoved.length > 0 && (
              <p className="form-error">{t('Lines losing all trips: {lines}', { lines: item.linesRemoved.join(', ') })}</p>
            )}
            {item.stopsAdded > 0 && (
              <p className="muted">{t('+{count} served stop|+{count} served stops', { count: item.stopsAdded.toLocaleString(locale()) })}</p>
            )}
            {item.stopsRemoved > 0 && (
              <p className="form-error">{t('{count} stop loses service|{count} stops lose service', { count: item.stopsRemoved.toLocaleString(locale()) })}</p>
            )}
          </div>
        ))}
      </section>

      <div className="modal-actions">
        <button type="button" className="secondary" onClick={onCancel}>{t('Cancel')}</button>
        {preview === null && <button type="button" className="primary" onClick={onRetry}>{t('Try again')}</button>}
        {preview && (
          <button type="button" className="primary" onClick={onConfirm}>
            {approvingFrom ? t('Approve and publish') : t('Publish')}
          </button>
        )}
      </div>
    </Modal>
  )
}
