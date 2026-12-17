import { LoadError } from './LoadError'
import { locale, t, msg } from '../i18n'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { leaveUnsaved, useLeaveWarning } from './useLeaveWarning'
import { shiftTime } from '../format'
import { useConfirm } from './Dialog'
import { ArrowLeft, ChevronLeft, ChevronRight, CircleAlert, Copy, Save } from 'lucide-react'
import { RecordSearch, TransitBrowser, TripItem } from './TransitBrowser'
import { AdminError, UnauthorizedError, type AdminApi, type AdminRoute, type AdminService, type AdminStopTime, type AdminTrip, type AdminTripDetail } from './adminApi'

const PAGE_SIZE = 50
const SAVED = msg('Saved. Riders will see it once published.')

type Props = {
  api: AdminApi
  feedId: string
  line: { id: string; name: string } | null
  fromCheck: boolean
  onBack?: () => void
  onChanged: () => void
  onUnauthorized: () => void
}

function failureText(error: unknown) {
  return error instanceof AdminError ? error.message : t('The action could not be completed. Try again.')
}

export function TripsEditor({ api, feedId, line, fromCheck, onBack, onChanged, onUnauthorized }: Props) {
  const [query, setQuery] = useState('')
  const [onlyProblems, setOnlyProblems] = useState(fromCheck)
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<{ total: number; problemTrips: number; trips: AdminTrip[] } | null>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [copying, setCopying] = useState<AdminTripDetail | null>(null)
  const [reload, setReload] = useState(0)
  const [error, setError] = useState<string | null>(null)
  const { confirm, dialog } = useConfirm()
  const [scope, setScope] = useState(line)
  const routeId = scope?.id

  useEffect(() => {
    let current = true
    const timer = window.setTimeout(() => {
      api.trips(feedId, query.trim(), onlyProblems, page, routeId).then(
        (loaded) => {
          if (!current) return
          const lastPage = Math.max(1, Math.ceil(loaded.total / PAGE_SIZE))
          if (page > lastPage) {
            setPage(lastPage)
            return
          }
          setResult(loaded)
          setError(null)
          // Keep the saved trip open even when correcting it removes it from the problem list.
          if (!window.matchMedia('(max-width: 1000px)').matches) {
            setSelected((id) => id ?? loaded.trips[0]?.id ?? null)
          }
        },
        (failure) => {
          if (!current) return
          if (failure instanceof UnauthorizedError) onUnauthorized()
          else setError(failureText(failure))
        },
      )
    }, 250)
    return () => {
      current = false
      window.clearTimeout(timer)
    }
  }, [api, feedId, routeId, query, onlyProblems, page, reload, onUnauthorized])

  function changeList(nextQuery: string, problems: boolean, nextPage = 1, clearScope = false) {
    void leaveUnsaved(confirm, () => {
      if (clearScope) setScope(null)
      setQuery(nextQuery)
      setOnlyProblems(problems)
      setPage(nextPage)
      setSelected(null)
      setResult(null)
      setError(null)
    })
  }

  function changed() {
    onChanged()
    setReload((count) => count + 1)
  }

  const pages = result ? Math.max(1, Math.ceil(result.total / PAGE_SIZE)) : 1
  const list = (
    <>
      <RecordSearch label={t('Search line name, direction or trip code')} value={query} onChange={(value) => changeList(value, onlyProblems)} />
      <div className="segments trip-filters" role="group" aria-label={t('Filter trips')}>
        <button type="button" aria-pressed={!onlyProblems} className={`segment ${!onlyProblems ? 'selected' : ''}`} onClick={() => onlyProblems && changeList(query, false)}>{t('All')}</button>
        <button type="button" aria-pressed={onlyProblems} className={`segment ${onlyProblems ? 'selected' : ''}`} onClick={() => !onlyProblems && changeList(query, true)}>
          {t('Time problems')}{result && ` (${result.problemTrips.toLocaleString(locale())})`}
        </button>
      </div>
      {error && <LoadError message={error} retry={() => { setError(null); setReload(count => count + 1) }} />}
      {!result && !error && <p role="status" className="record-empty">{t('Reading trips, large data can take a few seconds…')}</p>}
      {result && <p role="status" className="record-count">{t('{v0} trip|{v0} trips', { v0: result.total.toLocaleString(locale()) })}</p>}
      {result?.total === 0 && <p className="record-empty">{onlyProblems ? t('No trips with time problems.') : t('No matching trips.')}</p>}
      <ul className="record-rows">
        {result?.trips.map((trip) => (
          <li key={trip.id}>
            <TripItem trip={trip} selected={selected === trip.id} onSelect={() => {
              if (selected !== trip.id) void leaveUnsaved(confirm, () => setSelected(trip.id))
            }} />
          </li>
        ))}
      </ul>
      {pages > 1 && (
        <div className="record-pages">
          <button type="button" className="ghost" aria-label={t('Previous')} disabled={page <= 1} onClick={() => changeList(query, onlyProblems, page - 1)}><ChevronLeft size={18} aria-hidden="true" /></button>
          <span>{t('Page {page} of {pages}', { page, pages })}</span>
          <button type="button" className="ghost" aria-label={t('Next')} disabled={page >= pages} onClick={() => changeList(query, onlyProblems, page + 1)}><ChevronRight size={18} aria-hidden="true" /></button>
        </div>
      )}
    </>
  )

  return (
    <section className="transit-screen trips-editor" aria-label={t('Trips')}>
      {dialog}
      <div className="transit-header">
        <div>
          <h2>{t('Trips')}</h2>
          {scope && <p>{scope.name}</p>}
        </div>
        {onBack && (
          <div className="card-actions">
            {scope && !copying && <button type="button" className="ghost" onClick={() => changeList('', false, 1, true)}>{t('Show all trips')}</button>}
            <button type="button" className="secondary" onClick={onBack}><ArrowLeft size={16} aria-hidden="true" />{line ? t('Back to line') : t('Back to the check')}</button>
          </div>
        )}
      </div>
      {copying && (
        <NewTripForm
          source={copying}
          api={api}
          feedId={feedId}
          onCancel={() => void leaveUnsaved(confirm, () => setCopying(null))}
          onCreated={(id, destination) => {
            // A copy can be on another line or outside the current page and filters.
            if (routeId !== destination) setScope(null)
            setQuery(id)
            setOnlyProblems(false)
            setPage(1)
            setResult(null)
            setCopying(null)
            setSelected(id)
            changed()
          }}
          onUnauthorized={onUnauthorized}
        />
      )}
      <div hidden={!!copying}>
        <TransitBrowser list={list} selected={selected} back={t('Back to trips')} onBack={() => void leaveUnsaved(confirm, () => setSelected(null))}>
          {!copying && selected && (
            <TripForm
              key={selected}
              api={api}
              feedId={feedId}
              tripId={selected}
              onSaved={changed}
              onCopy={(trip) => {
                setCopying(trip)
                document.querySelector('.workspace')?.scrollTo(0, 0)
              }}
              onUnauthorized={onUnauthorized}
            />
          )}
          {!selected && result && <div className="stop-placeholder muted">{result.total > 0 ? t('Choose a trip from the list to see its times. To add a new trip, open one and copy it.') : t('Try a different search or filter.')}</div>}
        </TransitBrowser>
      </div>
    </section>
  )
}

