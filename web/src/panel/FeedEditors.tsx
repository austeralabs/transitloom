import { locale, t, msg, serverText } from '../i18n'
import { FileUp, Plus } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { countFarFrom, dayLabel, daysUntil, fromDateInput, toDateInput } from '../format'
import { AdminError, UnauthorizedError, type AdminApi, type AdminCalendarDate, type AdminCalendarDates, type AdminRealtimeState, type AdminRoute, type AdminService, type AdminStop, type StopImportResult } from './adminApi'
import { FileField } from './FileField'
import { Modal, useConfirm } from './Dialog'
import { StopMap, StopsPreviewMap } from './StopMap'
import { cityCenter, TURKEY } from './StopPicker'
import { useReveal } from './useReveal'
import { leaveUnsaved, useLeaveWarning } from './useLeaveWarning'

const DAY_LABELS = [msg('Mon'), msg('Tue'), msg('Wed'), msg('Thu'), msg('Fri'), msg('Sat'), msg('Sun')]
const PAGE_SIZE = 50

type EditorProps = {
  api: AdminApi
  feedId: string
  onChanged: () => void
  onUnauthorized: () => void
}

export function useRunner(onUnauthorized: () => void) {
  const [message, setMessage] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  async function run(action: () => Promise<void>, success?: string) {
    setBusy(true)
    setMessage(null)
    try {
      await action()
      if (success) setMessage({ kind: 'ok', text: success })
    } catch (error) {
      if (error instanceof UnauthorizedError) onUnauthorized()
      else setMessage({ kind: 'error', text: error instanceof AdminError ? error.message : t('The action could not be completed. Try again.') })
    } finally {
      setBusy(false)
    }
  }

  return { message, busy, run }
}

export function Feedback({ message }: { message: { kind: 'ok' | 'error'; text: string } | null }) {
  if (!message) return null
  return <p role={message.kind === 'error' ? 'alert' : 'status'} className={message.kind === 'error' ? 'form-error' : 'form-ok'}>{message.text}</p>
}

const SAVED = msg('Saved. Riders will see it once published.')

const ALERT_EFFECTS: Record<string, string> = {
  delays: msg('Delays'),
  detour: msg('Detour'),
  no_service: msg('No service'),
  modified_service: msg('Modified service'),
}

const alertTimeFormat = () => new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' })

