import { t, msg, useLang } from './i18n'
import { ArrowLeft, ArrowUpDown, Car, Clock, LoaderCircle, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { ApiError, fetchInfo, fetchPlan, type Coordinate, type Info, type Itinerary, type Leg, type Plan } from './api'
import { formatDateTime, formatDistance, formatDuration, formatTime, minutesLate, modeColors, modeLabel, toLocalInput } from './format'
import { Logo } from './Logo'
import { MapView } from './MapView'
import { ModeIcon } from './ModeIcon'
import { Preferences } from './Preferences'
import { PlaceField, type PickedPoint } from './PlaceField'

type PlanState =
  | { status: 'loading' }
  | { status: 'ready'; plan: Plan }
  | { status: 'error'; message: string }

function errorMessage(error: unknown) {
  return error instanceof ApiError ? error.message : t('Something unexpected went wrong. Try again.')
}

const MAP_POINT_LABEL = msg('Point chosen on the map')

export function App({ noPublication = false }: { noPublication?: boolean }) {
  useLang()
  const [info, setInfo] = useState<Info | null>(null)
  const [infoError, setInfoError] = useState<string | null>(null)
  const [from, setFrom] = useState<PickedPoint | null>(null)
  const [to, setTo] = useState<PickedPoint | null>(null)
  const [focusPoint, setFocusPoint] = useState<Coordinate | null>(null)
  const toInput = useRef<HTMLInputElement>(null)
  const [active, setActive] = useState<'from' | 'to'>('from')
  const [time, setTime] = useState(() => toLocalInput(new Date()))
  const [timeChosen, setTimeChosen] = useState(false)
  const [editingTime, setEditingTime] = useState(false)
  const [disabledModes, setDisabledModes] = useState<string[]>([])
  const [state, setState] = useState<PlanState>({ status: 'loading' })
  const [selected, setSelected] = useState(0)
  const [retry, setRetry] = useState(0)

  const [infoAttempt, setInfoAttempt] = useState(0)
  useEffect(() => {
    let current = true
    fetchInfo().then(
      value => { if (current) setInfo(value) },
      error => { if (current) setInfoError(errorMessage(error)) },
    )
    return () => { current = false }
  }, [infoAttempt])

  const modes = useMemo(() => info?.availableModes.filter((mode) => !disabledModes.includes(mode)) ?? [], [info, disabledModes])

  // Memoized so that it only changes with the input, not on every render.
  const searchTime = useMemo(() => {
    const date = new Date(time)
    return Number.isNaN(date.getTime()) ? null : date
  }, [time])

  useEffect(() => {
    if (!from || !to || !searchTime) return

    const controller = new AbortController()
    setState({ status: 'loading' })
    setSelected(0)
    fetchPlan(from, to, searchTime, modes, controller.signal).then(
      (plan) => setState({ status: 'ready', plan }),
      (error) => {
        if (!controller.signal.aborted) setState({ status: 'error', message: errorMessage(error) })
      },
    )
    return () => controller.abort()
  }, [from, to, searchTime, modes, retry])

  const searchable = Boolean(from && to && searchTime)
  const resultsSection = useRef<HTMLElement>(null)

  // On phones the results sit below the form, where nobody would notice them arriving.
  useEffect(() => {
    if (state.status === 'ready' && window.matchMedia('(max-width: 767px)').matches) {
      resultsSection.current?.scrollIntoView({ block: 'start' })
    }
  }, [state])

  const options: { itinerary: Itinerary; walkingOnly: boolean }[] =
    searchable && state.status === 'ready'
      ? [
          ...state.plan.itineraries.map((itinerary) => ({ itinerary, walkingOnly: false })),
          ...state.plan.direct.map((itinerary) => ({ itinerary, walkingOnly: true })),
        ]
      : []
  const current = options[selected]?.itinerary ?? null

  function pickOnMap(coordinate: Coordinate) {
    const point = { ...coordinate, label: t(MAP_POINT_LABEL) }
    if (active === 'from') {
      setFrom(point)
      setActive('to')
    } else {
      setTo(point)
    }
  }

  function pickFromSearch(kind: 'from' | 'to', point: PickedPoint) {
    setFocusPoint(point)
    if (kind === 'from') {
      setFrom(point)
      setActive('to')
      if (!to) toInput.current?.focus()
    } else {
      setTo(point)
    }
  }

  function swap() {
    setFrom(to)
    setTo(from)
  }

  function clear() {
    setFrom(null)
    setTo(null)
    setActive('from')
  }

  function toggleMode(mode: string) {
    setDisabledModes((list) => {
      if (list.includes(mode)) return list.filter((item) => item !== mode)
      // At least one mode must stay on, or there is nothing to search with.
      return modes.length > 1 ? [...list, mode] : list
    })
  }

  if (infoError) {
    return (
      <main className="message-page">
        <Logo size={40} />
        <h1>Transitloom</h1>
        <p role="alert">{infoError}</p>
        {noPublication && (
          <p>{t('Route preview needs published data.')} <a href="#publishing">{t('Publications')}</a></p>
        )}
        <button type="button" className="secondary" onClick={() => { setInfoError(null); setInfoAttempt(count => count + 1) }}>{t('Try again')}</button>
        {window.location.hash === '#preview' && <a href="#">{t('Back to the panel')}</a>}
      </main>
    )
  }

  if (!info) {
    return (
      <main className="message-page">
        <Logo size={40} />
        <h1>Transitloom</h1>
        <p role="status">{t('Loading…')}</p>
        {window.location.hash === '#preview' && <a href="#">{t('Back to the panel')}</a>}
      </main>
    )
  }

  const earliest = options.length > 1 ? Math.min(...options.map(({ itinerary }) => new Date(itinerary.arrival).getTime())) : null

  return (
    <div className="layout">
      <main className="panel">
        <header className="brand">
          <Logo />
          <div>
            <h1>Transitloom</h1>
            <p>{t('{name} · preview of the published data', { name: info.name })}</p>
          </div>
          <Preferences />
          <a className="icon-button" href="#" aria-label={t('Back to the panel')} title={t('Back to the panel')}><ArrowLeft size={18} aria-hidden="true" /></a>
        </header>

        <section aria-label={t('Trip details')} className="trip">
          <div className="points">
            <PlaceField kind="from" label={t('From')} point={from} active={active === 'from'} onFocus={() => setActive('from')} onPick={(point) => pickFromSearch('from', point)} onClear={() => setFrom(null)} />
            <PlaceField kind="to" label={t('To')} point={to} active={active === 'to'} inputRef={toInput} onFocus={() => setActive('to')} onPick={(point) => pickFromSearch('to', point)} onClear={() => setTo(null)} />
            <button type="button" className="swap" aria-label={t('Swap direction')} title={t('Swap direction')} onClick={swap} disabled={!from && !to}>
              <ArrowUpDown size={18} aria-hidden="true" />
            </button>
          </div>
          <div className="hint-row">
            {!(from && to) && <p className="hint">{t('Type, or tap the map.')}</p>}
            {(from || to) && (
              <button type="button" className="link-button" onClick={clear}>
                <X size={16} aria-hidden="true" />{t('Clear')}</button>
            )}
          </div>

          <div className="trip-options" role="group" aria-label={t('Options')}>
            <button type="button" className="chip on" aria-expanded={editingTime} onClick={() => setEditingTime(!editingTime)}>
              <Clock size={16} aria-hidden="true" />
              {timeChosen && searchTime ? formatDateTime(searchTime) : t('Now')}
            </button>
            {info.availableModes.map((mode) => {
              const on = !disabledModes.includes(mode)
              return (
                <button key={mode} type="button" className={`chip ${on ? 'on' : ''}`} style={{ '--mode-color': modeColors[mode] ?? modeColors.other } as CSSProperties} aria-pressed={on} onClick={() => toggleMode(mode)}>
                  <ModeIcon mode={mode} />
                  {modeLabel(mode)}
                </button>
              )
            })}
          </div>
          {editingTime && (
            <div className="time-editor">
              <label className="field">
                <span>{t('Departure time')}</span>
                <input
                  type="datetime-local"
                  value={time}
                  onChange={(event) => {
                    setTime(event.target.value)
                    setTimeChosen(true)
                  }}
                />
              </label>
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  setTime(toLocalInput(new Date()))
                  setTimeChosen(false)
                  setEditingTime(false)
                }}
              >{t('Now')}</button>
            </div>
          )}
        </section>

        <section ref={resultsSection} aria-label={t('Routes')} className="results" aria-live="polite">
          {searchable && state.status === 'loading' && (
            <p className="muted" role="status">
              <LoaderCircle size={16} className="spin" aria-hidden="true" />{t('Finding routes…')}</p>
          )}
          {searchable && state.status === 'error' && (
            <div className="error" role="alert">
              <p>{state.message}</p>
              <button type="button" className="secondary" onClick={() => setRetry((count) => count + 1)}>{t('Try again')}</button>
            </div>
          )}
          {searchable && state.status === 'ready' && options.length === 0 && (
            <p className="muted">{t('No route found for these points and transit modes. Try other points or modes; current data may not be published for the chosen mode.')}</p>
          )}
          {options.length > 0 && (
            <>
              <h2>{t('{length} route found|{length} routes found', { length: options.length })}</h2>
              <ul className="options">
                {options.map(({ itinerary, walkingOnly }, index) => (
                  <li key={index}>
                    <button type="button" className={`option ${index === selected ? 'selected' : ''}`} aria-pressed={index === selected} onClick={() => setSelected(index)}>
                      {new Date(itinerary.arrival).getTime() === earliest && <span className="option-tag">{t('Earliest arrival')}</span>}
                      <span className="option-times">
                        <strong>{approximateFrom(itinerary, 0) && '~'}{formatTime(itinerary.departure)} – {approximateFrom(itinerary) && '~'}{formatTime(itinerary.arrival)}</strong>
                        <span className="option-duration">{formatDuration(itinerary.durationSeconds)}</span>
                      </span>
                      {itinerary.legs.some((leg) => leg.cancelled) && <span className="cancelled">{t('This trip is cancelled')}</span>}
                      <span className="leg-bar" aria-hidden="true">
                        {itinerary.legs.map((leg, legIndex) => (
                          <span key={legIndex} style={{ flexGrow: leg.durationSeconds, background: modeColors[leg.mode] ?? modeColors.other, opacity: leg.mode === 'walk' ? 0.45 : 1 }} />
                        ))}
                      </span>
                      <span className="option-lines">
                        {walkingOnly ? (
                          <span className="muted">{t('Walking only')}</span>
                        ) : (
                          itinerary.legs.filter((leg) => leg.mode !== 'walk').map((leg, legIndex) => (
                            <span key={legIndex} className="line-chip" style={{ background: modeColors[leg.mode] ?? modeColors.other }}>
                              <ModeIcon mode={leg.mode} size={14} />
                              {leg.line?.name ?? modeLabel(leg.mode)}
                              {leg.line?.carriesCars && <Car size={14} aria-label={t('takes cars')} />}
                            </span>
                          ))
                        )}
                      </span>
                      <span className="muted">{tripSummary(itinerary)}</span>
                    </button>
                    {index === selected && <Steps itinerary={itinerary} />}
                  </li>
                ))}
              </ul>
            </>
          )}
        </section>
      </main>

      <MapView
        info={info}
        from={from}
        to={to}
        itinerary={current}
        focusPoint={focusPoint}
        onPick={pickOnMap}
        onMove={(kind, coordinate) => (kind === 'from' ? setFrom : setTo)({ ...coordinate, label: t(MAP_POINT_LABEL) })}
      />
    </div>
  )
}