function TripForm({ api, feedId, tripId, onSaved, onCopy, onUnauthorized }: { api: AdminApi; feedId: string; tripId: string; onSaved: () => void; onCopy: (trip: AdminTripDetail) => void; onUnauthorized: () => void }) {
  const [trip, setTrip] = useState<AdminTripDetail | null>(null)
  const [drafts, setDrafts] = useState<Record<string, { arrival: string; departure: string }>>({})
  const [wrong, setWrong] = useState<string[]>([])
  const [message, setMessage] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const table = useRef<HTMLTableElement>(null)
  const previousProblem = useRef<HTMLTableRowElement | null>(null)
  const [generation, setGeneration] = useState(0)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    let current = true
    api.trip(feedId, tripId).then(
      (loaded) => {
        if (!current) return
        setTrip(loaded)
        setDrafts({})
        setWrong([])
        setBusy(false)
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setMessage({ kind: 'error', text: failureText(failure) })
        setBusy(false)
      },
    )
    return () => {
      current = false
    }
  }, [api, feedId, tripId, generation, onUnauthorized])

  // Worked out before the early return below, as the leave warning is a hook and must run on every render.
  const changes = (trip?.stopTimes ?? [])
    .filter((time) => {
      const draft = drafts[time.sequence]
      return draft && (draft.arrival !== time.arrival || draft.departure !== time.departure)
    })
    .map((time) => ({ sequence: time.sequence, ...drafts[time.sequence] }))
  useLeaveWarning(changes.length > 0)

  if (!trip) {
    return message ? <LoadError message={message.text} retry={() => { setMessage(null); setGeneration(count => count + 1) }} /> : <p role="status" className="muted">{t('Reading the trip…')}</p>
  }

  const value = (time: AdminStopTime) => drafts[time.sequence] ?? { arrival: time.arrival, departure: time.departure }

  function update(time: AdminStopTime, field: 'arrival' | 'departure', text: string) {
    const next = { ...drafts, [time.sequence]: { ...value(time), [field]: text } }
    if (next[time.sequence].arrival === time.arrival && next[time.sequence].departure === time.departure) delete next[time.sequence]
    setMessage(null)
    setDrafts(next)
    setWrong(wrong.filter((sequence) => sequence !== time.sequence))
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setMessage(null)
    try {
      await api.saveStopTimes(feedId, tripId, changes)
      setMessage({ kind: 'ok', text: t(SAVED) })
      setGeneration((count) => count + 1)
      onSaved()
    } catch (failure) {
      setBusy(false)
      if (failure instanceof UnauthorizedError) {
        onUnauthorized()
        return
      }

      setMessage({ kind: 'error', text: failureText(failure) })
      if (failure instanceof AdminError) setWrong(failure.sequences)
    }
  }

  async function setRemoved(removed: boolean) {
    const question = removed
      ? { title: t('Remove the trip from publishing?'), body: t('Riders will not see this trip in routes. The original data is not deleted, and you can undo this.'), action: t('Remove from publishing'), danger: true }
      : { title: t('Return the trip to publishing?'), body: t('This trip is included in publishing again.'), action: t('Return to publishing') }
    if (!(await confirm(question))) return

    setBusy(true)
    setMessage(null)
    try {
      await api.setTripRemoved(feedId, tripId, removed)
      setMessage({ kind: 'ok', text: t(SAVED) })
      setGeneration((count) => count + 1)
      onSaved()
    } catch (failure) {
      setBusy(false)
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setMessage({ kind: 'error', text: failureText(failure) })
    }
  }

  const hasProblem = (time: AdminStopTime) => wrong.includes(time.sequence) || (time.problem && !drafts[time.sequence])
  const problems = trip.stopTimes.filter(hasProblem)
  const locked = busy || changes.length > 0

  function nextProblem() {
    const rows = Array.from(table.current?.querySelectorAll<HTMLTableRowElement>('tr.time-problem') ?? [])
    if (!rows.length) return
    const index = rows.findIndex((row) => row === previousProblem.current)
    const row = rows[(index + 1) % rows.length]
    previousProblem.current = row
    row.scrollIntoView({ block: 'center' })
    row.querySelector('input')?.focus({ preventScroll: true })
  }

  return (
    <form className="record-card trip-form" onSubmit={submit}>
      {dialog}
      <div className="trip-heading">
        <h3>{trip.routeName || t('Unnamed line')}{trip.headsign && ` → ${trip.headsign}`}</h3>
        <p>{t('Trip {id} · Calendar {serviceId}', { id: trip.id, serviceId: trip.serviceId })}</p>
      </div>
      {trip.removed && <p className="notice">{t('This trip will leave publishing. Return it first to correct its times.')}</p>}
      <div className="times-heading">
        <strong>{t('Stop times')} ({trip.stopTimes.length})</strong>
        {problems.length > 0 && <button type="button" className="ghost danger" onClick={nextProblem}>
          <CircleAlert size={16} aria-hidden="true" />{t('Go to problem ({count})', { count: problems.length })}
        </button>}
        {changes.length > 0 && (
          <button type="button" className="ghost" disabled={busy} onClick={() => void leaveUnsaved(confirm, () => {
            setDrafts({})
            setWrong([])
            setMessage(null)
          })}>{t('Discard edits')}</button>
        )}
        {!trip.removed && <button type="submit" className="primary" disabled={busy || changes.length === 0}>
          <Save size={16} aria-hidden="true" />{busy ? t('Saving…') : changes.length ? t('Save ({length})', { length: changes.length }) : t('Save')}
        </button>}
      </div>
      {message && <p role={message.kind === 'error' ? 'alert' : 'status'} className={message.kind === 'error' ? 'form-error' : 'form-ok'}>{message.text}</p>}
      <div className="table-wrap">
        <table ref={table} className="times">
          <caption className="visually-hidden">{t('Stop times')}</caption>
          <thead>
            <tr>
              <th scope="col">{t('Order')}</th>
              <th scope="col">{t('Stop')}</th>
              <th scope="col">{t('Arrival')}</th>
              <th scope="col">{t('Departure')}</th>
            </tr>
          </thead>
          <tbody>
            {trip.stopTimes.map((time) => (
              <tr key={time.sequence} className={hasProblem(time) ? 'time-problem' : undefined}>
                <td>{time.sequence}</td>
                <td>
                  {time.stopName || time.stopId}
                  {hasProblem(time) && <span className="time-note">{t('Times are out of order')}</span>}
                  {time.edited && <span className="muted">{' '}{t('· Corrected')}</span>}
                </td>
                <td><input value={value(time).arrival} aria-label={t('{v0} arrival time', { v0: time.stopName || time.stopId })} readOnly={busy || trip.removed} aria-invalid={hasProblem(time)} onChange={(event) => update(time, 'arrival', event.target.value)} /></td>
                <td><input value={value(time).departure} aria-label={t('{v0} departure time', { v0: time.stopName || time.stopId })} readOnly={busy || trip.removed} aria-invalid={hasProblem(time)} onChange={(event) => update(time, 'departure', event.target.value)} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="time-help">{t('Use HH:MM:ss. After midnight, continue past 24:00:00.')}</p>
      <div className="trip-actions">
        <button type="button" className="secondary" disabled={locked} onClick={() => onCopy(trip)}><Copy size={16} aria-hidden="true" />{t('Copy trip')}</button>
        <button type="button" className={trip.removed ? 'secondary' : 'ghost danger'} disabled={locked} onClick={() => void setRemoved(!trip.removed)}>
          {trip.removed ? t('Return to publishing') : t('Remove from publishing')}
        </button>
      </div>
    </form>
  )
}

type DraftStop = { key: number; stopId: string; stopName: string; arrival: string; departure: string }

/** A new trip starts as a copy, since most new trips are another run of an existing one at a different time. */
function NewTripForm({ source, api, feedId, onCancel, onCreated, onUnauthorized }: { source: AdminTripDetail; api: AdminApi; feedId: string; onCancel: () => void; onCreated: (id: string, routeId: string) => void; onUnauthorized: () => void }) {
  const [routes, setRoutes] = useState<AdminRoute[]>([])
  const [services, setServices] = useState<AdminService[]>([])
  const [routeId, setRouteId] = useState(source.routeId)
  const [serviceId, setServiceId] = useState(source.serviceId)
  const [headsign, setHeadsign] = useState(source.headsign ?? '')
  const [stops, setStops] = useState<DraftStop[]>(() => source.stopTimes.map((time, key) => ({ key, stopId: time.stopId, stopName: time.stopName, arrival: time.arrival, departure: time.departure })))
  const [originalStops] = useState(stops)
  useLeaveWarning(stops !== originalStops || routeId !== source.routeId || serviceId !== source.serviceId || headsign !== (source.headsign ?? ''))
  const [shift, setShift] = useState('60')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let current = true
    Promise.all([api.routes(feedId), api.services(feedId)]).then(
      ([loadedRoutes, loadedServices]) => {
        if (!current) return
        setRoutes(loadedRoutes)
        setServices(loadedServices)
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setError(failureText(failure))
      },
    )
    return () => {
      current = false
    }
  }, [api, feedId, onUnauthorized])

  function applyShift() {
    const minutes = Number(shift)
    if (!shift.trim() || !Number.isInteger(minutes)) {
      setError(t('The shift must be a whole number of minutes.'))
      return
    }

    const shifted = stops.map((stop) => ({ ...stop, arrival: shiftTime(stop.arrival, minutes), departure: shiftTime(stop.departure, minutes) }))
    if (shifted.some((stop) => stop.arrival === null || stop.departure === null)) {
      setError(t('This shift moves times before midnight.'))
      return
    }

    setError(null)
    setStops(shifted as DraftStop[])
  }

  function update(key: number, change: Partial<DraftStop>) {
    setStops(stops.map((stop) => (stop.key === key ? { ...stop, ...change } : stop)))
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const { id } = await api.addTrip(feedId, { routeId, serviceId, headsign, stops: stops.map(({ stopId, arrival, departure }) => ({ stopId: stopId.trim(), arrival, departure })) })
      onCreated(id, routeId)
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  const nextKey = stops.reduce((max, stop) => Math.max(max, stop.key), -1) + 1

  return (
    <form className="editor-card trip-copy" onSubmit={submit}>
      <h3>{t('New trip (copy of {v1})', { v1: source.routeName || t('Unnamed line') })}</h3>
      <div className="form-row">
        <label className="field field-grow"><span>{t('Line')}</span>
          <select value={routeId} onChange={(event) => setRouteId(event.target.value)}>
            {routes.length === 0 && <option value={routeId}>{source.routeName || routeId}</option>}
            {routes.map((route) => <option key={route.id} value={route.id}>{[route.shortName, route.longName].filter(Boolean).join(' · ') || route.id}</option>)}
          </select>
        </label>
        <label className="field"><span>{t('Calendar')}</span>
          <select value={serviceId} onChange={(event) => setServiceId(event.target.value)}>
            {services.length === 0 && <option value={serviceId}>{serviceId}</option>}
            {services.map((service) => <option key={service.id} value={service.id}>{service.id} ({service.startDate}–{service.endDate})</option>)}
          </select>
        </label>
        <label className="field"><span>{t('Direction')}</span><input value={headsign} maxLength={200} onChange={(event) => setHeadsign(event.target.value)} /></label>
      </div>
      <div className="form-row form-row-end">
        <label className="field field-short"><span>{t('Shift all times (minutes)')}</span><input value={shift} onChange={(event) => setShift(event.target.value)} /></label>
        <button type="button" className="secondary" onClick={applyShift}>{t('Shift')}</button>
      </div>
      <div className="table-wrap">
        <table className="times">
          <caption className="visually-hidden">{t('Stops of the new trip')}</caption>
          <thead>
            <tr><th scope="col">{t('Stop code')}</th><th scope="col">{t('Stop')}</th><th scope="col">{t('Arrival')}</th><th scope="col">{t('Departure')}</th><th scope="col"><span className="visually-hidden">{t('Action')}</span></th></tr>
          </thead>
          <tbody>
            {stops.map((stop, index) => (
              <tr key={stop.key}>
                <td><input value={stop.stopId} required aria-label={t('Stop {v0} code', { v0: index + 1 })} onChange={(event) => update(stop.key, { stopId: event.target.value, stopName: '' })} /></td>
                <td>{stop.stopName}</td>
                <td><input value={stop.arrival} aria-label={t('Stop {v0} arrival time', { v0: index + 1 })} onChange={(event) => update(stop.key, { arrival: event.target.value })} /></td>
                <td><input value={stop.departure} aria-label={t('Stop {v0} departure time', { v0: index + 1 })} onChange={(event) => update(stop.key, { departure: event.target.value })} /></td>
                <td><button type="button" className="secondary" aria-label={t('Remove stop {v0}', { v0: index + 1 })} onClick={() => setStops(stops.filter((item) => item.key !== stop.key))}>{t('Remove')}</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <button type="button" className="secondary" onClick={() => setStops([...stops, { key: nextKey, stopId: '', stopName: '', arrival: '', departure: '' }])}>{t('Add a stop row')}</button>
      {error && <p role="alert" className="form-error">{error}</p>}
      <div className="card-actions">
        <button type="submit" className="primary" disabled={busy}>{busy ? t('Adding…') : t('Add the trip')}</button>
        <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t('Cancel')}</button>
      </div>
    </form>
  )
}
