import { LoadError } from './LoadError'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { ChevronLeft, ChevronRight, FileUp, Map, MapPin, Plus, RotateCcw, Save } from 'lucide-react'
import { locale, serverText, t } from '../i18n'
import { countFarFrom, validPosition } from '../format'
import { AdminError, UnauthorizedError, type AdminStop, type StopImportResult } from './adminApi'
import { Feedback, readText, useRunner, type EditorProps } from './FeedEditors'
import { RecordSearch, TransitBrowser } from './TransitBrowser'
import { FileField } from './FileField'
import { Modal, useConfirm } from './Dialog'
import { StopMap, StopsPreviewMap } from './StopMap'
import { cityCenter, TURKEY } from './StopPicker'
import { leaveUnsaved, useLeaveWarning } from './useLeaveWarning'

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

const PAGE_SIZE = 50
type StopPage = { total: number; stops: AdminStop[] }
const blankStop: AdminStop = { id: '', name: '', code: null, latitude: null, longitude: null, edited: false }

export function StopsEditor({ api, feedId, onChanged, onUnauthorized }: EditorProps) {
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<StopPage | null>(null)
  const [selected, setSelected] = useState<AdminStop | null>(null)
  const [mapOpen, setMapOpen] = useState(false)
  const [reload, setReload] = useState(0)
  const [importing, setImporting] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    let current = true
    const timer = window.setTimeout(() => {
      api.stops(feedId, query.trim(), page).then((loaded) => {
        if (!current) return
        const last = Math.max(1, Math.ceil(loaded.total / PAGE_SIZE))
        if (page > last) setPage(last)
        else setResult(loaded)
        setError(null)
      }, (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setError(failure instanceof AdminError ? failure.message : t('The action could not be completed. Try again.'))
      })
    }, 250)
    return () => {
      current = false
      window.clearTimeout(timer)
    }
  }, [api, feedId, query, page, reload, onUnauthorized])

  function select(stop: AdminStop | null) {
    if (stop && stop.id === selected?.id) return
    void leaveUnsaved(confirm, () => {
      setSelected(stop)
      setMapOpen(false)
      setNotice(null)
    })
  }

  function changeList(text: string, next = 1) {
    void leaveUnsaved(confirm, () => {
      setSelected(null)
      setMapOpen(false)
      setQuery(text)
      setPage(next)
      setResult(null)
      setNotice(null)
      setError(null)
    })
  }

  function changed(text: string) {
    setNotice(text)
    onChanged()
    setReload((count) => count + 1)
  }

  const pages = result ? Math.max(1, Math.ceil(result.total / PAGE_SIZE)) : 1
  const located = useMemo(() => result?.stops.filter(validPosition) ?? [], [result])
  const list = (
    <>
      <RecordSearch label={t('Search stops')} value={query} onChange={changeList} />
      {error && <LoadError message={error} retry={() => { setError(null); setReload(count => count + 1) }} />}
      {!result && !error && <p role="status" className="record-empty">{t('Loading…')}</p>}
      {result && (
        <div className="record-count stop-count">
          <span role="status">{t('{total} stop|{total} stops', { total: result.total.toLocaleString(locale()) })}</span>
          {located.length > 0 && <button type="button" className="ghost" onClick={() => setMapOpen(true)}><Map size={16} aria-hidden="true" />{t('Show map')}</button>}
        </div>
      )}
      {result?.total === 0 && <p className="record-empty">{query ? t('No matching stops.') : t('No stops yet.')}</p>}
      <ul className="record-rows" key={page}>
        {result?.stops.map((stop) => (
          <li key={stop.id}>
            <button type="button" className="record-option stop-item" data-record={stop.id} aria-pressed={selected?.id === stop.id} onClick={() => select(stop)}>
              <MapPin size={17} aria-hidden="true" />
              <span className="record-text">
                <strong>{stop.name || t('Unnamed stop')}</strong>
                {stopNumber(stop) && <span className="muted">{stopNumber(stop)}</span>}
                {!validPosition(stop) && <span className="check-warning">{t('Missing location')}</span>}
              </span>
              {stop.edited && <span className="badge badge-edit">{t('Corrected')}</span>}
              <ChevronRight size={16} aria-hidden="true" />
            </button>
          </li>
        ))}
      </ul>
      {pages > 1 && (
        <div className="record-pages">
          <button type="button" className="ghost" aria-label={t('Previous')} disabled={page <= 1} onClick={() => changeList(query, page - 1)}><ChevronLeft size={18} aria-hidden="true" /></button>
          <span>{t('Page {page} of {pages}', { page, pages })}</span>
          <button type="button" className="ghost" aria-label={t('Next')} disabled={page >= pages} onClick={() => changeList(query, page + 1)}><ChevronRight size={18} aria-hidden="true" /></button>
        </div>
      )}
    </>
  )

  return (
    <section className="transit-screen stops-editor" aria-label={t('Stops')}>
      {dialog}
      <div className="transit-header">
        <h2>{t('Stops')}</h2>
        <div className="card-actions">
          <button type="button" className="secondary" onClick={() => setImporting(true)}><FileUp size={16} aria-hidden="true" />{t('Add from a file')}</button>
          <button type="button" className="primary" disabled={selected?.id === ''} onClick={() => select(blankStop)}><Plus size={16} aria-hidden="true" />{t('Add a new stop')}</button>
        </div>
      </div>
      {notice && <Feedback message={{ kind: 'ok', text: notice }} />}
      <TransitBrowser selected={selected ? selected.id || 'new' : mapOpen ? 'map' : null} list={list} back={t('Back to stops')} onBack={() => select(null)}>
        {selected ? (
          <StopForm
            key={selected.id}
            api={api}
            feedId={feedId}
            stop={selected}
            nearby={located[0]}
            onUnauthorized={onUnauthorized}
            onCancel={() => select(null)}
            onEdit={() => setNotice(null)}
            onSaved={(stop) => {
              setSelected(stop)
              changed(t('Saved. Riders will see it once published.'))
            }}
          />
        ) : result && (
          <div className="record-card stop-overview">
            <div className="stop-heading">
              <h3><Map size={18} aria-hidden="true" />{t('Stop map')}</h3>
              <span className="muted">{t('{count} on this page', { count: located.length })}</span>
            </div>
            {located.length ? (
              <StopsPreviewMap key={String(mapOpen)} stops={located} center={null} onSelect={(index) => select(located[index])} />
            ) : <p className="record-empty">{t('No locations to show on this page.')}</p>}
            <p className="muted">{t('Select a stop on the map or in the list. Stops with the same name often serve opposite directions.')}</p>
          </div>
        )}
      </TransitBrowser>
      {importing && <StopImportDialog api={api} feedId={feedId} onClose={() => setImporting(false)}
        onImported={(count) => {
          setImporting(false)
          changed(t('{count} stop added. Riders will see it once published.|{count} stops added. Riders will see them once published.', { count }))
        }} onUnauthorized={onUnauthorized} />}
    </section>
  )
}

