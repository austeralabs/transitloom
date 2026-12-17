import { LoadError } from './LoadError'
import { locale, t } from '../i18n'
import { ChevronRight, Clock3, Settings2, FileUp, ListOrdered, Pencil, Plus, Route, Trash2 } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { dayLabel, daysUntil, fromDateInput, runLines, toDateInput } from '../format'
import { LineBadge, LineSummary, RecordSearch, TransitBrowser } from './TransitBrowser'
import { AdminError, UnauthorizedError, type AdminApi, type AdminDirection, type AdminLine, type AdminLineDetail, type AdminSchedule } from './adminApi'
import { useFormClose } from './useLeaveWarning'
import { Modal, useConfirm } from './Dialog'
import { BandFields, DayFields, LineForm, NO_DAYS, newDraft, takenDays, toBands, type BandDraft, type ScheduleDraft } from './LineForm'
import { StopPicker, type PickedStop } from './StopPicker'
import { TimetableImportDialog } from './TimetableImportDialog'

const EXPIRY_WARNING_DAYS = 14

type LineNavigation = { active: boolean; onTrips: (line: AdminLine) => void }
type Props = LineNavigation & { api: AdminApi; feedId: string; hasFile: boolean; onChanged: () => void; onUnauthorized: () => void }

function failureText(error: unknown) {
  return error instanceof AdminError ? error.message : t('The action could not be completed. Try again.')
}

export const lineTitle = (line: Pick<AdminLine, 'shortName' | 'longName'>) => [line.shortName, line.longName].filter(Boolean).join(' · ') || t('Unnamed line')

export function LinesEditor({ api, feedId, active, onTrips, hasFile, onChanged, onUnauthorized }: Props) {
  const [lines, setLines] = useState<AdminLine[] | null>(null)
  const [filter, setFilter] = useState('')
  const [selected, setSelected] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const [importing, setImporting] = useState(false)
  const [drawing, setDrawing] = useState<string | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [reload, setReload] = useState(0)
  const [error, setError] = useState<string | null>(null)
  const [starting, setStarting] = useState(false)

  useEffect(() => {
    if (!active || !hasFile) return
    let current = true
    api.lines(feedId).then(
      (loaded) => {
        if (!current) return
        setLoadError(null)
        setLines(loaded)
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setLoadError(failureText(failure))
      },
    )
    return () => {
      current = false
    }
  }, [active, hasFile, api, feedId, reload, onUnauthorized])

  function changed() {
    onChanged()
    setReload((count) => count + 1)
  }

  async function drawAll() {
    const road = (lines ?? []).filter((line) => ['3', '11'].includes(line.type))
    setError(null)
    try {
      // One request per line, so that a large city cannot outlast a request's time limit.
      for (const [index, line] of road.entries()) {
        setDrawing(t('{done} of {all} lines', { done: index + 1, all: road.length }))
        await api.drawShape(feedId, line.id)
      }
      changed()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setDrawing(null)
    }
  }

  async function start() {
    setStarting(true)
    setError(null)
    try {
      await api.startFeed(feedId)
      changed()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setStarting(false)
    }
  }

  if (!hasFile) {
    return (
      <div className="stop-placeholder">
        <p>{t('This agency has no readable file. You can enter its lines by hand here.')}</p>
        <button type="button" className="primary" disabled={starting} onClick={() => void start()}>{starting ? t('Preparing…') : t('Start from scratch')}</button>
        {error && <p role="alert" className="form-error">{error}</p>}
      </div>
    )
  }

  if (adding) {
    return (
      <LineForm
        api={api}
        feedId={feedId}
        onCancel={() => setAdding(false)}
        onUnauthorized={onUnauthorized}
        onCreated={(id) => {
          setAdding(false)
          setFilter('')
          setSelected(id)
          changed()
        }}
      />
    )
  }

  const text = filter.trim().toLocaleLowerCase('tr-TR')
  const shown = (lines ?? []).filter((line) => !text || lineTitle(line).toLocaleLowerCase('tr-TR').includes(text))
  const trips = shown.reduce((total, line) => total + line.tripCount, 0)
  const list = (
    <>
      <RecordSearch label={t('Search lines')} value={filter} onChange={(value) => { setFilter(value); setSelected(null) }} />
      {lines && (
        <p role="status" className="record-count">
          {t('{length} line|{length} lines', { length: shown.length.toLocaleString(locale()) })}
          <span className="mobile-total"> · {t('{v0} trip|{v0} trips', { v0: trips.toLocaleString(locale()) })}</span>
        </p>
      )}
      {loadError && <LoadError message={loadError} retry={() => { setLoadError(null); setReload(count => count + 1) }} />}
      {!lines && !loadError && <p role="status" className="record-empty">{t('Reading lines, large data can take a few seconds…')}</p>}
      {lines && !shown.length && <p className="record-empty">{text ? t('No matching lines.') : t('No lines yet. Add a line or import a timetable.')}</p>}
      <ul className="record-rows" key={text}>
        {shown.map((line) => (
          <li key={line.id}>
            <button type="button" className="record-option" data-record={line.id} aria-pressed={selected === line.id} onClick={() => setSelected(line.id)}>
              <LineBadge line={line} />
              <span className="record-text">
                {(line.longName || !line.shortName) && <strong>{line.longName || t('Unnamed line')}</strong>}
                <span className="muted">
                  {line.tripCount === 0 ? t('No trips') : t('{v0} trip|{v0} trips', { v0: line.tripCount.toLocaleString(locale()) })}
                  {line.carriesCars && <> {t('· takes cars')}</>}{line.approximate && <> {t('· approximate times')}</>}
                </span>
              </span>
              <ChevronRight size={16} aria-hidden="true" />
            </button>
          </li>
        ))}
      </ul>
    </>
  )

  return (
    <section className="transit-screen" aria-label={t('Lines')}>
      <div className="transit-header">
        <h2>{t('Lines')}</h2>
        <div className="card-actions">
          {lines?.some((line) => ['3', '11'].includes(line.type)) && <button type="button" className="secondary" disabled={drawing !== null} onClick={() => void drawAll()}><Route size={16} aria-hidden="true" />{drawing ?? t('Draw all bus paths')}</button>}
          <button type="button" className="secondary" onClick={() => setImporting(true)}><FileUp size={16} aria-hidden="true" />{t('Add from Excel timetable')}</button>
          <button type="button" className="primary" onClick={() => setAdding(true)}><Plus size={16} aria-hidden="true" />{t('Add a new line')}</button>
        </div>
      </div>
      {importing && <TimetableImportDialog api={api} feedId={feedId} onClose={() => setImporting(false)} onUnauthorized={onUnauthorized} onImported={() => { setImporting(false); changed() }} />}
      {error && <p role="alert" className="form-error">{error}</p>}
      <TransitBrowser list={list} selected={selected} back={t('Back to lines')} onBack={() => setSelected(null)}>
        {selected
          ? <LinePage key={selected} api={api} feedId={feedId} routeId={selected} active={active} onTrips={onTrips} onChanged={changed} onRemoved={() => { setSelected(null); changed() }} onUnauthorized={onUnauthorized} />
          : lines && <LineSummary lines={shown} onSelect={setSelected} />}
      </TransitBrowser>
    </section>
  )
}