/** Live passenger alerts, raw vehicle GPS bridge and the feed's external GTFS-RT address. */
export function RealtimeEditor({ api, feedId, initialUrl, onChanged, onUnauthorized }: EditorProps & { initialUrl: string | null }) {
  const [url, setUrl] = useState(initialUrl ?? '')
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const [state, setState] = useState<AdminRealtimeState | null>(null)
  const [routes, setRoutes] = useState<AdminRoute[]>([])
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [effect, setEffect] = useState('delays')
  const [routeId, setRouteId] = useState('')
  const [stopId, setStopId] = useState('')
  const [endsAt, setEndsAt] = useState('')
  const [alertMessage, setAlertMessage] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [busyAlert, setBusyAlert] = useState(false)
  const [vehicleKey, setVehicleKey] = useState<string | null>(null)
  const [keyMessage, setKeyMessage] = useState<string | null>(null)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    let current = true
    api.serviceAlerts(feedId).then(
      (loaded) => {
        if (current) setState(loaded)
      },
      (caught) => {
        if (current && caught instanceof UnauthorizedError) onUnauthorized()
      },
    )
    api.routes(feedId).then(
      (loaded) => {
        if (current) setRoutes(loaded)
      },
      () => {},
    )
    return () => {
      current = false
    }
  }, [api, feedId, onUnauthorized])

  async function reloadState() {
    setState(await api.serviceAlerts(feedId))
  }

  async function publishAlert(event: FormEvent) {
    event.preventDefault()
    setBusyAlert(true)
    setAlertMessage(null)
    try {
      await api.addServiceAlert(feedId, {
        title,
        description,
        effect,
        routeId: routeId || null,
        stopId: stopId.trim() || null,
        endsAt: endsAt ? new Date(endsAt).toISOString() : null,
      })
      setTitle('')
      setDescription('')
      setRouteId('')
      setStopId('')
      setEndsAt('')
      await reloadState()
      onChanged()
      setAlertMessage({ kind: 'ok', text: t('Alert published. Riders see it now.') })
    } catch (caught) {
      if (caught instanceof UnauthorizedError) onUnauthorized()
      else setAlertMessage({ kind: 'error', text: caught instanceof AdminError ? caught.message : t('The action could not be completed. Try again.') })
    } finally {
      setBusyAlert(false)
    }
  }

  async function removeAlert(alertId: string) {
    setBusyAlert(true)
    setAlertMessage(null)
    try {
      await api.removeServiceAlert(feedId, alertId)
      await reloadState()
      onChanged()
      setAlertMessage({ kind: 'ok', text: t('Alert removed.') })
    } catch (caught) {
      if (caught instanceof UnauthorizedError) onUnauthorized()
      else setAlertMessage({ kind: 'error', text: caught instanceof AdminError ? caught.message : t('The action could not be completed. Try again.') })
    } finally {
      setBusyAlert(false)
    }
  }

  async function createVehicleKey() {
    if (state?.hasVehicleKey) {
      const yes = await confirm({ title: t('Replace the vehicle key?'), body: t('Devices using the current key stop being accepted at once. Enter the new key on every device.'), action: t('Replace'), danger: true })
      if (!yes) return
    }
    setKeyMessage(null)
    try {
      setVehicleKey((await api.createVehicleKey(feedId)).key)
      await reloadState()
    } catch (caught) {
      if (caught instanceof UnauthorizedError) onUnauthorized()
      else setKeyMessage(caught instanceof AdminError ? caught.message : t('The action could not be completed. Try again.'))
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    setResult(null)
    try {
      const address = url.trim() || null
      const saved = await api.saveRealtime(feedId, address)
      setResult(
        address === null ? { ok: true, text: t(SAVED) }
          : !saved.reachable ? { ok: false, text: t('Saved, but the address is not responding now. Check it.') }
            : !saved.realtime ? { ok: false, text: t('Saved, and the address answers, but what it sends does not look like GTFS-Realtime. Enter the address of the feed itself, not of a web page.') }
              : { ok: true, text: t('Saved. The address sends GTFS-Realtime data.') },
      )
      onChanged()
    } catch (caught) {
      if (caught instanceof UnauthorizedError) onUnauthorized()
      else setError(caught instanceof AdminError ? caught.message : t('The action could not be completed. Try again.'))
    } finally {
      setBusy(false)
    }
  }

  const routeNames = new Map(routes.map((route) => [route.id, [route.shortName, route.longName].filter(Boolean).join(' · ') || route.id]))
  const pushUrl = `${window.location.origin}/v1/realtime/${feedId}/vehicles`
  const sampleJson = `{\n  "vehicles": [\n    { "id": "35-104", "latitude": 38.4189, "longitude": 27.1287, "line": "M1" }\n  ]\n}`

  return (
    <div className="editor-list">
      <div className="editor-card">
        <h3>{t('Passenger alerts')}</h3>
        <p className="muted field-help">{t('Publish an immediate notice for delays, detours or suspended service. Riders see it at once in route results and on the public GTFS-RT address without rebuilding the routing engine.')}</p>
        {state && state.alerts.length > 0 && (
          <ul className="live-alerts">
            {state.alerts.map((alert) => {
              const scope = [
                alert.routeId ? t('Line {line}', { line: routeNames.get(alert.routeId) ?? alert.routeId }) : null,
                alert.stopId ? t('Stop {stop}', { stop: alert.stopId }) : null,
              ].filter(Boolean).join(' · ') || t('All lines')
              return (
                <li key={alert.id} className="live-alert-item">
                  <div className="live-alert-body">
                    <div className="live-alert-head">
                      <span className="badge badge-warning">{t(ALERT_EFFECTS[alert.effect] ?? alert.effect)}</span>
                      <span className="muted">{scope}</span>
                      {alert.endsAt && <span className="muted">· {t('Until {time}', { time: alertTimeFormat().format(new Date(alert.endsAt)) })}</span>}
                    </div>
                    <strong>{alert.title}</strong>
                    {alert.description && <p className="muted">{alert.description}</p>}
                  </div>
                  <button type="button" className="secondary danger" disabled={busyAlert} onClick={() => void removeAlert(alert.id)}>
                    {t('End alert')}
                  </button>
                </li>
              )
            })}
          </ul>
        )}
        <form className="live-alert-form" onSubmit={publishAlert}>
          <div className="form-row">
            <label className="field field-grow">
              <span>{t('Alert title')}</span>
              <input
                value={title}
                maxLength={200}
                required
                placeholder={t('For example: Konak tramway suspended between Alsancak and Halkapınar')}
                onChange={(event) => setTitle(event.target.value)}
              />
            </label>
            <label className="field">
              <span>{t('Effect')}</span>
              <select value={effect} onChange={(event) => setEffect(event.target.value)}>
                {Object.entries(ALERT_EFFECTS).map(([key, label]) => (
                  <option key={key} value={key}>{t(label)}</option>
                ))}
              </select>
            </label>
          </div>
          <div className="form-row">
            <label className="field">
              <span>{t('Line (optional)')}</span>
              <select value={routeId} onChange={(event) => setRouteId(event.target.value)}>
                <option value="">{t('All lines')}</option>
                {routes.map((route) => (
                  <option key={route.id} value={route.id}>{routeNames.get(route.id)}</option>
                ))}
              </select>
            </label>
            <label className="field">
              <span>{t('Stop ID (optional)')}</span>
              <input value={stopId} maxLength={80} onChange={(event) => setStopId(event.target.value)} />
            </label>
            <label className="field">
              <span>{t('Ends at (optional)')}</span>
              <input type="datetime-local" value={endsAt} onChange={(event) => setEndsAt(event.target.value)} />
            </label>
          </div>
          <label className="field">
            <span>{t('Details (optional)')}</span>
            <input value={description} maxLength={1000} onChange={(event) => setDescription(event.target.value)} />
          </label>
          <div>
            <button type="submit" className="primary" disabled={busyAlert || !title.trim()}>
              {busyAlert ? t('Publishing alert…') : t('Publish alert')}
            </button>
          </div>
          <Feedback message={alertMessage} />
        </form>
      </div>

      <div className="editor-card">
        <h3>{t('Vehicle GPS bridge')}</h3>
        <p className="muted field-help">{t('No GTFS-Realtime server yet? Send raw vehicle coordinates with this agency\'s vehicle key, and Transitloom matches vehicles to active scheduled trips, estimates stop delays and serves standard GTFS-RT VehiclePositions and TripUpdates.')}</p>
        {state && (
          <p className={state.activeVehicles > 0 ? 'badge badge-ok' : 'badge'}>
            {state.activeVehicles > 0
              ? t('{active} active vehicles in the last 5 minutes ({matched} matched to trips)', { active: state.activeVehicles, matched: state.matchedVehicles })
              : t('No vehicle positions received in the last 5 minutes.')}
          </p>
        )}
        <label className="field">
          <span>{t('Vehicle push address')}</span>
          <input className="mono-input" value={`POST ${pushUrl}`} readOnly onFocus={(event) => event.target.select()} />
        </label>
        <div className="field-help muted">
          <p>{t('Send JSON with header X-Vehicle-Key:')}</p>
          <pre className="code-sample">{sampleJson}</pre>
        </div>
        <p className="muted field-help">{t('The vehicle key only sends positions for this agency. Give it to your vehicles\' devices, not to API customers: the city\'s API key is not accepted here.')}</p>
        {vehicleKey && (
          <label className="field">
            <span>{t('Vehicle key (shown only now)')}</span>
            <input className="mono-input" value={vehicleKey} readOnly onFocus={(event) => event.target.select()} />
          </label>
        )}
        {keyMessage && <p role="alert" className="form-error">{keyMessage}</p>}
        <div>
          <button type="button" className="secondary" onClick={() => void createVehicleKey()}>
            {state?.hasVehicleKey ? t('Replace the vehicle key') : t('Create a vehicle key')}
          </button>
        </div>
        {dialog}
      </div>

      <form className="editor-card" onSubmit={submit}>
        <h3>{t('Live data (GTFS-RT)')}</h3>
        <label className="field field-grow">
          <span>{t('Live data address')}</span>
          <input type="url" value={url} maxLength={2000} placeholder="https://data.example.org/gtfs-rt/trip-updates" aria-describedby="realtime-help" aria-invalid={error ? true : undefined} onChange={(event) => setUrl(event.target.value)} />
        </label>
        {error && <p role="alert" className="form-error">{error}</p>}
        <div id="realtime-help" className="muted field-help">
          <p>{t('The address of the GTFS-Realtime trip updates (TripUpdates) the agency publishes. It starts with http or https and downloads a file when opened in a browser; if it opens a web page, it is the wrong address.')}</p>
          <p>{t('The trip IDs in the live data must match those in the published data. A change takes effect at the next publish. Leave it empty to use no live data.')}</p>
        </div>
        <button type="submit" className="secondary" disabled={busy}>{busy ? t('Saving…') : t('Save')}</button>
        {result && <p role="status" className={result.ok ? 'form-ok' : 'notice'}>{result.text}</p>}
      </form>
    </div>
  )
}

