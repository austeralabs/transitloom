import { useEffect, useState } from 'react'
import { Check, Download, MapPin } from 'lucide-react'
import { fromDateInput } from '../format'
import { serverText, t } from '../i18n'
import type { AdminApi, PlacedStop, TimetableFile, TimetableImportResult } from './adminApi'
import { Modal } from './Dialog'
import { Feedback, readText, useRunner } from './FeedEditors'
import { FileField } from './FileField'
import { DayFields, newDraft, ROUTE_TYPES } from './LineForm'
import { StopMap } from './StopMap'
import { cityCenter } from './StopPicker'

type Props = { api: AdminApi; feedId: string; onClose: () => void; onImported: () => void; onUnauthorized: () => void }
type Pin = { latitude: number; longitude: number; zoom: number; exact: boolean }

async function readFile(file: File): Promise<TimetableFile> {
  if (!file.name.toLowerCase().endsWith('.xlsx')) return { csv: await readText(file) }
  let binary = ''
  for (const byte of new Uint8Array(await file.arrayBuffer())) binary += String.fromCharCode(byte)
  return { workbook: btoa(binary) }
}

/** One stop at a time: the map opens where the name was found, or on the city, and the person confirms the spot. */
function MissingStops({ api, feedId, names, placed, onPlace }: { api: AdminApi; feedId: string; names: string[]; placed: PlacedStop[]; onPlace: (stop: PlacedStop) => void }) {
  const [active, setActive] = useState<string | null>(null)
  const [pin, setPin] = useState<Pin | null>(null)
  const done = (name: string) => placed.some((stop) => stop.name === name)
  const next = names.find((name) => !done(name) && name !== active) ?? null

  async function open(name: string | null) {
    setActive(name)
    setPin(null)
    if (!name) return
    const suggestion = await api.suggestPlace(feedId, name).catch(() => undefined)
    if (suggestion) {
      setPin({ ...suggestion, zoom: suggestion.exact ? 16 : 12 })
      return
    }
    const [longitude, latitude] = await cityCenter(api)
    setPin({ latitude, longitude, zoom: 12, exact: false })
  }

  useEffect(() => {
    void open(names[0] ?? null)
    // Opens the first stop once, when the file is read.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [names])

  return (
    <div className="import-preview">
      <p><strong>{t('{done} of {all} new stops placed', { done: placed.length, all: names.length })}</strong></p>
      <p className="muted">{t('These stops are not in the panel yet. Show where each one is on the map.')}</p>
      <ul className="stop-list missing-stops">
        {names.map((name) => (
          <li key={name}><button type="button" className={`stop-option ${name === active ? 'selected' : ''}`} aria-pressed={name === active} onClick={() => void open(name)}><span>{done(name) ? <Check size={16} aria-label={t('Placed')} /> : <MapPin size={16} aria-hidden="true" />} {name}</span></button></li>
        ))}
      </ul>
      {active && !pin && <p role="status" className="muted">{t('Looking up the location…')}</p>}
      {active && pin && (
        <>
          <p className="muted">{pin.exact ? t('Suggested location for {name}. Move the pin if it is wrong.', { name: active }) : t('{name} was not found. Click its place on the map.', { name: active })}</p>
          <StopMap key={active} latitude={pin.latitude} longitude={pin.longitude} zoom={pin.zoom} onMove={(latitude, longitude) => setPin({ ...pin, latitude, longitude })} />
          <div><button type="button" className="secondary" onClick={() => { onPlace({ name: active, latitude: pin.latitude, longitude: pin.longitude }); void open(next) }}>{t('Confirm location')}</button></div>
        </>
      )}
    </div>
  )
}

export function TimetableImportDialog({ api, feedId, onClose, onImported, onUnauthorized }: Props) {
  const [draft, setDraft] = useState(() => newDraft(0))
  const [type, setType] = useState(3)
  const [file, setFile] = useState<TimetableFile | null>(null)
  const [preview, setPreview] = useState<TimetableImportResult | null>(null)
  const [placed, setPlaced] = useState<PlacedStop[]>([])
  const { message, busy, run } = useRunner(onUnauthorized)
  const isWorkbook = file !== null && 'workbook' in file
  const request = { days: draft.days, startDate: fromDateInput(draft.start), endDate: fromDateInput(draft.end), type, newStops: placed }
  const ready = preview !== null && preview.lines.length > 0 && preview.problems.length === 0 && preview.missingStops.every((name) => placed.some((stop) => stop.name === name))
  const trips = preview?.lines.reduce((sum, line) => sum + line.trips, 0) ?? 0

  function choose(chosen: File | null) {
    setFile(null)
    setPreview(null)
    setPlaced([])
    if (!chosen) return
    void run(async () => {
      const read = await readFile(chosen)
      setPreview(await api.importTimetable(feedId, read, { ...request, newStops: [] }, false))
      setFile(read)
    })
  }

  function apply() {
    if (file !== null) {
      void run(async () => {
        await api.importTimetable(feedId, file, request, true)
        onImported()
      })
    }
  }

  return (
    <Modal title={t('Add lines from an Excel timetable')} wide={preview !== null} onClose={onClose}>
      <p className="muted">{t('Download the template, paste your timetable and upload it. Each sheet is a group of days (Weekdays, Saturday, Sunday); each row is a stop, and each time column is a trip.')}</p>
      <p><a className="link-button" href="/timetable-template.xlsx" download><Download size={16} aria-hidden="true" /> {t('Download the Excel template')}</a></p>
      <label className="field">
        <span>{t('Transit type')}</span>
        <select value={type} onChange={(event) => setType(Number(event.target.value))}>{ROUTE_TYPES.map((item) => <option key={item.value} value={item.value}>{t(item.label)}</option>)}</select>
      </label>
      <DayFields draft={draft} hideDays={isWorkbook} onChange={setDraft} />
      <FileField label={t('Excel or CSV file')} accept=".xlsx,.csv,text/csv" onChoose={choose} />
      <Feedback message={message} />
      {preview && (
        <div role="status" className="import-preview">
          <p><strong>{t('{lines} directions, {trips} trips', { lines: preview.lines.length, trips })}</strong></p>
          <ul>{preview.lines.map((line) => <li key={`${line.sheet}|${line.name}|${line.direction}`}>{[line.sheet, line.name, line.direction].filter(Boolean).join(' · ')}: {t('{stops} stops, {trips} trips', { stops: line.stops, trips: line.trips })}</li>)}</ul>
          {preview.problems.length > 0 && (
            <>
              <p className="form-error">{t('The file has problems. Fix them and choose it again:')}</p>
              <ul className="import-problems">
                {preview.problems.map((problem, index) => <li key={index}>{problem.sheet ? `${problem.sheet} · ` : ''}{problem.line > 0 ? t('Row {line}: {message}', { line: problem.line, message: serverText(problem.message) }) : serverText(problem.message)}</li>)}
              </ul>
            </>
          )}
        </div>
      )}
      {preview && preview.problems.length === 0 && preview.missingStops.length > 0 && <MissingStops api={api} feedId={feedId} names={preview.missingStops} placed={placed} onPlace={(stop) => setPlaced((list) => [...list.filter((item) => item.name !== stop.name), stop])} />}
      <div className="modal-actions">
        <button type="button" className="secondary" onClick={onClose}>{t('Cancel')}</button>
        <button type="button" className="primary" disabled={busy || !ready} onClick={apply}>{t('Add the lines')}</button>
      </div>
    </Modal>
  )
}
