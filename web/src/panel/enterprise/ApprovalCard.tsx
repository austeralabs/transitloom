// Transitloom Enterprise License: see the LICENSE file in this folder.
import { useEffect, useState, type FormEvent } from 'react'
import { locale, msg, t } from '../../i18n'
import { AdminError, LicenseRequiredError, UnauthorizedError, type AdminApi, type PublishRequestRow } from '../adminApi'

const STATUS_LABELS: Record<PublishRequestRow['status'], string> = {
  pending: msg('Waiting for approval'),
  approved: msg('Approved'),
  rejected: msg('Returned for changes'),
}

const dateFormat = () => new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' })

type Props = {
  api: AdminApi
  isAdmin: boolean
  hasUnpublished: boolean
  busy: boolean
  reloadKey: number
  onApprove: (request: PublishRequestRow) => void
  onChanged: () => void
  onUnauthorized: () => void
}

/** Lets agency editors request a publish with a note, and administrators review and approve or return it. */
export function ApprovalCard({ api, isAdmin, hasUnpublished, busy, reloadKey, onApprove, onChanged, onUnauthorized }: Props) {
  const [requests, setRequests] = useState<PublishRequestRow[] | null>(null)
  const [licensed, setLicensed] = useState(true)
  const [note, setNote] = useState('')
  const [rejectingId, setRejectingId] = useState<string | null>(null)
  const [rejectNote, setRejectNote] = useState('')
  const [sending, setSending] = useState(false)
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  useEffect(() => {
    let active = true
    api.publishRequests().then(
      (loaded) => {
        if (active) {
          setLicensed(true)
          setRequests(loaded)
        }
      },
      (error) => {
        if (!active) return
        if (error instanceof UnauthorizedError) onUnauthorized()
        else if (error instanceof LicenseRequiredError) setLicensed(false)
      },
    )
    return () => {
      active = false
    }
  }, [api, reloadKey, onUnauthorized])

  if (!licensed || requests === null) return null

  const pending = requests.filter((item) => item.status === 'pending')
  const latestMine = !isAdmin ? requests[0] ?? null : null
  if (isAdmin && pending.length === 0) return null
  if (!isAdmin && !hasUnpublished && !latestMine) return null

  async function submitRequest(event: FormEvent) {
    event.preventDefault()
    setSending(true)
    setFeedback(null)
    try {
      const saved = await api.requestPublish(note)
      setRequests([saved, ...requests!.filter((item) => item.id !== saved.id)])
      setNote('')
      setFeedback({ kind: 'ok', text: t('Approval request sent to the city administrator.') })
      onChanged()
    } catch (error) {
      if (error instanceof UnauthorizedError) onUnauthorized()
      else setFeedback({ kind: 'error', text: error instanceof AdminError ? error.message : t('The action could not be completed. Try again.') })
    } finally {
      setSending(false)
    }
  }

  async function submitReject(event: FormEvent, id: string) {
    event.preventDefault()
    setSending(true)
    setFeedback(null)
    try {
      await api.rejectPublishRequest(id, rejectNote)
      setRejectingId(null)
      setRejectNote('')
      setRequests(await api.publishRequests())
      onChanged()
    } catch (error) {
      if (error instanceof UnauthorizedError) onUnauthorized()
      else setFeedback({ kind: 'error', text: error instanceof AdminError ? error.message : t('The action could not be completed. Try again.') })
    } finally {
      setSending(false)
    }
  }

  return (
    <section className="record-card approval-panel" aria-label={t('Publish approval')}>
      <div className="management-heading"><h3>{t('Publish approval')}</h3>{isAdmin && <span className="badge badge-warning">{t('Waiting for approval')} · {pending.length}</span>}</div>

      {!isAdmin && hasUnpublished && (
        <form className="editor-list" onSubmit={submitRequest}>
          <label className="field">
            <span>{t('What changed? (optional)')}</span>
            <input type="text" value={note} maxLength={500} placeholder={t('e.g. Winter timetable and 2 new lines')} onChange={(event) => setNote(event.target.value)} />
          </label>
          <div>
            <button type="submit" className="primary" disabled={busy || sending}>
              {sending ? t('Sending…') : t('Request publish approval')}
            </button>
          </div>
        </form>
      )}

      {!isAdmin && latestMine && (
        <div className="approval-request">
          <div className="calendar-head">
            <strong>{latestMine.feeds.join(', ')}</strong>
            <span className={`badge ${latestMine.status === 'approved' ? 'badge-ok' : latestMine.status === 'rejected' ? 'badge-bad' : 'badge-warning'}`}>
              {t(STATUS_LABELS[latestMine.status])}
            </span>
          </div>
          {latestMine.note && <p className="muted">{latestMine.note}</p>}
          {latestMine.reviewedBy && (
            <p className="muted">{t('Reviewed by {email}', { email: latestMine.reviewedBy })} · {dateFormat().format(new Date(latestMine.reviewedAt!))}</p>
          )}
          {latestMine.status === 'rejected' && latestMine.reviewNote && (
            <p role="alert" className="form-error">{latestMine.reviewNote}</p>
          )}
        </div>
      )}

      {isAdmin && pending.map((item) => (
        <div key={item.id} className="approval-request">
          <div className="calendar-head">
            <strong>{t('Requested by {email} for {feeds}', { email: item.requestedBy, feeds: item.feeds.join(', ') })}</strong>
            <span className="muted">{dateFormat().format(new Date(item.requestedAt))}</span>
          </div>
          {item.note && <p>{item.note}</p>}
          <div className="card-actions">
            <button type="button" className="primary" disabled={busy || sending} onClick={() => onApprove(item)}>
              {t('Review and publish')}
            </button>
            <button
              type="button"
              className="secondary"
              disabled={busy || sending}
              onClick={() => {
                setRejectingId(rejectingId === item.id ? null : item.id)
                setRejectNote('')
              }}
            >
              {t('Return for changes')}
            </button>
          </div>
          {rejectingId === item.id && (
            <form className="editor-list" onSubmit={(event) => void submitReject(event, item.id)}>
              <label className="field">
                <span>{t('What needs to be changed?')}</span>
                <input type="text" value={rejectNote} maxLength={500} required autoFocus onChange={(event) => setRejectNote(event.target.value)} />
              </label>
              <div className="card-actions">
                <button type="submit" className="secondary danger" disabled={sending}>{t('Send back')}</button>
                <button type="button" className="secondary" onClick={() => setRejectingId(null)}>{t('Cancel')}</button>
              </div>
            </form>
          )}
        </div>
      ))}

      {feedback && <p role={feedback.kind === 'error' ? 'alert' : 'status'} className={feedback.kind === 'error' ? 'form-error' : 'form-ok'}>{feedback.text}</p>}
    </section>
  )
}