/** The feed's calendar: which days and between which dates each group of trips runs. */
export function ServicesEditor({ api, feedId, onChanged, onUnauthorized }: EditorProps) {
  const [services, setServices] = useState<AdminService[] | null>(null)
  const { message, run } = useRunner(onUnauthorized)

  useEffect(() => {
    let current = true
    run(async () => {
      const loaded = await api.services(feedId)
      if (current) setServices(loaded)
    })
    return () => {
      current = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, feedId])

  const intro = (
    <div className="editor-card calendar-intro">
      <h3>{t('What is the calendar?')}</h3>
      <p>{t('Each period says on which days and between which dates trips run. The trips of the lines listed under it are shown to riders only on those days and between those dates.')}</p>
      <p>{t('The usual task is extending the end date when the data is about to expire. New days are added on the line\'s page with "Add other days", not here, because days only mean something together with trips.')}</p>
    </div>
  )

  if (!services) return <><p role="status" className="muted">{t('Loading…')}</p><Feedback message={message} /></>

  return (
    <div className="editor-list">
      {intro}
      {services.length === 0 && (
        <p className="muted">{t("This data has no weekly periods. When you add a line, you choose its days and dates on the line's page.")}</p>
      )}
      {services.map((service) => (
        <ServiceRow key={service.id} service={service} api={api} feedId={feedId} onChanged={onChanged} onUnauthorized={onUnauthorized} />
      ))}
      <CalendarDatesCard api={api} feedId={feedId} services={services} onChanged={onChanged} onUnauthorized={onUnauthorized} />
    </div>
  )
}

function CalendarDatesCard({ api, feedId, services, onChanged, onUnauthorized }: EditorProps & { services: AdminService[] }) {
  const [calendar, setCalendar] = useState<AdminCalendarDates | null>(null)
  const [serviceId, setServiceId] = useState(() => services[0]?.id ?? '')
  const [date, setDate] = useState('')
  const [exceptionType, setExceptionType] = useState<'1' | '2'>('2')
  const { message, busy, run } = useRunner(onUnauthorized)

  useEffect(() => {
    let current = true
    api.calendarDates(feedId).then(
      (loaded) => {
        if (current) setCalendar(loaded)
      },
      (error) => {
        if (current && error instanceof UnauthorizedError) onUnauthorized()
      },
    )
    return () => {
      current = false
    }
  }, [api, feedId, onUnauthorized])

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!serviceId.trim() || !date) return
    void run(async () => {
      await api.saveCalendarDate(feedId, { serviceId: serviceId.trim(), date: fromDateInput(date), exceptionType })
      setCalendar(await api.calendarDates(feedId))
      setDate('')
      onChanged()
    }, t(SAVED))
  }

  function remove(entry: AdminCalendarDate) {
    void run(async () => {
      await api.removeCalendarDate(feedId, entry.serviceId, entry.date)
      setCalendar(await api.calendarDates(feedId))
      onChanged()
    }, t(SAVED))
  }

  const datesOnly = calendar?.serviceIds.filter((id) => !services.some((service) => service.id === id)) ?? []

  const fmt = (raw: string) => {
    const iso = toDateInput(raw)
    return iso ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(`${iso}T00:00:00`)) : raw
  }

  return (
    <div className="editor-card">
      <h3>{t('Special days and holidays')}</h3>
      <p className="muted field-help">{t('Add or cancel a calendar on specific dates, such as public holidays or special event days (calendar_dates.txt).')}</p>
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
                <strong>{fmt(entry.date)}</strong>
              </div>
              <button type="button" className="secondary danger" disabled={busy} onClick={() => remove(entry)}>{t('Remove')}</button>
            </li>
          ))}
        </ul>
      )}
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
              <input value={serviceId} maxLength={200} required onChange={(event) => setServiceId(event.target.value)} />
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
          <button type="submit" className="secondary" disabled={busy || !serviceId.trim() || !date}>{busy ? t('Saving…') : t('Add exception')}</button>
        </div>
        <Feedback message={message} />
      </form>
    </div>
  )
}