const directionName = (direction: AdminDirection) =>
  direction.stops.length === 0 ? direction.headsign || t('Direction') : direction.ring ? t('Circular · Start: {v0}', { v0: direction.stops[0]?.name }) : `${direction.stops[0]?.name} → ${direction.stops[direction.stops.length - 1]?.name}`

type Editing =
  | { kind: 'name' }
  | { kind: 'schedule'; direction: AdminDirection; schedule: AdminSchedule }
  | { kind: 'new-days'; direction: AdminDirection }
  | { kind: 'stops'; direction: AdminDirection }

function LinePage({ api, feedId, routeId, active, onTrips, onChanged, onRemoved, onUnauthorized }: LineNavigation & { api: AdminApi; feedId: string; routeId: string; onChanged: () => void; onRemoved: () => void; onUnauthorized: () => void }) {
  const [line, setLine] = useState<AdminLineDetail | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [editing, setEditing] = useState<Editing | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [reload, setReload] = useState(0)
  const [directionIndex, setDirectionIndex] = useState(0)
  const [drawing, setDrawing] = useState(false)
  const [drawn, setDrawn] = useState(false)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    if (!active) return
    let current = true
    api.line(feedId, routeId).then(
      (loaded) => {
        if (!current) return
        setLoadError(null)
        setLine(loaded)
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setLoadError(failureText(failure))
      },
    )
    return () => {
      current = false
    }
  }, [active, api, feedId, routeId, reload, onUnauthorized])

  if (loadError) return <LoadError message={loadError} retry={() => { setLoadError(null); setReload(count => count + 1) }} />
  if (!line) return <p role="status" className="muted">{t('Reading the line…')}</p>

  const currentDirection = Math.min(directionIndex, line.directions.length - 1)
  const direction = line.directions[currentDirection]

  function saved() {
    setEditing(null)
    setReload((count) => count + 1)
    onChanged()
  }

  async function remove() {
    const yes = await confirm({ title: t('Remove the line?'), body: t('All trips of line {v0} leave publishing. Before publishing you can restore them from the Check tab.', { v0: lineTitle(line!.line) }), action: t('Remove the line'), danger: true })
    if (!yes) return
    try {
      await api.removeLine(feedId, routeId)
      onRemoved()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    }
  }

  return (
    <div className="line-page">
      {dialog}
      {editing?.kind === 'name' && <NameForm api={api} feedId={feedId} line={line.line} onClose={() => setEditing(null)} onSaved={saved} onUnauthorized={onUnauthorized} />}
      {editing?.kind === 'schedule' && <ScheduleForm api={api} feedId={feedId} routeId={routeId} direction={editing.direction} schedule={editing.schedule} onClose={() => setEditing(null)} onSaved={saved} onUnauthorized={onUnauthorized} />}
      {editing?.kind === 'new-days' && <ScheduleForm api={api} feedId={feedId} routeId={routeId} direction={editing.direction} onClose={() => setEditing(null)} onSaved={saved} onUnauthorized={onUnauthorized} />}
      {editing?.kind === 'stops' && <StopsForm api={api} feedId={feedId} routeId={routeId} direction={editing.direction} onClose={() => setEditing(null)} onSaved={saved} onUnauthorized={onUnauthorized} />}

      <div className="line-head record-card">
        <h3><LineBadge line={line.line} />{line.line.longName || (!line.line.shortName && t('Unnamed line'))}</h3>
        <button type="button" className="primary" onClick={() => onTrips(line.line)}>
          <Clock3 size={16} aria-hidden="true" />{t('View trips')} ({line.line.tripCount.toLocaleString(locale())})
        </button>
      </div>

      {line.directions.length === 0 && <p className="muted stop-placeholder">{t('This line has no trips.')}</p>}
      {error && <p role="alert" className="form-error">{error}</p>}

      {line.directions.length > 1 && (
        <div className="segments" role="group" aria-label={t('Direction')}>
          {line.directions.map((item, index) => (
            <button key={item.templateTripId} type="button" className={`segment ${index === currentDirection ? 'selected' : ''}`} aria-pressed={index === currentDirection} onClick={() => setDirectionIndex(index)}>
              {directionName(item)}
            </button>
          ))}
        </div>
      )}

      {direction && (
        <section className="editor-card direction">
          {line.directions.length === 1 && <h4 className="direction-title">{directionName(direction)}</h4>}
          <div className="schedule-heading">
            <h4><Clock3 size={17} aria-hidden="true" />{t('Operating hours')}</h4>
            <button type="button" className="ghost" onClick={() => setEditing({ kind: 'new-days', direction })}><Plus size={16} aria-hidden="true" />{t('Add other days')}</button>
          </div>
          <ul className="schedule-list">
            {direction.schedules.map((schedule) => (
              <li key={schedule.serviceId}>
                <div className="schedule-days">
                  <strong>{schedule.days ? dayLabel(schedule.days) : t('Special days')}</strong>
                  <ServiceEnd feedId={feedId} end={schedule.endDate} />
                </div>
                <div className="schedule-runs">
                  {runLines(schedule.runs).map((text, index) => <span key={index}>{text}</span>)}
                </div>
                <button type="button" className="ghost" aria-label={t('Change {v0} times', { v0: schedule.days ? dayLabel(schedule.days) : t('Special days') })} onClick={() => setEditing({ kind: 'schedule', direction, schedule })}>{t('Change')}</button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {direction && (
        <details className="record-card stops-details">
          <summary><ListOrdered size={17} aria-hidden="true" />{t('{v0} stop|{v0} stops', { v0: direction.ring ? direction.stops.length - 1 : direction.stops.length })}</summary>
          <ol>{direction.stops.map((stop, index) => <li key={`${stop.id}-${index}`}>{stop.name}{stop.code ? <span className="muted">{t('· Sign no. {code}', { code: stop.code })}</span> : null}</li>)}</ol>
          <button type="button" className="secondary" onClick={() => setEditing({ kind: 'stops', direction })}><ListOrdered size={16} aria-hidden="true" />{t('Change stops')}</button>
        </details>
      )}

      <details className="record-card line-settings">
        <summary><Settings2 size={16} aria-hidden="true" />{t('Line settings')}</summary>
        <div className="editor-list">
          <div className="card-actions">
            <button type="button" className="ghost" onClick={() => setEditing({ kind: 'name' })}><Pencil size={16} aria-hidden="true" />{t('Rename')}</button>
            <button type="button" className="ghost danger" onClick={() => void remove()}><Trash2 size={16} aria-hidden="true" />{t('Remove')}</button>
          </div>
          {line.line.type === '4' && (
            <label className="check-row">
              <input
                type="checkbox"
                checked={line.line.carriesCars}
                onChange={(event) => {
                  const carries = event.target.checked
                  api.setCarriesCars(feedId, routeId, carries).then(saved, (failure) => {
                    if (failure instanceof UnauthorizedError) onUnauthorized()
                    else setError(failureText(failure))
                  })
                }}
              />
              <span>{t('Car ferry: also takes cars')}</span>
            </label>
          )}

          <label className="check-row">
            <input
              type="checkbox"
              checked={line.line.approximate}
              onChange={(event) => {
                api.setApproximate(feedId, routeId, event.target.checked).then(saved, (failure) => {
                  if (failure instanceof UnauthorizedError) onUnauthorized()
                  else setError(failureText(failure))
                })
              }}
            />
            <span>{t('Approximate times: no fixed timetable, like a minibus; a frequency is enough')}</span>
          </label>

          {['3', '11'].includes(String(line.line.type)) && line.directions.length > 0 && (
            <div>
              <button
                type="button"
                className="secondary"
                disabled={drawing}
                onClick={() => {
                  setDrawing(true)
                  setError(null)
                  setDrawn(false)
                  api.drawShape(feedId, routeId).then(
                    () => {
                      setDrawn(true)
                      saved()
                    },
                    (failure) => {
                      if (failure instanceof UnauthorizedError) onUnauthorized()
                      else setError(failureText(failure))
                    },
                  ).finally(() => setDrawing(false))
                }}
              >
                <Route size={16} aria-hidden="true" />{drawing ? t('Following the roads…') : t('Fit the path to the roads')}
              </button>
              {drawn && <span role="status" className="muted"> {t('Path saved. Publish to reach riders.')}</span>}
            </div>
          )}
        </div>
      </details>
    </div>
  )
}

/** When a set of days ends; once it is near or past, with the way to the calendar, where it is extended. */
function ServiceEnd({ end, feedId }: { end: string | null; feedId: string }) {
  if (!end) return null
  const days = daysUntil(toDateInput(end))
  const text = new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(`${toDateInput(end)}T00:00:00`))
  const extend = <a href={`#feed/${feedId}/dates`}>{t('Extend in the calendar')}</a>
  if (days < 0) return <span className="service-end"><span className="badge badge-bad">{t('Ended {text}', { text })}</span>{extend}</span>
  if (days <= EXPIRY_WARNING_DAYS) return <span className="service-end"><span className="badge badge-warning">{t('{days} day left|{days} days left', { days })}</span>{extend}</span>
  return <span className="muted">{t('Ends: {text}', { text })}</span>
}

function NameForm({ api, feedId, line, onClose, onSaved, onUnauthorized }: { api: AdminApi; feedId: string; line: AdminLine; onClose: () => void; onSaved: () => void; onUnauthorized: () => void }) {
  const [shortName, setShortName] = useState(line.shortName ?? '')
  const [longName, setLongName] = useState(line.longName ?? '')
  const dirty = shortName !== (line.shortName ?? '') || longName !== (line.longName ?? '')
  const { close, dialog } = useFormClose(dirty, onClose)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    try {
      await api.saveRoute(feedId, line.id, { shortName, longName })
      onSaved()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={t('Line name')} onClose={close}>
      {dialog}
      <form onSubmit={submit}>
        <label className="field"><span>{t('Number')}</span><input value={shortName} maxLength={200} onChange={(event) => setShortName(event.target.value)} /></label>
        <label className="field"><span>{t('Name')}</span><input value={longName} maxLength={200} onChange={(event) => setLongName(event.target.value)} /></label>
        {error && <p role="alert" className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="secondary" onClick={close}>{t('Cancel')}</button>
          <button type="submit" className="primary" disabled={busy || !dirty}>{busy ? t('Saving…') : t('Save')}</button>
        </div>
      </form>
    </Modal>
  )
}

/** Changes one set of days, or with no schedule adds new days to the direction. */
function ScheduleForm({ api, feedId, routeId, direction, schedule, onClose, onSaved, onUnauthorized }: { api: AdminApi; feedId: string; routeId: string; direction: AdminDirection; schedule?: AdminSchedule; onClose: () => void; onSaved: () => void; onUnauthorized: () => void }) {
  const [bands, setBands] = useState<BandDraft[]>(() => schedule
    ? schedule.runs.map((run) => ({ from: run.from, to: run.to, every: run.every === null ? '' : String(run.every) }))
    : [{ from: '06:00', to: '23:00', every: '15' }])
  const [draft, setDraft] = useState<ScheduleDraft>(() => newDraft(0, NO_DAYS))
  const [initial] = useState({ bands, draft })
  const dirty = bands.length !== initial.bands.length || bands.some((band, i) => {
    const original = initial.bands[i]
    return band.from !== original.from || band.to !== original.to || band.every !== original.every
  }) || draft.start !== initial.draft.start || draft.end !== initial.draft.end || draft.days.some((day, i) => day !== initial.draft.days[i])
  const { close, dialog } = useFormClose(dirty, onClose)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.changeSchedule(feedId, routeId, schedule
        ? { templateTripId: schedule.templateTripId, serviceId: schedule.serviceId, bands: toBands(bands) }
        : { templateTripId: direction.templateTripId, newService: { days: draft.days, startDate: fromDateInput(draft.start), endDate: fromDateInput(draft.end), bands: toBands(bands) } })
      onSaved()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={schedule ? t('{v0} times', { v0: schedule.days ? dayLabel(schedule.days) : t('Special days') }) : t('Add other days')} onClose={close}>
      {dialog}
      <form onSubmit={submit}>
        <p className="muted">{directionName(direction)}</p>
        {!schedule && <DayFields draft={draft} taken={takenDays(draft, direction.schedules.map((item) => ({ days: item.days, start: toDateInput(item.startDate ?? ''), end: toDateInput(item.endDate ?? '') })))} onChange={setDraft} />}
        <BandFields bands={bands} onChange={setBands} />
        {schedule && bands.length === 0 && <p className="notice">{t('No trips remain in this direction on these days.')}</p>}
        {schedule && <p className="muted">{t('Trips in time ranges you did not change stay as they are.')}</p>}
        {error && <p role="alert" className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="secondary" onClick={close}>{t('Cancel')}</button>
          <button type="submit" className="primary" disabled={busy}>{busy ? t('Saving…') : t('Save')}</button>
        </div>
      </form>
    </Modal>
  )
}

function StopsForm({ api, feedId, routeId, direction, onClose, onSaved, onUnauthorized }: { api: AdminApi; feedId: string; routeId: string; direction: AdminDirection; onClose: () => void; onSaved: () => void; onUnauthorized: () => void }) {
  // A ring's closing stop is added back by the server, and is not something to manage in the list.
  const [stops, setStops] = useState<PickedStop[]>(() => (direction.ring ? direction.stops.slice(0, -1) : direction.stops)
    .filter((stop) => stop.latitude !== null && stop.longitude !== null)
    .map((stop) => ({ id: stop.id, name: stop.name, latitude: stop.latitude!, longitude: stop.longitude! })))
  const [minutes, setMinutes] = useState(String(direction.schedules[0]?.minutes || 30))
  const [initial] = useState({ stops, minutes })
  const dirty = minutes !== initial.minutes || stops.length !== initial.stops.length || stops.some((stop, i) => stop.id !== initial.stops[i].id)
  const { close, dialog } = useFormClose(dirty, onClose)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.changeLineStops(feedId, routeId, { templateTripId: direction.templateTripId, stopIds: stops.map((stop) => stop.id), minutes: Number(minutes) })
      onSaved()
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={t('Change stops')} wide onClose={close}>
      {dialog}
      <form onSubmit={submit}>
        <StopPicker api={api} feedId={feedId} stops={stops} closed={direction.ring} onChange={setStops} onUnauthorized={onUnauthorized} />
        <label className="field field-short"><span>{direction.ring ? t('Minutes for one round') : t('Minutes end to end')}</span><input value={minutes} inputMode="numeric" required onChange={(event) => setMinutes(event.target.value)} /></label>
        <p className="notice">{t('All trips in this direction keep their departure times; times at intermediate stops are recalculated from distance.')}</p>
        {error && <p role="alert" className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="secondary" onClick={close}>{t('Cancel')}</button>
          <button type="submit" className="primary" disabled={busy}>{busy ? t('Saving…') : t('Save')}</button>
        </div>
      </form>
    </Modal>
  )
}
