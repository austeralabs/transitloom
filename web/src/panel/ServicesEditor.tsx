import { CalendarRecovery } from './CalendarRecovery'
import { LoadError } from './LoadError'
import { useEffect, useState, type FormEvent } from 'react'
import { CalendarDays, ChevronDown, CircleHelp, Clock3, Pencil, Save, TriangleAlert } from 'lucide-react'
import { locale, msg, t } from '../i18n'
import { dayLabel, daysUntil, extendEnd, fromDateInput, serviceDate, serviceStatus } from '../format'
import { type AdminCalendarDate, type AdminCalendarDates, type AdminService } from './adminApi'
import { Feedback, useRunner, type EditorProps } from './FeedEditors'
import { useConfirm } from './Dialog'
import { leaveUnsaved, useLeaveWarning } from './useLeaveWarning'
import { DayFields, type ScheduleDraft } from './LineForm'

const SAVED = msg('Saved. Riders will see it once published.')
const DAY_LABELS = [msg('Mon'), msg('Tue'), msg('Wed'), msg('Thu'), msg('Fri'), msg('Sat'), msg('Sun')]

function displayDate(raw: string) {
  const iso = serviceDate(raw)
  return iso ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(iso + 'T00:00:00')) : t('Unknown')
}

function CalendarDatesCard({ api, feedId, services, onChanged, onUnauthorized }: EditorProps & { services: AdminService[] }) {
  const [attempt, setAttempt] = useState(0)
  const [calendar, setCalendar] = useState<AdminCalendarDates | null>(null)
  const [serviceId, setServiceId] = useState('')
  const [date, setDate] = useState('')
  const [exceptionType, setExceptionType] = useState<'1' | '2'>('2')
  const { confirm, dialog } = useConfirm()
  useLeaveWarning(date !== '')
  const { message, busy, run } = useRunner(onUnauthorized)

  useEffect(() => {
    let current = true
    void run(async () => {
      const loaded = await api.calendarDates(feedId)
      if (current) setCalendar(loaded)
    })
    return () => {
      current = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, feedId, attempt])

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!serviceId.trim() || !date) return
    void run(async () => {
      await api.saveCalendarDate(feedId, { serviceId: serviceId.trim(), date: fromDateInput(date), exceptionType })
      setDate('')
      onChanged()
      setCalendar(await api.calendarDates(feedId))
    }, t(SAVED))
  }

  async function remove(entry: AdminCalendarDate) {
    if (!(await confirm({
      title: t('Remove exception?'),
      body: t('The regular schedule for {id} will apply again on {date}.', { id: entry.serviceId, date: displayDate(entry.date) }),
      action: t('Remove'), danger: true,
    }))) return
    void run(async () => {
      await api.removeCalendarDate(feedId, entry.serviceId, entry.date)
      setCalendar(await api.calendarDates(feedId))
      onChanged()
    }, t(SAVED))
  }

  const datesOnly = calendar?.serviceIds.filter((id) => !services.some((service) => service.id === id)) ?? []

  return (
    <section className="editor-card exceptions">
      {dialog}
      <h3>{t('Special days and holidays')}</h3>
      <p className="muted field-help">{t('Add or cancel a calendar on specific dates, such as public holidays or special event days (calendar_dates.txt).')}</p>
      <form className="live-alert-form" onSubmit={submit}>
        <div className="form-row">
          <label className="field field-grow">
            <span>{t('Calendar ID')}</span>
            {services.length > 0 ? (
              <select value={serviceId} required onChange={(event) => setServiceId(event.target.value)}>
                <option value="">{t('Choose')}</option>
                {services.map((s) => (
                  <option key={s.id} value={s.id}>{s.id} · {dayLabel(s.days)}</option>
                ))}
                {datesOnly.map((id) => (
                  <option key={id} value={id}>{id}</option>
                ))}
              </select>
            ) : (
              <>
                <input list="calendar-ids" value={serviceId} maxLength={200} required onChange={(event) => setServiceId(event.target.value)} />
                <datalist id="calendar-ids">{datesOnly.map((id) => <option key={id} value={id} />)}</datalist>
              </>
            )}
          </label>
          <label className="field">
            <span>{t('Date')}</span>
            <input type="date" value={date} required onChange={(event) => setDate(event.target.value)} />
          </label>
          <label className="field">
            <span>{t('Exception')}</span>
            <select value={exceptionType} onChange={(event) => setExceptionType(event.target.value as '1' | '2')}>
              <option value="2">{t('Cancel service on this date')}</option>
              <option value="1">{t('Add service on this date')}</option>
            </select>
          </label>
        </div>
        <div>
          <button type="submit" className="primary" disabled={!calendar || busy || !serviceId.trim() || !date}>{busy ? t('Saving…') : t('Add exception')}</button>
        </div>
        {!calendar && message ? <LoadError message={message.text} retry={() => setAttempt(attempt + 1)} /> : <Feedback message={message} />}
      </form>
      {calendar && calendar.dates.length === 0 && <p className="muted">{t('No exceptions yet.')}</p>}
      {calendar && calendar.dates.length > 0 && (
        <ul className="live-alerts">
          {calendar.dates.map((entry) => (
            <li key={`${entry.serviceId}-${entry.date}`} className="live-alert-item">
              <div className="live-alert-body">
                <div className="live-alert-head">
                  <span className={`badge ${entry.exceptionType === '1' ? 'badge-ok' : 'badge-warning'}`}>
                    {entry.exceptionType === '1' ? t('Service added') : t('Service cancelled')}
                  </span>
                  <span className="muted">{entry.serviceId}</span>
                  {entry.edited && <span className="badge badge-edit">{t('Corrected')}</span>}
                </div>
                <strong>{displayDate(entry.date)}</strong>
              </div>
              <button type="button" className="secondary danger" disabled={busy} onClick={() => void remove(entry)}>{t('Remove')}</button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

export function ServicesEditor({ api, feedId, onChanged, onUnauthorized, adminAgency }: EditorProps & { adminAgency?: string }) {
  const [attempt, setAttempt] = useState(0)
  const [services, setServices] = useState<AdminService[] | null>(null)
  const [review, setReview] = useState(0)
  const [recovered, setRecovered] = useState(false)
  const [special, setSpecial] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
  const [saved, setSaved] = useState<string | null>(null)
  const { message, run } = useRunner(onUnauthorized)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    let current = true
    void run(async () => {
      const loaded = await api.services(feedId)
      if (!current) return
      setServices(loaded)
      setSpecial(loaded.length === 0)
    })
    return () => { current = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, feedId, attempt])

  if (!services) return message ? <LoadError message={message.text} retry={() => setAttempt(attempt + 1)} /> : <p role="status" className="muted">{t('Loading…')}</p>

  const ordered = [...services].sort((a, b) => serviceDate(a.endDate).localeCompare(serviceDate(b.endDate)))
  const expired = services.filter((service) => serviceStatus(service.endDate) === 'expired').length
  const soon = services.filter((service) => serviceStatus(service.endDate) === 'soon').length

  function changeSection(next: boolean) {
    if (special === next) return
    void leaveUnsaved(confirm, () => {
      setEditing(null)
      setSpecial(next)
    })
  }

  return (
    <section className="transit-screen calendar-screen" aria-label={t('Calendar')}>
      {dialog}
      <div className="transit-header">
        <h2>{t('Calendar')}</h2>
        <div className="segments" role="group" aria-label={t('Calendar')}>
          <button type="button" className={`segment ${!special ? 'selected' : ''}`} aria-pressed={!special} onClick={() => changeSection(false)}>{t('Weekly periods')} ({services.length})</button>
          <button type="button" className={`segment ${special ? 'selected' : ''}`} aria-pressed={special} onClick={() => changeSection(true)}>{t('Special days and holidays')}</button>
        </div>
      </div>
      {recovered && <Feedback message={{ kind: 'ok', text: t('Calendar saved to the draft. Check the changes before publishing.') }} />}
      <CalendarRecovery key={review} adminAgency={adminAgency} api={api} feedId={feedId} onUnauthorized={onUnauthorized} onChanged={() => {
        setSaved(null)
        setRecovered(true)
        setEditing(null)
        setReview(review + 1)
        setAttempt(attempt + 1)
        onChanged()
      }} />
      {special ? (
        <CalendarDatesCard api={api} feedId={feedId} services={services} onChanged={() => { setReview(review + 1); onChanged() }} onUnauthorized={onUnauthorized} />
      ) : (
        <>
          {(expired > 0 || soon > 0) && (
            <div className="calendar-attention">
              <TriangleAlert size={19} aria-hidden="true" />
              <div>
                <strong>
                  {expired > 0 && t('{count} expired period|{count} expired periods', { count: expired })}
                  {expired > 0 && soon > 0 && ' · '}
                  {soon > 0 && t('{count} period ending soon|{count} periods ending soon', { count: soon })}
                </strong>
                <p>{t('Confirm the timetable with the agency before extending the dates.')}</p>
              </div>
            </div>
          )}
          {saved && <Feedback message={{ kind: 'ok', text: t('Period {id} saved to the draft. Check the changes before publishing.', { id: saved }) }} />}
          {services.length === 0 && <p className="stop-placeholder">{t("This data has no weekly periods. When you add a line, you choose its days and dates on the line's page.")}</p>}
          {ordered.map((service) => (
            <article className="record-card period" key={service.id}>
              <PeriodSummary service={service} editing={editing === service.id} onEdit={() => void leaveUnsaved(confirm, () => {
                setSaved(null)
                setEditing(service.id)
              })} />
              {editing === service.id && (
                <PeriodForm
                  service={service} api={api} feedId={feedId} onUnauthorized={onUnauthorized}
                  onCancel={() => void leaveUnsaved(confirm, () => setEditing(null))}
                  onSaved={(updated) => {
                    setServices(services.map((item) => item.id === updated.id ? updated : item))
                    setRecovered(false)
                    setReview(review + 1)
                    setSaved(updated.id)
                    setEditing(null)
                    onChanged()
                  }}
                />
              )}
            </article>
          ))}
        </>
      )}
      <details className="calendar-help">
        <summary><CircleHelp size={16} aria-hidden="true" />{t('What is the calendar?')}</summary>
        <p>{t('Each period says on which days and between which dates trips run. The trips of the lines listed under it are shown to riders only on those days and between those dates.')}</p>
        <p>{t('The usual task is extending the end date when the data is about to expire. New days are added on the line\'s page with "Add other days", not here, because days only mean something together with trips.')}</p>
      </details>
    </section>
  )
}

export function PeriodSummary({ service, editing, onEdit }: { service: AdminService; editing: boolean; onEdit: () => void }) {
  const status = serviceStatus(service.endDate)
  const urgent = status === 'expired' || status === 'soon'
  const label = dayLabel(service.days)
  return (
    <div className="period-summary">
      <div className="period-name">
        <h3>{label}</h3>
        <span className="muted">{service.id}</span>
        {service.edited && <span className="badge badge-edit">{t('Corrected')}</span>}
      </div>
      <div className="period-dates">
        <span><CalendarDays size={16} aria-hidden="true" />{displayDate(service.startDate)} – {displayDate(service.endDate)}</span>
        {status === 'expired' && <span className="badge badge-bad">{t('Expired')}</span>}
        {status === 'soon' && <span className="badge badge-warning">{t('{days} day left|{days} days left', { days: daysUntil(serviceDate(service.endDate)) })}</span>}
      </div>
      {!editing && (
        <button type="button" className={urgent ? 'primary' : 'secondary'} aria-label={`${urgent ? t('Extend the dates') : t('Edit period')} · ${service.id}`} onClick={onEdit}>
          {urgent ? <Clock3 size={16} aria-hidden="true" /> : <Pencil size={15} aria-hidden="true" />}
          {urgent ? t('Extend the dates') : t('Edit period')}
        </button>
      )}
      <div className="week-strip" aria-hidden="true">
        {DAY_LABELS.map((day, index) => <span className={service.days[index] ? 'runs' : ''} key={day}>{t(day)}</span>)}
      </div>
      {service.lines.length > 0 ? (
        <details className="period-lines">
          <summary><ChevronDown size={15} aria-hidden="true" />{t('{length} line|{length} lines', { length: service.lines.length.toLocaleString(locale()) })}</summary>
          <ul>{service.lines.map((name) => <li key={name}>{name}</li>)}</ul>
        </details>
      ) : <span className="muted period-lines">{t('No trips use this period.')}</span>}
    </div>
  )
}

type PeriodProps = Pick<EditorProps, 'api' | 'feedId' | 'onUnauthorized'> & {
  service: AdminService
  onSaved: (updated: AdminService) => void
  onCancel: () => void
}

function PeriodForm({ api, feedId, service, onSaved, onCancel, onUnauthorized }: PeriodProps) {
  const [draft, setDraft] = useState<ScheduleDraft>(() => ({
    key: 0, days: service.days, start: serviceDate(service.startDate), end: serviceDate(service.endDate), bands: [],
  }))
  const { message, busy, run } = useRunner(onUnauthorized)
  const dirty = draft.start !== serviceDate(service.startDate) || draft.end !== serviceDate(service.endDate) ||
    draft.days.some((day, i) => day !== service.days[i])
  useLeaveWarning(dirty)

  function submit(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      const change = { days: draft.days, startDate: fromDateInput(draft.start), endDate: fromDateInput(draft.end) }
      await api.saveService(feedId, service.id, change)
      onSaved({ ...service, ...change, edited: true })
    })
  }

  return (
    <form className="period-form" onSubmit={submit}>
      <DayFields draft={draft} onChange={(next) => { if (!busy) setDraft(next) }} />
      <div className="extend-actions">
        <span>{serviceStatus(service.endDate) === 'expired' || !serviceDate(service.endDate) ? t('Extend from today') : t('Extend from the end date')}
          {draft.end && draft.end !== serviceDate(service.endDate) && <strong role="status"> · {displayDate(fromDateInput(draft.end))}</strong>}
        </span>
        {[3, 6, 12].map((months) => {
          const value = extendEnd(serviceDate(service.endDate), months)
          return <button key={months} type="button" className="secondary" disabled={busy} aria-pressed={draft.end === value} onClick={() => setDraft({ ...draft, end: value })}>{t('+{count} months', { count: months })}</button>
        })}
      </div>
      <Feedback message={message} />
      <div className="card-actions">
        <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t('Cancel')}</button>
        <button className="primary" disabled={busy || !dirty} type="submit"><Save size={16} aria-hidden="true" />{busy ? t('Saving…') : t('Save to draft')}</button>
      </div>
    </form>
  )
}
