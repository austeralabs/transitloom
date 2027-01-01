// Transitloom Enterprise License: see the LICENSE file in this folder.
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import type { HistoryEntry } from '../adminApi'
import { HistoryTimeline } from './HistoryTimeline'
import { historyRows } from './history'

const events = (...actions: string[]): HistoryEntry[] => actions.map((action, i) => ({
  action, user: 'tester@example.test', target: 'M1', at: '2026-11-10T12:00:00Z', details: i ? null : '{"stop_name":"Gar"}',
}))

it('marks draft edits before filtering without including live actions and checks', () => {
  const list = events('service_alert_added', 'edit_stops', 'vehicle_key_created', 'checked', 'publish_requested', 'service_alert_removed', 'published', 'edit_stops')
  const rows = historyRows(list, true)
  expect(rows.filter(row => row.draft).map(row => row.index)).toEqual([1])
  expect(rows.filter(row => row.category === 'live')).toHaveLength(3)
  expect(historyRows(list, false).some(row => row.draft)).toBe(false)
})

it('handles rollbacks, new feeds, and calendar exceptions', () => {
  const entries = events('edit_calendar_dates', 'remove_calendar_date', 'rolled_back', 'edit_routes')
  expect(historyRows(entries, true).map(row => row.draft)).toEqual([true, true, false, false])
  expect(historyRows(events('edit_routes', 'feed_added'), true)[0].draft).toBe(true)
})

it('treats vehicle API changes as immediate live data events', () => {
  const rows = historyRows(events('vehicle_source_saved', 'vehicle_source_disabled', 'vehicle_source_deleted'), true)
  expect(rows.every(row => row.category === 'live' && !row.draft && row.title !== row.action)).toBe(true)
})

it('groups events by local day with details and falls back to unknown action names', () => {
  const rows = historyRows(events('add_stops', 'future_event'), true)
  const html = renderToStaticMarkup(<HistoryTimeline rows={rows} />)
  expect(html.match(/class="history-day"/g)).toHaveLength(1)
  for (const part of ['Gar', 'tester@example.test', 'future_event', 'Stop added', 'M1', 'In draft']) expect(html).toContain(part)
})

it('makes saved stop names searchable and keeps the ID when old details cannot be parsed', () => {
  const [entry] = events('add_stops')
  const [saved, old] = historyRows([entry, { ...entry, details: 'legacy text' }], true)
  expect(saved.label).toBe('Gar · M1')
  expect(old.label).toBe('M1')
})

it('identifies timetable recovery as a draft with a named editor and source', () => {
  const [entry] = events('recover_calendar')
  const rows = historyRows([{ ...entry, details: '{"reference":"Schedule 22"}' }], true)
  const html = renderToStaticMarkup(<HistoryTimeline rows={rows} />)
  for (const part of ['Schedule 22', entry.user, 'Calendar restored from timetable', 'In draft']) expect(html).toContain(part)
})
