import { t, msg } from '../i18n'
import { ArrowLeft, Plus, X } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { fromDateInput, toLocalInput } from '../format'
import { AdminError, UnauthorizedError, type AdminApi, type TimeBand } from './adminApi'
import { StopPicker, type PickedStop } from './StopPicker'
import { useConfirm } from './Dialog'
import { leaveUnsaved, useLeaveWarning } from './useLeaveWarning'

export const ROUTE_TYPES = [
  { value: 3, label: msg('Bus') },
  { value: 1, label: msg('Metro') },
  { value: 0, label: msg('Tram') },
  { value: 2, label: msg('Rail') },
  { value: 4, label: msg('Ferry') },
  { value: 7, label: msg('Funicular') },
  { value: 6, label: msg('Aerial lift') },
  { value: 12, label: msg('Monorail') },
]

const DAY_LABELS = [msg('Mon'), msg('Tue'), msg('Wed'), msg('Thu'), msg('Fri'), msg('Sat'), msg('Sun')]
const WEEKDAYS = [true, true, true, true, true, false, false]
// Hours may pass 24 for trips after midnight, as in 25:10.
const CLOCK = '\\d{1,2}:[0-5]\\d'
export const NO_DAYS = [false, false, false, false, false, false, false]

export type BandDraft = { from: string; to: string; every: string }
export type ScheduleDraft = { key: number; days: boolean[]; start: string; end: string; bands: BandDraft[] }

export const toBands = (bands: BandDraft[]): TimeBand[] =>
  bands.map((band) => ({ from: band.from.trim(), to: band.to.trim() || band.from.trim(), every: band.every.trim() ? Number(band.every) : null }))

export function newDraft(key: number, days = WEEKDAYS): ScheduleDraft {
  const today = new Date()
  const until = new Date(today)
  until.setMonth(until.getMonth() + 6)
  return { key, days, start: toLocalInput(today).slice(0, 10), end: toLocalInput(until).slice(0, 10), bands: [{ from: '06:00', to: '23:00', every: '15' }] }
}

/** Which days other groups already run on in dates that meet this group's, so no day is timetabled twice. */
export function takenDays(draft: { start: string; end: string }, others: { days: boolean[] | null; start: string; end: string }[]) {
  return [0, 1, 2, 3, 4, 5, 6].map((day) => others.some((other) => other.days?.[day] && other.start <= draft.end && draft.start <= other.end))
}

/** Day choices and date range for one group of days. The browser holds the form back until a day is chosen and the dates are in order. */
export function DayFields({ draft, taken = [], hideDays = false, onChange }: { draft: ScheduleDraft; taken?: boolean[]; hideDays?: boolean; onChange: (draft: ScheduleDraft) => void }) {
  const first = useRef<HTMLInputElement>(null)
  const end = useRef<HTMLInputElement>(null)
  const chosen = draft.days.some((day, index) => day && !taken[index])
  const firstFree = draft.days.findIndex((_, index) => !taken[index])

  useEffect(() => {
    first.current?.setCustomValidity(chosen || hideDays ? '' : t('Choose at least one day.'))
    end.current?.setCustomValidity(draft.end && draft.start && draft.end < draft.start ? t('The end date cannot be before the start date.') : '')
  })

  return (
    <>
      {!hideDays && <fieldset className="days">
        <legend>{t('Days')}</legend>
        {DAY_LABELS.map((label, index) => (
          <label key={label} className="day" title={taken[index] ? t('This day is already in another group for the same dates.') : undefined}>
            <input ref={index === firstFree ? first : undefined} type="checkbox" checked={draft.days[index] && !taken[index]} disabled={taken[index]} onChange={(event) => onChange({ ...draft, days: draft.days.map((value, i) => (i === index ? event.target.checked : value)) })} />
            {t(label)}
          </label>
        ))}
      </fieldset>}
      {taken.some(Boolean) && <p className="muted">{t('Faded days are already in another group for the same dates; a day cannot be chosen twice.')}</p>}
      <div className="form-row">
        <label className="field"><span>{t('Start date')}</span><input type="date" value={draft.start} required onChange={(event) => onChange({ ...draft, start: event.target.value })} /></label>
        <label className="field"><span>{t('End date')}</span><input ref={end} type="date" value={draft.end} min={draft.start || undefined} required onChange={(event) => onChange({ ...draft, end: event.target.value })} /></label>
      </div>
    </>
  )
}

