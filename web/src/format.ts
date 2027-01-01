import { locale, msg, t } from './i18n'

export function formatTime(iso: string, timeZone?: string) {
  return new Intl.DateTimeFormat(locale(), { hour: '2-digit', minute: '2-digit', timeZone }).format(new Date(iso))
}

export function formatDateTime(date: Date) {
  return new Intl.DateTimeFormat(locale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }).format(date)
}

export function formatDuration(seconds: number) {
  const minutes = Math.round(seconds / 60)
  if (minutes < 60) return t('{minutes} min', { minutes })
  const rest = minutes % 60
  return rest === 0 ? t('{hours} h', { hours: Math.floor(minutes / 60) }) : t('{hours} h {rest} min', { hours: Math.floor(minutes / 60), rest })
}

/** Whole minutes a live time is late (positive) or early (negative) against the scheduled one; 0 when under a minute apart. */
export function minutesLate(scheduled: string, live: string) {
  const seconds = (Date.parse(live) - Date.parse(scheduled)) / 1000
  return Math.abs(seconds) < 60 ? 0 : Math.sign(seconds) * Math.round(Math.abs(seconds) / 60)
}

export function formatDistance(meters: number) {
  return meters < 1000 ? `${meters} m` : `${(meters / 1000).toLocaleString(locale(), { maximumFractionDigits: 1 })} km`
}

export const modeLabels: Record<string, string> = {
  walk: msg('Walk'),
  bus: msg('Bus'),
  subway: msg('Metro'),
  tram: msg('Tram'),
  rail: msg('Rail'),
  ferry: msg('Ferry'),
  funicular: msg('Funicular'),
  aeriallift: msg('Aerial lift'),
  other: msg('Other'),
}

export const modeLabel = (mode: string) => t(modeLabels[mode] ?? mode)

export const modeColors: Record<string, string> = {
  walk: '#475569',
  bus: '#0E7490',
  subway: '#1D4ED8',
  tram: '#C2410C',
  rail: '#7C3AED',
  ferry: '#0369A1',
  funicular: '#9D174D',
  aeriallift: '#047857',
  other: '#334155',
}

/** Whole days from today to a date like 2026-11-30; negative once it has passed. */
export function daysUntil(date: string, today = new Date()) {
  const start = Date.UTC(today.getFullYear(), today.getMonth(), today.getDate())
  return Math.round((Date.parse(`${date}T00:00:00Z`) - start) / 86_400_000)
}

// `action` is the one thing to do next and the panel tab it is done on.
export type FeedHealth = { tone: 'ok' | 'warning' | 'bad' | 'idle'; label: string; hint: string; action?: { label: string; tab: 'lines' | 'dates' | 'status' } }

/** What a feed's state means for a person, in words and with what to do about it. */
export function feedHealth(feed: { status: string | null; serviceEnd: string | null; errors: number; unpublished?: boolean; rejectionCode?: string | null }, today = new Date()): FeedHealth {
  const end = feed.serviceEnd
  const days = end ? daysUntil(end, today) : null
  const endText = end ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(`${end}T00:00:00`)) : ''
  if (feed.status === null && feed.unpublished) return { tone: 'idle', label: t('Draft'), hint: t('Your changes are ready; they are checked when you publish.') }
  if (feed.status === null) return { tone: 'idle', label: t('Empty'), hint: t('No lines to publish yet.'), action: { label: t('Add the first line'), tab: 'lines' } }
  if (days !== null && days < 0 && feed.errors > 0) {
    return {
      tone: 'bad',
      label: t('Expired'),
      hint: t('Service ended on {endText}. Fix {errors} error and review the dates.|Service ended on {endText}. Fix {errors} errors and review the dates.', { endText, errors: feed.errors.toLocaleString(locale()) }),
      action: { label: t('See the problems'), tab: 'status' },
    }
  }
  if (days !== null && days < 0) return { tone: 'bad', label: t('Expired'), hint: t('Ended on {endText}. Ask the agency for a new file, or extend the dates if the times are unchanged.', { endText }), action: { label: t('Extend the dates'), tab: 'dates' } }
  if (feed.rejectionCode === 'validation_failed' && feed.errors === 0) {
    return { tone: 'bad', label: t('Has problems'), hint: t('Calendar blocks publishing'), action: { label: t('See the problems'), tab: 'status' } }
  }
  if (feed.status !== 'accepted') {
    return feed.errors > 0
      ? { tone: 'bad', label: t('Has problems'), hint: t('{errors} error must be fixed.|{errors} errors must be fixed.', { errors: feed.errors.toLocaleString(locale()) }), action: { label: t('See the problems'), tab: 'status' } }
      : { tone: 'bad', label: t('No file'), hint: t('The source could not be read. You can enter the lines by hand.'), action: { label: t('Enter the lines'), tab: 'lines' } }
  }
  if (days === null) return { tone: 'bad', label: t('Check calendar coverage'), hint: t('Calendar blocks publishing'), action: { label: t('Open calendar'), tab: 'dates' } }
  if (days <= 14) return { tone: 'warning', label: t('{days} day left|{days} days left', { days }), hint: t('Ends on {endText}.', { endText }), action: { label: t('Extend the dates'), tab: 'dates' } }
  return { tone: 'ok', label: t('Ready'), hint: t('Valid until {endText}.', { endText }) }
}