function ServiceRow({ service, api, feedId, onChanged, onUnauthorized }: EditorProps & { service: AdminService }) {
  const [days, setDays] = useState(service.days)
  const [start, setStart] = useState(toDateInput(service.startDate))
  const [end, setEnd] = useState(toDateInput(service.endDate))
  const [saved, setSaved] = useState({ days: service.days, start, end })
  const { message, busy, run } = useRunner(onUnauthorized)
  const firstDay = useRef<HTMLInputElement>(null)
  const endInput = useRef<HTMLInputElement>(null)
  const dirty = start !== saved.start || end !== saved.end || days.some((day, index) => day !== saved.days[index])
  useLeaveWarning(!busy && dirty)
  const left = daysUntil(saved.end)
  const shown = service.lines.slice(0, 8)

  useEffect(() => {
    firstDay.current?.setCustomValidity(days.includes(true) ? '' : t('Choose at least one day.'))
    endInput.current?.setCustomValidity(start && end && end < start ? t('The end date cannot be before the start date.') : '')
  })

  function submit(event: FormEvent) {
    event.preventDefault()
    run(async () => {
      await api.saveService(feedId, service.id, { days, startDate: fromDateInput(start), endDate: fromDateInput(end) })
      setSaved({ days, start, end })
      onChanged()
    }, t(SAVED))
  }

  return (
    <form className="editor-card" onSubmit={submit}>
      <div className="calendar-head">
        <h3>{dayLabel(saved.days)} {service.edited && <span className="badge badge-edit">{t('Corrected')}</span>}</h3>
        {left < 0 ? <span className="badge badge-bad">{t('Expired')}</span> : left <= 30 ? <span className="badge badge-warning">{t('{left} days left', { left })}</span> : null}
      </div>
      <p className="muted">
        {service.lines.length === 0
          ? t('No trips use this period.')
          : t('Used by: {v0}', { v0: shown.join(', ') + (service.lines.length > shown.length ? t(' and {count} more lines', { count: service.lines.length - shown.length }) : '') })}
      </p>
      <fieldset className="days">
        <legend>{t('Days')}</legend>
        {DAY_LABELS.map((label, index) => (
          <label key={label} className="day">
            <input ref={index === 0 ? firstDay : undefined} type="checkbox" checked={days[index]} onChange={(event) => setDays(days.map((value, i) => (i === index ? event.target.checked : value)))} />
            {t(label)}
          </label>
        ))}
      </fieldset>
      <div className="form-row">
        <label className="field"><span>{t('Start')}</span><input type="date" value={start} required onChange={(event) => setStart(event.target.value)} /></label>
        <label className="field"><span>{t('End')}</span><input ref={endInput} type="date" value={end} min={start || undefined} required onChange={(event) => setEnd(event.target.value)} /></label>
      </div>
      <div><button type="submit" className={dirty ? 'primary' : 'secondary'} disabled={busy || !dirty}>{busy ? t('Saving…') : t('Save')}</button></div>
      <Feedback message={message} />
    </form>
  )
}