type StopProps = Pick<EditorProps, 'api' | 'feedId' | 'onUnauthorized'> & {
  stop: AdminStop
  nearby?: AdminStop & { latitude: number; longitude: number }
  onCancel: () => void
  onEdit: () => void
  onSaved: (stop: AdminStop) => void
}

function StopForm({ stop, api, feedId, nearby, onSaved, onCancel, onEdit, onUnauthorized }: StopProps) {
  const initial = { name: stop.name, code: stop.code ?? '', latitude: String(stop.latitude ?? ''), longitude: String(stop.longitude ?? '') }
  const [draft, setDraft] = useState(initial)
  const { name, code, latitude, longitude } = draft
  const dirty = name !== initial.name || code !== initial.code || latitude !== initial.latitude || longitude !== initial.longitude
  const { message, busy, run } = useRunner(onUnauthorized)
  useLeaveWarning(dirty)
  const lat = latitude.trim() ? Number(latitude.replace(',', '.')) : NaN
  const lon = longitude.trim() ? Number(longitude.replace(',', '.')) : NaN
  const latitudeInput = useRef<HTMLInputElement>(null)
  const longitudeInput = useRef<HTMLInputElement>(null)
  const [center, setCenter] = useState<[number, number] | null>(() => nearby ? [nearby.longitude, nearby.latitude] : null)
  const located = validPosition(stop)

  useEffect(() => {
    if (!located && !center) void cityCenter(api).then(setCenter)
  }, [api, center, located])

  useEffect(() => {
    latitudeInput.current?.setCustomValidity(Math.abs(lat) <= 90 ? '' : t('Latitude must be a number between -90 and 90, for example 38.4237.'))
    longitudeInput.current?.setCustomValidity(Math.abs(lon) <= 180 ? '' : t('Longitude must be a number between -180 and 180, for example 27.1428.'))
  })

  function update(change: Partial<typeof draft>) {
    if (busy) return
    setDraft({ ...draft, ...change })
    onEdit()
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      const change = { name: name.trim(), code: code.trim(), latitude: lat, longitude: lon }
      let id = stop.id
      if (id) await api.saveStop(feedId, id, change)
      else id = (await api.addStop(feedId, change)).id
      setDraft({ ...change, latitude: String(lat), longitude: String(lon) })
      onSaved({ ...change, id, edited: true })
    })
  }

  return (
    <form className="record-card stop-form" onSubmit={submit}>
      <div className="stop-heading">
        <h3><MapPin size={17} aria-hidden="true" />{stop.id ? stop.name || t('Unnamed stop') : t('New stop')}</h3>
        {stop.id && !stop.id.startsWith('tl-') && <span className="muted">{t('Code {id}', { id: stop.id })}</span>}
      </div>
      <div className="form-row">
        <label className="field field-grow"><span>{t('Name')}</span><input value={name} required maxLength={200} onChange={(event) => update({ name: event.target.value })} /></label>
        <label className="field field-short"><span>{t('Sign no.')}</span><input value={code} maxLength={40} onChange={(event) => update({ code: event.target.value })} /></label>
      </div>
      {(center || located) && (
        <StopMap
          center={center ?? undefined}
          zoom={located ? 16 : center === TURKEY ? 5 : 12}
          latitude={lat}
          longitude={lon}
          onMove={(a, b) => update({ latitude: a.toFixed(6), longitude: b.toFixed(6) })}
        />
      )}
      <p className="muted">{t('To change the position, click the map, drag the marker or type the values.')}</p>
      <div className="form-row coordinates">
        <label className="field"><span>{t('Latitude')}</span><input ref={latitudeInput} inputMode="decimal" value={latitude} required onChange={(event) => update({ latitude: event.target.value })} /></label>
        <label className="field"><span>{t('Longitude')}</span><input ref={longitudeInput} inputMode="decimal" value={longitude} required onChange={(event) => update({ longitude: event.target.value })} /></label>
      </div>
      <Feedback message={message} />
      <div className="card-actions">
        <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t('Cancel')}</button>
        {dirty && <button type="button" className="ghost" disabled={busy} onClick={() => setDraft(initial)}><RotateCcw size={15} aria-hidden="true" />{t('Reset fields')}</button>}
        <button type="submit" className="primary" disabled={busy || !dirty || !name.trim()}><Save size={16} aria-hidden="true" />{busy ? t('Saving…') : t('Save to draft')}</button>
      </div>
    </form>
  )
}
