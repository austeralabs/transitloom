// Transitloom Enterprise License: see the LICENSE file in this folder.
import { msg, t } from '../../i18n'
import type { HistoryEntry } from '../adminApi'

const ACTIONS: Record<string, string> = {
  add_stops: msg('Stop added'),
  import_stops: msg('Stops added from a file'),
  add_routes: msg('Line added'),
  add_calendar: msg('Calendar added'),
  add_trips: msg('Trip added'),
  edit_stops: msg('Stop corrected'),
  edit_routes: msg('Line corrected'),
  edit_calendar_dates: msg('Calendar exception saved'),
  remove_calendar_date: msg('Calendar exception removed'),
  recover_calendar: msg('Calendar restored from timetable'),
  edit_calendar: msg('Calendar corrected'),
  edit_stop_times: msg('Trip times corrected'),
  trip_removed: msg('Trip removed from publishing'),
  trip_restored: msg('Trip returned to publishing'),
  broken_trips_removed: msg('Broken trip records removed'),
  broken_trips_kept: msg('Broken trip records restored'),
  stop_times_repaired: msg('Automatic stop-time repair enabled'),
  stop_times_kept: msg('Automatic stop-time repair turned off'),
  realtime_set: msg('Live data address saved'),
  realtime_cleared: msg('Live data address removed'),
  service_alert_added: msg('Service alert published'),
  service_alert_removed: msg('Service alert removed'),
  vehicle_key_created: msg('Vehicle key created'),
  vehicle_source_saved: msg('Agency vehicle API saved'),
  vehicle_source_disabled: msg('Agency vehicle API disabled'),
  vehicle_source_deleted: msg('Agency vehicle API removed'),
  checked: msg('Corrections checked'),
  corrections_dropped: msg('Corrections deleted'),
  published: msg('Published'),
  publish_requested: msg('Publish approval requested'),
  publish_approved: msg('Publish request approved'),
  publish_rejected: msg('Publish request returned for changes'),
  rolled_back: msg('Returned to the previous version'),
  line_created: msg('New line added'),
  line_schedule_changed: msg('Line times changed'),
  line_stops_changed: msg('Line stops changed'),
  line_removed: msg('Line removed'),
  line_cars_changed: msg('Line’s car information changed'),
  line_approximate_changed: msg('Line’s timing information changed'),
  feed_started: msg('Data started from scratch'),
  feed_added: msg('Agency added'),
  timetable_imported: msg('Lines added from an Excel timetable'),
  shape_drawn: msg('Path fitted to the roads'),
  agency_changed: msg('Agency details changed'),
  domain_changed: msg('Domain changed'),
  user_created: msg('User added'),
  user_changed: msg('User’s role changed'),
  user_disabled: msg('Account closed'),
  user_enabled: msg('Account reopened'),
  user_password_reset: msg('Password reset'),
  password_changed: msg('Changed their own password'),
  certificate_uploaded: msg('Agency certificate uploaded'),
  certificate_replaced: msg('Agency certificate renewed'),
  certificate_removed: msg('Agency certificate removed'),
}

const LIVE = ['service_alert_added', 'service_alert_removed', 'vehicle_key_created', 'realtime_set', 'realtime_cleared',
  'vehicle_source_saved', 'vehicle_source_disabled', 'vehicle_source_deleted']
const PUBLICATION = ['published', 'rolled_back', 'publish_requested', 'publish_approved', 'publish_rejected']
const PERIODS = ['add_calendar', 'edit_calendar']
const LINES = ['add_routes', 'edit_routes', 'line_schedule_changed', 'line_stops_changed', 'line_cars_changed', 'line_approximate_changed', 'line_removed']

export type HistoryNames = { periods?: Map<string, string>; lines?: Map<string, string> }

function targetLabel({ action, target, details }: HistoryEntry, names: HistoryNames) {
  if (!target) return ''
  if (action === 'import_stops' && /^\d+$/.test(target)) return t('{count} stop|{count} stops', { count: target })
  if (details && (action === 'add_stops' || action === 'edit_stops')) {
    try {
      const name = JSON.parse(details)?.stop_name
      if (typeof name === 'string' && name) return target.startsWith('tl-') ? name : `${name} · ${target}`
    } catch {
      // Older events can contain plain text.
    }
  }
  const labels = PERIODS.includes(action) ? names.periods : LINES.includes(action) ? names.lines : undefined
  return labels?.get(target) ?? (labels && target.startsWith('tl-') ? t('no longer in the data') : target)
}

// Resolve the draft boundary on the original newest-first list, before searching or filtering.
// Alerts and keys take effect immediately. A GTFS-RT address waits for publication.
export function historyRows(entries: HistoryEntry[], unpublished: boolean, names: HistoryNames = {}) {
  let pending = unpublished
  return entries.map((entry, index) => {
    const { action } = entry
    if (action === 'published' || action === 'rolled_back') pending = false
    const category = LIVE.includes(action) ? 'live' : PUBLICATION.includes(action) ? 'publication' : 'other'
    const draft = pending && (category === 'live' ? action === 'realtime_set' || action === 'realtime_cleared'
      : category === 'other' && Object.hasOwn(ACTIONS, action) && !['checked', 'feed_added'].includes(action))
    const title = Object.hasOwn(ACTIONS, action) ? t(ACTIONS[action]) : action
    const user = entry.user === 'command-line' ? t('Command line') : entry.user
    return { ...entry, user, title, label: targetLabel(entry, names), draft, category, index }
  })
}

export type HistoryRow = ReturnType<typeof historyRows>[number]