export function StopsEditor({ api, feedId, onChanged, onUnauthorized }: EditorProps) {
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<{ total: number; stops: AdminStop[] } | null>(null)
  const [selected, setSelected] = useState<AdminStop | null>(null)
  const [adding, setAdding] = useState(false)
  const [reload, setReload] = useState(0)
  const [importing, setImporting] = useState(false)
  const [imported, setImported] = useState<string | null>(null)
  const { message, run } = useRunner(onUnauthorized)

  useEffect(() => {
    let current = true
    const timer = window.setTimeout(() => {
      run(async () => {
        const loaded = await api.stops(feedId, query.trim(), page)
        if (current) setResult(loaded)
      })
    }, 250)
    return () => {
      current = false
      window.clearTimeout(timer)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, feedId, query, page, reload])

  const pages = result ? Math.max(1, Math.ceil(result.total / PAGE_SIZE)) : 1
  const detail = useReveal(adding || selected)
  const { confirm, dialog } = useConfirm()

  return (
    <div className="stops-editor">
      <div className="editor-list">
        <div className="card-actions">
          <button
            type="button"
            className="secondary"
            onClick={() => void leaveUnsaved(confirm, () => {
              setSelected(null)
              setAdding(true)
            })}
          >
            <Plus size={16} aria-hidden="true" />{t('Add a new stop')}</button>
          <button type="button" className="secondary" onClick={() => setImporting(true)}>
            <FileUp size={16} aria-hidden="true" />{t('Add from a file')}</button>
        </div>
        {imported && <Feedback message={{ kind: 'ok', text: imported }} />}
        <label className="field">
          <span>{t('Search stops')}</span>
          <input
            type="search"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setPage(1)
            }}
          />
        </label>
        <Feedback message={message} />
        {result && <p className="muted" role="status">{t('{total} stop|{total} stops', { total: result.total })}</p>}
        <p className="muted">{t('Two stops with the same name are usually on opposite sides of the road, one for each direction. Choose one to see where it is on the map.')}</p>
        <ul className="stop-list">
          {result?.stops.map((stop) => (
            <li key={stop.id}>
              <button type="button" className={`stop-option ${selected?.id === stop.id ? 'selected' : ''}`} aria-pressed={selected?.id === stop.id} onClick={() => void leaveUnsaved(confirm, () => {
                setAdding(false)
                setSelected(stop)
              })}>
                <span>{stop.name || t('Unnamed stop')}</span>
                <span className="muted">{[stopNumber(stop), stop.edited ? t('Corrected') : ''].filter(Boolean).join(' · ')}</span>
              </button>
            </li>
          ))}
        </ul>
        {pages > 1 && (
          <div className="card-actions">
            <button type="button" className="secondary" disabled={page <= 1} onClick={() => setPage(page - 1)}>{t('Previous')}</button>
            <span className="muted">{t('Page {page} of {pages}', { page, pages })}</span>
            <button type="button" className="secondary" disabled={page >= pages} onClick={() => setPage(page + 1)}>{t('Next')}</button>
          </div>
        )}
      </div>
      <div ref={detail} className="editor-detail">
      {adding && (
        <StopForm
          key="new"
          // A new stop starts where the list's first stop is, so that the map opens in the right city.
          stop={{ id: '', name: '', code: null, latitude: result?.stops.find((stop) => stop.latitude !== null)?.latitude ?? null, longitude: result?.stops.find((stop) => stop.longitude !== null)?.longitude ?? null, edited: false }}
          api={api}
          feedId={feedId}
          onChanged={() => {
            onChanged()
            setReload((count) => count + 1)
            setAdding(false)
          }}
          onUnauthorized={onUnauthorized}
        />
      )}
      {!adding && (selected ? (
        <StopForm
          key={selected.id}
          stop={selected}
          api={api}
          feedId={feedId}
          onChanged={() => {
            onChanged()
            setReload((count) => count + 1)
          }}
          onUnauthorized={onUnauthorized}
        />
      ) : (
        <p className="muted stop-placeholder">{t('Choose a stop from the list to correct it.')}</p>
      ))}
      </div>
      {importing && (
        <StopImportDialog
          api={api}
          feedId={feedId}
          onClose={() => setImporting(false)}
          onImported={(count) => {
            setImporting(false)
            setImported(t('{count} stop added. Riders will see it once published.|{count} stops added. Riders will see them once published.', { count }))
            onChanged()
            setReload((value) => value + 1)
          }}
          onUnauthorized={onUnauthorized}
        />
      )}
      {dialog}
    </div>
  )
}

