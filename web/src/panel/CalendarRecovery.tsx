import { useEffect, useState } from 'react'
import { recoveryChange } from './recoveryChange'
import { serviceDate } from '../format'
import { msg, t } from '../i18n'
import { AdminError, LicenseRequiredError, UnauthorizedError, type PanelUserRow, type CalendarChange, type CalendarIssue, type CalendarReview } from './adminApi'
import { Modal } from './Dialog'
import { Feedback, useRunner, type EditorProps } from './FeedEditors'
import { DayFields, type ScheduleDraft } from './LineForm'
import { LoadError } from './LoadError'
import { hasUnsaved, useFormClose } from './useLeaveWarning'

const reasons = { missing: msg('Missing calendar'), expired: msg('Expired'), expiring: msg('Calendar ends soon') }

type FormProps = {
  issues: CalendarIssue[]
  busy: boolean
  onSave: (change: CalendarChange) => void
  onCancel?: () => void
}

export function RecoveryForm({ issues, busy, onSave, onCancel }: FormProps) {
  const [ids, setIds] = useState<string[]>([])
  const [draft, setDraft] = useState<ScheduleDraft>({ key: 0, days: Array(7).fill(false), start: '', end: '', bands: [] })
  const [reference, setReference] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const change = recoveryChange(ids, draft, reference, confirmed)
  return (
    <form className="live-alert-form" onSubmit={event => {
      event.preventDefault()
      if (change && !busy) onSave(change)
    }}>
      <p>{t('Select only calendars with the same days and dates. This replaces their weekly periods. Special dates stay unchanged.')}</p>
      <div className="calendar-issues">
        {issues.map(({ serviceId, reason, tripCount, lines, endDate }) => (
          <label key={serviceId}>
            <input type="checkbox" checked={ids.includes(serviceId)} onChange={event => {
              setConfirmed(false)
              setIds(event.target.checked ? [...ids, serviceId] : ids.filter(id => id !== serviceId))
            }} />
            <span><strong>{serviceId}</strong> · {t(reasons[reason])} {serviceDate(endDate)} · {t('{v0} trip|{v0} trips', { v0: tripCount })}
              <br />{lines.join(', ')}</span>
          </label>
        ))}
      </div>
      <DayFields draft={draft} onChange={next => { setConfirmed(false); setDraft(next) }} />
      <label className="field">
        <span>{t('Timetable reference')}</span>
        <input required maxLength={500} value={reference} onChange={event => { setConfirmed(false); setReference(event.target.value) }} />
      </label>
      <label><input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} /> {t('I checked the days, dates and trip times against the agency timetable.')}</label>
      <div className="modal-actions">
        <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t('Cancel')}</button>
        <button type="submit" className="primary" disabled={busy || !change}>{t('Save to draft')}</button>
      </div>
    </form>
  )
}

export function CalendarEditors({ agency, users }: { agency: string; users: PanelUserRow[] }) {
  const editors = users.filter(user => user.role === 'editor' && !user.disabled && !user.locked && user.feedNames.includes(agency))
  return editors.length
    ? <p>{t('Agency editors who can update this timetable')} · {editors.map(user => user.email).join(', ')}</p>
    : <p>{t('No active agency editor. The administrator must update this timetable.')} <a href="#users">{t('Assign an editor')}</a></p>
}

// Only mounted for administrators looking at an agency with affected trips.
function CalendarContacts({ api, agency, onUnauthorized }: Pick<EditorProps, 'api' | 'onUnauthorized'> & { agency: string }) {
  const [users, setUsers] = useState<PanelUserRow[] | null>(null)
  const [notice, setNotice] = useState('')
  useEffect(() => {
    let current = true
    api.users().then(list => { if (current) setUsers(list) }, error => {
      if (!current) return
      if (error instanceof UnauthorizedError) onUnauthorized()
      else setNotice(error instanceof LicenseRequiredError
        ? t('The administrator is responsible for updating this timetable.')
        : t('Could not check agency editor assignments.'))
    })
    return () => { current = false }
  }, [api, onUnauthorized])
  if (!users) return notice ? <p>{notice}</p> : null
  return <CalendarEditors agency={agency} users={users} />
}

export function CalendarRecovery({ api, feedId, onUnauthorized, onChanged, adminAgency }: EditorProps & { adminAgency?: string }) {
  const [review, setReview] = useState<CalendarReview | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [open, setOpen] = useState(false)
  const [stale, setStale] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [pendingEdit, setPendingEdit] = useState(false)
  const { message, busy, run, setMessage } = useRunner(onUnauthorized)
  const { close, dialog } = useFormClose(dirty, () => {
    setDirty(false)
    setOpen(false)
    setMessage(null)
    if (stale) {
      setStale(false)
      setReview(null)
      setAttempt(attempt + 1)
    }
  })

  useEffect(() => {
    let current = true
    void run(async () => {
      const result = await api.calendarReview(feedId)
      if (current) setReview(result)
    })
    return () => { current = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, feedId, attempt])

  if (!review) return message ? <LoadError message={message.text} retry={() => setAttempt(attempt + 1)} /> : null
  if (!review.issues.length) return null
  const title = t('Check calendar coverage')
  return (
    <section className="calendar-attention">
      <div>
        <strong>{t('{count} calendar needs review|{count} calendars need review', { count: review.issues.length })}</strong>
        {adminAgency && <CalendarContacts api={api} agency={adminAgency} onUnauthorized={onUnauthorized} />}
        <p>{t('Ask the agency for its current timetable. If trip times have changed, update the lines too.')}</p>
      </div>
      <button type="button" className="secondary" onClick={() => {
        const pending = hasUnsaved()
        setPendingEdit(pending)
        if (!pending) setOpen(true)
      }}>{title}</button>
      {pendingEdit && <p role="alert">{t('Save or discard your other edits before updating calendars.')}</p>}
      {open && <Modal title={title} wide onClose={() => { if (!busy) close() }}>
        {dialog}
        <div onChange={() => setDirty(true)}>
          <RecoveryForm issues={review.issues} busy={busy || stale} onCancel={close} onSave={change => void run(async () => {
            try {
              await api.recoverCalendar(feedId, review.revision, change)
            } catch (error) {
              if (error instanceof AdminError && error.status === 409) setStale(true)
              throw error
            }
            onChanged()
          })} />
        </div>
        <Feedback message={message} />
        {stale && <button type="button" className="secondary" onClick={close}>{t('Reload calendar')}</button>}
      </Modal>}
    </section>
  )
}
