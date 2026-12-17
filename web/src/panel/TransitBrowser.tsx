import { ArrowLeft, ChevronRight, Clock3, ListFilter, Route, Search } from 'lucide-react'
import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { locale, t } from '../i18n'
import { modeColors } from '../format'
import { ModeIcon } from '../ModeIcon'
import type { AdminLine, AdminTrip } from './adminApi'

const MODES: Record<string, string> = { '0': 'tram', '1': 'subway', '2': 'rail', '3': 'bus', '4': 'ferry', '5': 'funicular', '6': 'aeriallift', '7': 'funicular', '11': 'bus' }

export function LineBadge({ line }: { line: AdminLine }) {
  const mode = MODES[line.type] ?? 'other'
  return (
    <span className="line-chip" style={{ background: modeColors[mode] }}>
      <ModeIcon mode={mode} size={15} />{line.shortName}
    </span>
  )
}

export function RecordSearch({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  return (
    <label className="field record-search">
      <Search size={17} aria-hidden="true" />
      <input type="search" aria-label={label} placeholder={label} value={value} onChange={(event) => onChange(event.target.value)} />
    </label>
  )
}

type BrowserProps = {
  selected: string | null
  back: string
  onBack: () => void
  list: ReactNode
  children: ReactNode
}

/** Keep the list mounted so returning from a narrow detail view restores the query and scroll position. */
export function TransitBrowser({ selected, back, onBack, list, children }: BrowserProps) {
  const root = useRef<HTMLDivElement>(null)
  const backButton = useRef<HTMLButtonElement>(null)
  const previous = useRef<string | null>(null)

  useLayoutEffect(() => {
    const old = previous.current
    previous.current = selected
    const container = root.current
    if (!container || (!selected && !old)) return
    if (selected && backButton.current?.offsetWidth) {
      backButton.current.focus({ preventScroll: true })
      container.scrollIntoView({ block: 'start' })
    } else if (!selected && !(document.activeElement instanceof HTMLInputElement)) {
      const row = Array.from(container.querySelectorAll<HTMLButtonElement>('[data-record]')).find((item) => item.dataset.record === old)
      const target = row ?? container.querySelector<HTMLElement>('.record-list input[type="search"]')
      target?.focus({ preventScroll: true })
      target?.scrollIntoView({ block: 'nearest' })
    } else if (selected) {
      const row = container.querySelector<HTMLButtonElement>('.record-option[aria-pressed=true]')
      if (row) {
        const list = row.closest('.record-rows')
        if (!list) return
        const offset = row.getBoundingClientRect().top - list.getBoundingClientRect().top
        if (offset < 0 || offset + row.offsetHeight > list.clientHeight) list.scrollTop += offset
      }
      if (container.getBoundingClientRect().top < 56) container.scrollIntoView({ block: 'start' })
    }
  }, [selected])

  return (
    <div className={`record-browser ${selected ? 'has-selection' : ''}`} ref={root}>
      <div className="record-list">{list}</div>
      <div className="record-detail">
        {selected && <button type="button" ref={backButton} className="ghost record-back" onClick={onBack}><ArrowLeft size={16} aria-hidden="true" />{back}</button>}
        {children}
      </div>
    </div>
  )
}

export function LineSummary({ lines, onSelect }: { lines: AdminLine[]; onSelect: (id: string) => void }) {
  const total = lines.reduce((sum, line) => sum + line.tripCount, 0)
  const ranked = lines.filter((line) => line.tripCount > 0).sort((a, b) => b.tripCount - a.tripCount).slice(0, 5)
  return (
    <section className="line-summary record-card">
      <h3>{t('Line overview')}</h3>
      <dl className="overview-metrics">
        <div><dt><Route size={16} aria-hidden="true" />{t('Lines')}</dt><dd>{lines.length.toLocaleString(locale())}</dd></div>
        <div><dt><Clock3 size={16} aria-hidden="true" />{t('Trips')}</dt><dd>{total.toLocaleString(locale())}</dd></div>
      </dl>
      {ranked.length > 0 && <>
        <h4>{t('Lines with the most trips')}</h4>
        <ol>
          {ranked.map((line) => (
            <li key={line.id}>
              <button type="button" onClick={() => onSelect(line.id)}>
                <LineBadge line={line} />
                <span>{line.longName || line.shortName || t('Unnamed line')}</span>
                <strong>{t('{v0} trip|{v0} trips', { v0: line.tripCount.toLocaleString(locale()) })}</strong>
                <span className="volume" aria-hidden="true"><span style={{ width: `${line.tripCount / ranked[0].tripCount * 100}%` }} /></span>
              </button>
            </li>
          ))}
        </ol>
      </>}
      {lines.length > 0 && <p className="muted">{t('Choose a line from the list to see or change it.')}</p>}
    </section>
  )
}

export function TripItem({ trip, selected, onSelect }: { trip: AdminTrip; selected: boolean; onSelect: () => void }) {
  return (
    <button type="button" className="record-option trip-option" data-record={trip.id} aria-pressed={selected} onClick={onSelect}>
      <span className="record-text">
        <strong className="trip-time">{trip.firstDeparture ?? t('No times')}{trip.lastArrival && ` – ${trip.lastArrival}`}</strong>
        <span>{trip.routeName || t('Unnamed line')}{trip.headsign && ` → ${trip.headsign}`}</span>
        <span className="muted">{t('{v1}{stopCount} stops · Code {id}', { v1: '', stopCount: trip.stopCount, id: trip.id })}</span>
        {trip.problemCount > 0 && <span className="time-note"><ListFilter size={14} aria-hidden="true" />{t('{problemCount} problem time|{problemCount} problem times', { problemCount: trip.problemCount })}</span>}
        {trip.edited && <span className="check-ok">{t('Corrected')}</span>}
        {trip.removed && <span className="check-warning">{t('Will leave publishing')}</span>}
      </span>
      <ChevronRight size={16} aria-hidden="true" />
    </button>
  )
}