export async function readText(file: File) {
  const bytes = await file.arrayBuffer()
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    // Excel's plain "CSV" on Turkish Windows is not UTF-8.
    return new TextDecoder('windows-1254').decode(bytes)
  }
}

function StopImportDialog({ api, feedId, onClose, onImported, onUnauthorized }: Pick<EditorProps, 'api' | 'feedId' | 'onUnauthorized'> & { onClose: () => void; onImported: (count: number) => void }) {
  const [csv, setCsv] = useState<string | null>(null)
  const [preview, setPreview] = useState<StopImportResult | null>(null)
  const [center, setCenter] = useState<[number, number] | null>(null)
  const { message, busy, run } = useRunner(onUnauthorized)
  const far = preview && center ? countFarFrom(center, preview.stops) : 0

  function choose(file: File | undefined) {
    setCsv(null)
    setPreview(null)
    if (!file) return
    void run(async () => {
      const text = await readText(file)
      const [result, known] = await Promise.all([api.importStops(feedId, text, false), cityCenter(api)])
      setCenter(known === TURKEY ? null : known)
      setPreview(result)
      setCsv(text)
    })
  }

  function apply() {
    if (csv !== null) void run(async () => onImported((await api.importStops(feedId, csv, true)).new))
  }

  return (
    <Modal title={t('Add stops from a file')} wide={preview !== null} onClose={onClose}>
      <p className="muted">{t('Save your Excel list as CSV. Required columns: name, latitude, longitude. Optional: stop_id for the stop code, stop_code for the sign number.')}</p>
      <FileField label={t('CSV file')} accept=".csv,text/csv" onChoose={(file) => choose(file ?? undefined)} />
      <Feedback message={message} />
      {preview && (
        <div role="status" className="import-preview">
          <p><strong>{t('{new} new stop|{new} new stops', { new: preview.new })}</strong>{' '}{t('will be added.')}{preview.existing > 0 && t(' {existing} stop already exists and will be skipped.| {existing} stops already exist and will be skipped.', { existing: preview.existing })}</p>
          {preview.stops.length > 0 && <p className="muted">{t('Example: {v1}', { v1: preview.stops.slice(0, 5).map((stop) => stop.name).join(', ') })}</p>}
          {far > 0 && <p className="notice">{t('{far} stop looks very far from the city. The latitude and longitude columns may be swapped; check the file.|{far} stops look very far from the city. The latitude and longitude columns may be swapped; check the file.', { far })}</p>}
          <StopsPreviewMap stops={preview.stops} center={center} />
          {preview.problemCount > 0 && (
            <>
              <p className="form-error">{t('{problemCount} row has errors and will not be added:|{problemCount} rows have errors and will not be added:', { problemCount: preview.problemCount })}</p>
              <ul className="import-problems">
                {preview.problems.map((problem) => <li key={problem.line}>{t('Row {line}: {message}', { line: problem.line, message: serverText(problem.message) })}</li>)}
              </ul>
            </>
          )}
        </div>
      )}
      <div className="modal-actions">
        <button type="button" className="secondary" onClick={onClose}>{t('Cancel')}</button>
        <button type="button" className="primary" disabled={busy || !preview?.new} onClick={apply}>{preview?.new ? t('Add {new} stop|Add {new} stops', { new: preview.new }) : t('Add')}</button>
      </div>
    </Modal>
  )
}