/** Time ranges with a frequency. A range with no frequency is one departure. */
export function BandFields({ bands, onChange }: { bands: BandDraft[]; onChange: (bands: BandDraft[]) => void }) {
  const update = (index: number, change: Partial<BandDraft>) => onChange(bands.map((band, i) => (i === index ? { ...band, ...change } : band)))
  return (
    <div className="bands">
      {bands.map((band, index) => (
        <div key={index} className="band">
          <label className="field"><span>{t('First trip')}</span><input value={band.from} placeholder="06:00" required pattern={CLOCK} title={t('Write the time as HH:MM, for example 06:30.')} onChange={(event) => update(index, { from: event.target.value })} /></label>
          <label className="field"><span>{t('Last trip')}</span><input value={band.to} placeholder="23:00" pattern={CLOCK} title={t('Write the time as HH:MM, for example 23:00.')} onChange={(event) => update(index, { to: event.target.value })} /></label>
          <label className="field"><span>{t('Every how many minutes')}</span><input type="number" value={band.every} min={1} max={720} step={1} placeholder={t('Single trip')} onChange={(event) => update(index, { every: event.target.value })} /></label>
          <button type="button" className="icon-button" aria-label={t('Remove time range {v0}', { v0: index + 1 })} onClick={() => onChange(bands.filter((_, i) => i !== index))}><X size={16} aria-hidden="true" /></button>
        </div>
      ))}
      <div><button type="button" className="secondary" onClick={() => onChange([...bands, { from: '', to: '', every: '' }])}><Plus size={16} aria-hidden="true" />{t('Add a time range')}</button></div>
    </div>
  )
}

type Props = { api: AdminApi; feedId: string; onCancel: () => void; onCreated: (id: string) => void; onUnauthorized: () => void }