function tripSummary(itinerary: Itinerary) {
  const walked = itinerary.legs.reduce((total, leg) => total + (leg.mode === 'walk' ? leg.durationSeconds : 0), 0)
  const transfers = itinerary.transfers === 0 ? t('No transfers') : t('{transfers} transfer|{transfers} transfers', { transfers: itinerary.transfers })
  return walked > 0 ? t('{transfers} · {v1} walking', { transfers, v1: formatDuration(walked) }) : transfers
}

/** Whether a time is only an estimate: one depends on every leg up to and including its own. A live leg has live times. */
function approximateFrom(itinerary: Itinerary, legIndex = itinerary.legs.length - 1) {
  return itinerary.legs.slice(0, legIndex + 1).some((leg) => leg.line?.approximate && !leg.realtime)
}

function LiveDelay({ leg }: { leg: Leg }) {
  const late = minutesLate(leg.scheduledDeparture, leg.departure)
  if (!leg.realtime || late === 0) return null
  const delay = late > 0 ? t('{late} min late', { late }) : t('{v0} min early', { v0: -late })
  return <span className="muted">{t('Scheduled {v0}, {delay}', { v0: formatTime(leg.scheduledDeparture), delay })}</span>
}

function Steps({ itinerary }: { itinerary: Itinerary }) {
  const last = itinerary.legs[itinerary.legs.length - 1]
  return (
    <ol className="steps" aria-label={t('Steps of the selected route')}>
      {itinerary.legs.map((leg, index) => (
        <li key={index} className="step">
          <span className="step-time">
            {approximateFrom(itinerary, index) && '~'}{formatTime(leg.departure)}
            {leg.realtime && <span className="live-tag">{t('Live')}</span>}
          </span>
          <span className={`step-rail ${leg.mode === 'walk' ? 'walk' : ''}`} style={{ '--leg-color': modeColors[leg.mode] ?? modeColors.other } as CSSProperties} aria-hidden="true" />
          <span className="step-body">
            <span className="step-title">
              {leg.mode === 'walk'
                ? t('Walk{v0}', { v0: leg.distanceMeters ? `, ${formatDistance(leg.distanceMeters)}` : '' })
                : `${modeLabel(leg.mode)}${leg.line?.name ? ` ${leg.line.name}` : ''}${leg.line?.headsign ? (leg.line.headsign === 'Ring' ? t(', circular line') : t(', towards {headsign}', { headsign: leg.line.headsign })) : ''}${leg.line?.carriesCars ? t(' · takes cars') : ''}`}
            </span>
            <span className="muted">
              {leg.from.name ?? t('Start point')} → {leg.to.name ?? t('End point')}
            </span>
            {leg.cancelled && <span className="cancelled">{t('This trip is cancelled')}</span>}
            <span className="muted">
              {formatDuration(leg.durationSeconds)}
              {leg.intermediateStops.length > 0 && t(', {length} intermediate stop|, {length} intermediate stops', { length: leg.intermediateStops.length })}
            </span>
            <LiveDelay leg={leg} />
            {leg.line?.approximate && !leg.realtime && <span className="muted">{t('No fixed timetable, times are approximate.')}</span>}
            {leg.alerts.map((alert, alertIndex) => (
              <span key={alertIndex} className="alert" role="note">
                {alert.title && <strong>{alert.title}</strong>}
                {alert.description}
              </span>
            ))}
          </span>
        </li>
      ))}
      <li className="step step-last">
        <span className="step-time">{approximateFrom(itinerary) && '~'}{formatTime(itinerary.arrival)}</span>
        <span className="step-rail" style={{ '--leg-color': 'var(--color-accent)' } as CSSProperties} aria-hidden="true" />
        <span className="step-body"><span className="step-title">{t('Arrival')}</span><span className="muted">{last?.to.name ?? t('End point')}</span></span>
      </li>
    </ol>
  )
}