/** The stop's code and sign number, which are separate things; ids this panel made mean nothing to anyone. */
function stopNumber(stop: AdminStop) {
  return [stop.id.startsWith('tl-') ? null : t('Code {id}', { id: stop.id }), stop.code ? t('Sign no. {code}', { code: stop.code }) : null].filter(Boolean).join(' · ')
}

function StopForm({ stop, api, feedId, onChanged, onUnauthorized }: EditorProps & { stop: AdminStop }) {
  const [name, setName] = useState(stop.name)
  const [code, setCode] = useState(stop.code ?? '')
  const [latitude, setLatitude] = useState(String(stop.latitude ?? ''))
  const [longitude, setLongitude] = useState(String(stop.longitude ?? ''))
  const [saved, setSaved] = useState({ name, code, latitude, longitude })
  const { message, busy, run } = useRunner(onUnauthorized)
  useLeaveWarning(!busy && (name !== saved.name || code !== saved.code || latitude !== saved.latitude || longitude !== saved.longitude))
  // A Turkish keyboard writes the decimal comma, which is read as the point.
  const latitudeValue = latitude.trim() === '' ? NaN : Number(latitude.replace(',', '.'))
  const longitudeValue = longitude.trim() === '' ? NaN : Number(longitude.replace(',', '.'))
  const latitudeInput = useRef<HTMLInputElement>(null)
  const longitudeInput = useRef<HTMLInputElement>(null)
  const [center, setCenter] = useState<[number, number] | null>(null)

  useEffect(() => {
    if (stop.latitude === null) void cityCenter(api).then(setCenter)
  }, [api, stop.latitude])

  useEffect(() => {
    latitudeInput.current?.setCustomValidity(latitudeValue >= -90 && latitudeValue <= 90 ? '' : t('Latitude must be a number between -90 and 90, for example 38.4237.'))
    longitudeInput.current?.setCustomValidity(longitudeValue >= -180 && longitudeValue <= 180 ? '' : t('Longitude must be a number between -180 and 180, for example 27.1428.'))
  })

  function submit(event: FormEvent) {
    event.preventDefault()
    run(async () => {
      const change = { name, code, latitude: latitudeValue, longitude: longitudeValue }
      if (stop.id) await api.saveStop(feedId, stop.id, change)
      else await api.addStop(feedId, change)
      setSaved({ name, code, latitude, longitude })
      onChanged()
    }, t(SAVED))
  }

  return (
    <form className="editor-card stop-form" onSubmit={submit}>
      <h3>{stop.id ? stop.name : t('New stop')}</h3>
      {stop.id && !stop.id.startsWith('tl-') && <p className="muted">{t('Code {id}', { id: stop.id })}</p>}
      <div className="form-row">
        <label className="field field-grow"><span>{t('Name')}</span><input value={name} required maxLength={200} onChange={(event) => setName(event.target.value)} /></label>
        <label className="field field-short"><span>{t('Sign no.')}</span><input value={code} maxLength={40} onChange={(event) => setCode(event.target.value)} /></label>
      </div>
      <div className="form-row">
        <label className="field"><span>{t('Latitude')}</span><input ref={latitudeInput} inputMode="decimal" value={latitude} required onChange={(event) => setLatitude(event.target.value)} /></label>
        <label className="field"><span>{t('Longitude')}</span><input ref={longitudeInput} inputMode="decimal" value={longitude} required onChange={(event) => setLongitude(event.target.value)} /></label>
      </div>
      {(center || (stop.latitude !== null && stop.longitude !== null)) && (
        <StopMap
          center={center ?? undefined}
          zoom={center === null ? undefined : center === TURKEY ? 5 : 12}
          latitude={latitudeValue}
          longitude={longitudeValue}
          onMove={(lat, lon) => {
            setLatitude(lat.toFixed(6))
            setLongitude(lon.toFixed(6))
          }}
        />
      )}
      <p className="muted">{t('To change the position, click the map, drag the marker or type the values.')}</p>
      <button type="submit" className="primary" disabled={busy}>{busy ? t('Saving…') : t('Save')}</button>
      <Feedback message={message} />
    </form>
  )
}