/** A new line in four questions; the trips behind it are made by the server. */
export function LineForm({ api, feedId, onCancel, onCreated, onUnauthorized }: Props) {
  const [shortName, setShortName] = useState('')
  const [longName, setLongName] = useState('')
  const [type, setType] = useState(3)
  const [stops, setStops] = useState<PickedStop[]>([])
  const [minutes, setMinutes] = useState('30')
  const [bothDirections, setBothDirections] = useState(true)
  const [ring, setRing] = useState(false)
  const [carriesCars, setCarriesCars] = useState(false)
  const [approximate, setApproximate] = useState(false)
  const [schedules, setSchedules] = useState<ScheduleDraft[]>(() => [newDraft(0)])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const { confirm, dialog } = useConfirm()
  const [initialSchedules] = useState(schedules)
  useLeaveWarning(!busy && (shortName !== '' || longName !== '' || stops.length > 0 || type !== 3 ||
    minutes !== '30' || !bothDirections || ring || carriesCars || approximate || schedules !== initialSchedules))
  const cancel = () => void leaveUnsaved(confirm, onCancel)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const { id } = await api.addLine(feedId, {
        shortName,
        longName,
        type,
        stopIds: stops.map((stop) => stop.id),
        minutes: Number(minutes),
        bothDirections: bothDirections && !ring,
        ring,
        carriesCars: carriesCars && type === 4,
        approximate,
        schedules: schedules.map((draft) => ({ days: draft.days, startDate: fromDateInput(draft.start), endDate: fromDateInput(draft.end), bands: toBands(draft.bands) })),
      })
      onCreated(id)
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failure instanceof AdminError ? failure.message : t('The line could not be added. Try again.'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="line-form transit-screen" onSubmit={submit}>
      {dialog}
      <div className="transit-header">
        <h2>{t('Add a new line')}</h2>
        <button type="button" className="secondary" disabled={busy} onClick={cancel}><ArrowLeft size={16} aria-hidden="true" />{t('Back to lines')}</button>
      </div>
      <section className="editor-card">
        <h3><span className="step-number">1</span>{t('Line name')}</h3>
        <div className="form-row">
          <label className="field field-short"><span>{t('Number')}</span><input value={shortName} maxLength={200} onChange={(event) => setShortName(event.target.value)} /></label>
          <label className="field field-grow"><span>{t('Name')}</span><input value={longName} maxLength={200} placeholder={t('Konak – Bornova')} onChange={(event) => setLongName(event.target.value)} /></label>
          <label className="field field-short"><span>{t('Type')}</span>
            <select value={type} onChange={(event) => setType(Number(event.target.value))}>
              {ROUTE_TYPES.map((item) => <option key={item.value} value={item.value}>{t(item.label)}</option>)}
            </select>
          </label>
        </div>
        {type === 4 && <label className="check-row"><input type="checkbox" checked={carriesCars} onChange={(event) => setCarriesCars(event.target.checked)} /><span>{t('Car ferry: also takes cars')}</span></label>}
        <label className="check-row"><input type="checkbox" checked={approximate} onChange={(event) => setApproximate(event.target.checked)} /><span>{t('Approximate times: no fixed timetable, like a minibus; a frequency is enough')}</span></label>
      </section>

      <section className="editor-card">
        <h3><span className="step-number">2</span>{t('Stops')}</h3>
        <label className="check-row"><input type="checkbox" checked={ring} onChange={(event) => setRing(event.target.checked)} /><span>{t('Circular line: returns to the first stop after the last, runs in one direction')}</span></label>
        <StopPicker api={api} feedId={feedId} stops={stops} closed={ring} onChange={setStops} onUnauthorized={onUnauthorized} />
      </section>

      <section className="editor-card">
        <h3><span className="step-number">3</span>{t('Duration')}</h3>
        <div className="form-row form-row-end">
          <label className="field field-short"><span>{ring ? t('Minutes for one round') : t('Minutes end to end')}</span><input type="number" value={minutes} min={1} max={600} step={1} required onChange={(event) => setMinutes(event.target.value)} /></label>
          {!ring && <label className="check-row"><input type="checkbox" checked={bothDirections} onChange={(event) => setBothDirections(event.target.checked)} /><span>{t('Add the return direction (same stops, reverse order)')}</span></label>}
        </div>
        <p className="muted">{t('Times at intermediate stops are calculated from distance. You can change them one by one later.')}</p>
      </section>

      <section className="editor-card">
        <h3><span className="step-number">4</span>{t('Days and times')}</h3>
        {schedules.map((draft) => (
          <div key={draft.key} className="schedule-draft">
            <DayFields draft={draft} taken={takenDays(draft, schedules.filter((item) => item.key !== draft.key))} onChange={(changed) => setSchedules(schedules.map((item) => (item.key === draft.key ? changed : item)))} />
            <BandFields bands={draft.bands} onChange={(bands) => setSchedules(schedules.map((item) => (item.key === draft.key ? { ...item, bands } : item)))} />
            {schedules.length > 1 && <div><button type="button" className="secondary danger" onClick={() => setSchedules(schedules.filter((item) => item.key !== draft.key))}>{t('Remove these days')}</button></div>}
          </div>
        ))}
        <div><button type="button" className="secondary" onClick={() => setSchedules([...schedules, newDraft(Math.max(...schedules.map((item) => item.key)) + 1, NO_DAYS)])}><Plus size={16} aria-hidden="true" />{t('Add other days')}</button></div>
      </section>

      {error && <p role="alert" className="form-error">{error}</p>}
      <div className="card-actions">
        <button type="submit" className="primary" disabled={busy}>{busy ? t('Saving…') : t('Save the line')}</button>
        <button type="button" className="secondary" disabled={busy} onClick={cancel}>{t('Cancel')}</button>
      </div>
    </form>
  )
}