const DAY_NAMES = [msg('Monday'), msg('Tuesday'), msg('Wednesday'), msg('Thursday'), msg('Friday'), msg('Saturday'), msg('Sunday')]

/** "Hafta içi" instead of seven checkmarks; days[0] is Monday. */
export function dayLabel(days: boolean[]) {
  const key = days.map((day) => (day ? '1' : '0')).join('')
  if (key === '1111111') return t('Every day')
  if (key === '1111100') return t('Weekdays')
  if (key === '0000011') return t('Weekends')
  const names = DAY_NAMES.filter((_, index) => days[index]).map((name) => t(name))
  return names.length > 0 ? names.join(', ') : t('No days')
}

/** A timetable in words. Lone departures are gathered on one line, as they rarely mean much one by one. */
export function runLines(runs: { from: string; to: string; every: number | null }[]) {
  const lines: string[] = []
  let singles: string[] = []
  const flush = () => {
    if (singles.length > 0) lines.push(singles.join(', '))
    singles = []
  }
  for (const run of runs) {
    if (run.every === null) {
      singles.push(run.from)
    } else {
      flush()
      lines.push(t('{from} – {to}, every {every} minutes', { from: run.from, to: run.to, every: run.every }))
    }
  }
  flush()
  return lines
}

/** The second line of a search result, such as "Konak Mahallesi · Metro durağı". */
export function describePlace(place: { type: string; area: string | null; modes: string[]; code?: string; sign?: string }) {
  const kind =
    place.type === 'stop'
      ? place.modes.length > 0
        ? t('{modes} stop', { modes: place.modes.map(modeLabel).join(', ') })
        : t('Stop')
      : place.type === 'address'
        ? t('Address')
        : null
  return [place.code && t('Code {id}', { id: place.code }), place.sign && t('Sign no. {code}', { code: place.sign }), place.area, kind].filter(Boolean).join(' · ')
}

/** Whether a file fits an input's `accept` list of endings and media types. */
export function fileMatches(file: { name: string; type: string }, accept: string) {
  const name = file.name.toLocaleLowerCase('en')
  return accept.split(',').some((type) => (type.startsWith('.') ? name.endsWith(type) : file.type === type))
}

export function formatFileSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  const kilobytes = bytes / 1024
  const [size, unit] = kilobytes < 1024 ? [kilobytes, 'KB'] : [kilobytes / 1024, 'MB']
  return `${size.toLocaleString(locale(), { maximumFractionDigits: 1 })} ${unit}`
}

/** The value a datetime-local input expects, in the browser's own time zone. */
export function toLocalInput(date: Date) {
  const offset = date.getTimezoneOffset() * 60_000
  return new Date(date.getTime() - offset).toISOString().slice(0, 16)
}

/** Moves a GTFS time by some minutes, keeping it empty if it is empty or unreadable; null if it would fall before midnight. */
export function shiftTime(time: string, minutes: number): string | null {
  const match = /^(\d{1,3}):(\d{2}):(\d{2})$/.exec(time.trim())
  if (!match) return time
  const total = Number(match[1]) * 3600 + Number(match[2]) * 60 + Number(match[3]) + minutes * 60
  if (total < 0) return null
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${pad(Math.floor(total / 3600))}:${pad(Math.floor(total / 60) % 60)}:${pad(total % 60)}`
}

/** GTFS dates (20261231) to the value a date input expects (2026-12-31). */
export function toDateInput(gtfsDate: string) {
  return gtfsDate.length === 8 ? `${gtfsDate.slice(0, 4)}-${gtfsDate.slice(4, 6)}-${gtfsDate.slice(6)}` : ''
}

export function fromDateInput(value: string) {
  return value.replaceAll('-', '')
}

/** How many points lie farther from the center than a city's lines plausibly reach, as swapped latitude and longitude do. */
export function countFarFrom(center: [number, number], points: { latitude: number; longitude: number }[], kilometers = 150) {
  const toRadians = Math.PI / 180
  return points.filter((point) => {
    const north = (point.latitude - center[1]) * toRadians
    const east = (point.longitude - center[0]) * toRadians * Math.cos(center[1] * toRadians)
    return 6371 * Math.hypot(north, east) > kilometers
  }).length
}

/** Dates in a rejected feed can still be malformed. A missing date must never look valid. */
export function serviceDate(raw: string) {
  const iso = toDateInput(raw)
  const date = new Date(iso + 'T00:00:00Z')
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === iso ? iso : ''
}

export function serviceStatus(endDate: string, today = new Date()) {
  const end = serviceDate(endDate)
  if (!end) return 'unknown'
  const left = daysUntil(end, today)
  return left < 0 ? 'expired' : left <= 14 ? 'soon' : 'later'
}

/** Month shortcuts never roll a day like August 31 into March when targeting February. */
export function extendEnd(end: string, months: number, today = new Date()) {
  const localToday = toLocalInput(today).slice(0, 10)
  const base = new Date((end > localToday ? end : localToday) + 'T00:00:00Z')
  const last = new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth() + months + 1, 0))
  last.setUTCDate(Math.min(base.getUTCDate(), last.getUTCDate()))
  return last.toISOString().slice(0, 10)
}

export function validPosition<T extends { latitude: number | null; longitude: number | null }>(point: T): point is T & { latitude: number; longitude: number } {
  return point.latitude !== null && point.longitude !== null && Math.abs(point.latitude) <= 90 && Math.abs(point.longitude) <= 180
}
