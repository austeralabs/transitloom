import { locale, t, msg } from '../i18n'
import { useEffect, useState, type FormEvent } from 'react'
import { useLeaveWarning } from './useLeaveWarning'
import { shiftTime } from '../format'
import { useConfirm } from './Dialog'
import { useReveal } from './useReveal'
import { AdminError, UnauthorizedError, type AdminApi, type AdminRoute, type AdminService, type AdminStopTime, type AdminTrip, type AdminTripDetail } from './adminApi'

const PAGE_SIZE = 50
const SAVED = msg('Saved. Riders will see it once published.')

type Props = {
  api: AdminApi
  feedId: string
  routeId?: string
  onlyProblems: boolean
  onOnlyProblemsChange: (value: boolean) => void
  onChanged: () => void
  onUnauthorized: () => void
}

function failureText(error: unknown) {
  return error instanceof AdminError ? error.message : t('The action could not be completed. Try again.')
}

export function TripsEditor({ api, feedId, routeId, onlyProblems, onOnlyProblemsChange, onChanged, onUnauthorized }: Props) {
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<{ total: number; problemTrips: number; trips: AdminTrip[] } | null>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [copying, setCopying] = useState<AdminTripDetail | null>(null)
  const [reload, setReload] = useState(0)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let current = true
    const timer = window.setTimeout(() => {
      api.trips(feedId, query.trim(), onlyProblems, page, routeId).then(
        (loaded) => {
          if (!current) return
          setResult(loaded)
          setError(null)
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

  const pages = result ? Math.max(1, Math.ceil(result.total / PAGE_SIZE)) : 1
  const detail = useReveal(copying ?? selected)

  return (
    <div className="trips-editor">
      <div className="editor-list">
        <label className="field">
          <span>{t('Search line name, direction or trip code')}</span>
          <input
            type="search"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setPage(1)
            }}
          />
        </label>
        <label className="check-row">
          <input
            type="checkbox"
            checked={onlyProblems}
            onChange={(event) => {
              onOnlyProblemsChange(event.target.checked)
              setPage(1)
            }}
          />
          <span>{t('Only trips with time problems{v1}', { v1: result ? ` (${result.problemTrips.toLocaleString(locale())})` : '' })}</span>
        </label>
        {error && <p role="alert" className="form-error">{error}</p>}
        {!result && !error && <p role="status" className="muted">{t('Reading trips, large data can take a few seconds…')}</p>}
        {result && <p role="status" className="muted">{t('{v0} trip|{v0} trips', { v0: result.total.toLocaleString(locale()) })}</p>}
        {result?.total === 0 && onlyProblems && <p className="muted">{t('No trips with time problems.')}</p>}
        <ul className="stop-list">
          {result?.trips.map((trip) => (
            <li key={trip.id}>
              <button type="button" className={`stop-option ${selected === trip.id ? 'selected' : ''}`} aria-pressed={selected === trip.id} onClick={() => {
                setCopying(null)
                setSelected(trip.id)
              }}>
                <span className="trip-time">
                  {trip.routeName || t('Unnamed line')} · {trip.firstDeparture ?? t('No times')}
                  {trip.lastArrival ? ` – ${trip.lastArrival}` : ''}
                </span>
                <span className="muted">{t('{v1}{stopCount} stops · Code {id}', { v1: trip.headsign ? `${trip.headsign} · ` : '', stopCount: trip.stopCount, id: trip.id })}</span>
                {trip.problemCount > 0 && <span className="time-note">{t('{problemCount} problem time|{problemCount} problem times', { problemCount: trip.problemCount })}</span>}
                {trip.edited && <span className="muted">{t('Corrected')}</span>}
                {trip.removed && <span className="muted">{t('Will leave publishing')}</span>}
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
      {copying && (
        <NewTripForm
          source={copying}
          api={api}
          feedId={feedId}
          onCancel={() => setCopying(null)}
          onCreated={(id) => {
            setCopying(null)
            setSelected(id)
            onChanged()
            setReload((count) => count + 1)
          }}
          onUnauthorized={onUnauthorized}
        />
      )}
      {!copying && (selected ? (
        <TripForm
          key={selected}
          api={api}
          feedId={feedId}
          tripId={selected}
          onSaved={() => {
            onChanged()
            setReload((count) => count + 1)
          }}
          onCopy={setCopying}
          onUnauthorized={onUnauthorized}
        />
      ) : (
        <p className="muted stop-placeholder">{t('Choose a trip from the list to see its times. To add a new trip, open one and copy it.')}</p>
      ))}
      </div>
    </div>
  )
}

function TripForm({ api, feedId, tripId, onSaved, onCopy, onUnauthorized }: { api: AdminApi; feedId: string; tripId: string; onSaved: () => void; onCopy: (trip: AdminTripDetail) => void; onUnauthorized: () => void }) {
  const [trip, setTrip] = useState<AdminTripDetail | null>(null)
  const [drafts, setDrafts] = useState<Record<string, { arrival: string; departure: string }>>({})
  const [wrong, setWrong] = useState<string[]>([])
  const [message, setMessage] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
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
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setMessage({ kind: 'error', text: failureText(failure) })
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
    return message ? <p role="alert" className="form-error">{message.text}</p> : <p role="status" className="muted">{t('Reading the trip…')}</p>
  }

  const value = (time: AdminStopTime) => drafts[time.sequence] ?? { arrival: time.arrival, departure: time.departure }

  function update(time: AdminStopTime, field: 'arrival' | 'departure', text: string) {
    setDrafts({ ...drafts, [time.sequence]: { ...value(time), [field]: text } })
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
      if (failure instanceof UnauthorizedError) {
        onUnauthorized()
        return
      }

      setMessage({ kind: 'error', text: failureText(failure) })
      if (failure instanceof AdminError) setWrong(failure.sequences)
    } finally {
      setBusy(false)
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
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setMessage({ kind: 'error', text: failureText(failure) })
    } finally {
      setBusy(false)
    }
  }

  const hasProblem = (time: AdminStopTime) => wrong.includes(time.sequence) || (time.problem && !drafts[time.sequence])

  return (
    <form className="editor-card" onSubmit={submit}>
      {dialog}
      <h3>{trip.routeName || t('Unnamed line')}{trip.headsign ? t(', towards {headsign}', { headsign: trip.headsign }) : ''}</h3>
      {trip.removed && <p className="notice">{t('This trip will leave publishing. Return it first to correct its times.')}</p>}
      <p className="muted">{t('Trip {id} · Calendar {serviceId}. Times are in HH:MM:ss form; trips past midnight use values above 24:00:00.', { id: trip.id, serviceId: trip.serviceId })}</p>
      <div className="table-wrap">
        <table className="times">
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
                <td><input value={value(time).arrival} aria-label={t('{v0} arrival time', { v0: time.stopName || time.stopId })} aria-invalid={hasProblem(time)} onChange={(event) => update(time, 'arrival', event.target.value)} /></td>
                <td><input value={value(time).departure} aria-label={t('{v0} departure time', { v0: time.stopName || time.stopId })} aria-invalid={hasProblem(time)} onChange={(event) => update(time, 'departure', event.target.value)} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="card-actions">
        <button type="submit" className="primary" disabled={busy || changes.length === 0 || trip.removed}>{busy ? t('Saving…') : t('Save ({length})', { length: changes.length })}</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => onCopy(trip)}>{t('Add a new trip by copying')}</button>
        {trip.removed ? (
          <button type="button" className="secondary" disabled={busy} onClick={() => void setRemoved(false)}>{t('Return to publishing')}</button>
        ) : (
          <button type="button" className="secondary danger" disabled={busy} onClick={() => void setRemoved(true)}>{t('Remove the trip from publishing')}</button>
        )}
      </div>
      {message && <p role={message.kind === 'error' ? 'alert' : 'status'} className={message.kind === 'error' ? 'form-error' : 'form-ok'}>{message.text}</p>}
    </form>
  )
}

type DraftStop = { key: number; stopId: string; stopName: string; arrival: string; departure: string }

/** A new trip starts as a copy, since most new trips are another run of an existing one at a different time. */
function NewTripForm({ source, api, feedId, onCancel, onCreated, onUnauthorized }: { source: AdminTripDetail; api: AdminApi; feedId: string; onCancel: () => void; onCreated: (id: string) => void; onUnauthorized: () => void }) {
  const [routes, setRoutes] = useState<AdminRoute[]>([])
  const [services, setServices] = useState<AdminService[]>([])
  const [routeId, setRouteId] = useState(source.routeId)
  const [serviceId, setServiceId] = useState(source.serviceId)
  const [headsign, setHeadsign] = useState(source.headsign ?? '')
  const [stops, setStops] = useState<DraftStop[]>(() => source.stopTimes.map((time, key) => ({ key, stopId: time.stopId, stopName: time.stopName, arrival: time.arrival, departure: time.departure })))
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
    if (!Number.isInteger(minutes)) {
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
      onCreated(id)
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  const nextKey = stops.reduce((max, stop) => Math.max(max, stop.key), -1) + 1

  return (
    <form className="editor-card" onSubmit={submit}>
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
        <label className="field field-short"><span>{t('Shift all times (minutes)')}</span><input inputMode="numeric" value={shift} onChange={(event) => setShift(event.target.value)} /></label>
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
        <button type="button" className="secondary" onClick={onCancel}>{t('Cancel')}</button>
      </div>
    </form>
  )
}
