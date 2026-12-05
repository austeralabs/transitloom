// Transitloom Enterprise License: see the LICENSE file in this folder.
import { locale, t, msg } from '../../i18n'
import { dayLabel } from '../../format'
import { lineTitle } from '../LinesEditor'
import { useEffect, useState } from 'react'
import { AdminError, LicenseRequiredError, UnauthorizedError, type AdminApi, type HistoryEntry } from '../adminApi'
import { LicenseNotice } from '../LicenseScreen'

const ACTIONS: Record<string, string> = {
  add_stops: msg('Stop added'),
  import_stops: msg('Stops added from a file'),
  add_routes: msg('Line added'),
  add_calendar: msg('Calendar added'),
  add_trips: msg('Trip added'),
  edit_stops: msg('Stop corrected'),
  edit_routes: msg('Line corrected'),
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

const dateFormat = () => new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' })

/** A feed's changes, or without a feed the changes to accounts. */
// After one of these the feed has nothing waiting. Dropping the corrections is itself waiting: riders still see them until a publish.
const DRAFT_ENDS = ['published', 'rolled_back']
// Changes whose target is a calendar period or a line, named by its id in the data.
const NAMED_BY_PERIOD = ['add_calendar', 'edit_calendar']
const NAMED_BY_LINE = ['add_routes', 'edit_routes']

/** A feed's or the accounts' history, newest first. With `unpublished`, the changes since the last publish are marked as the draft. */
export function HistoryList({ api, feedId, unpublished = false, canOpenLicense = false, onUnauthorized }: { api: AdminApi; feedId?: string; unpublished?: boolean; canOpenLicense?: boolean; onUnauthorized: () => void }) {
  const [entries, setEntries] = useState<HistoryEntry[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [needsLicense, setNeedsLicense] = useState(false)
  const [names, setNames] = useState<{ periods: Map<string, string>; lines: Map<string, string> }>({ periods: new Map(), lines: new Map() })

  useEffect(() => {
    if (!feedId) return
    let current = true
    // Only for showing names: without them the history still reads, with the data's own ids.
    Promise.all([api.services(feedId), api.lines(feedId)]).then(
      ([services, lines]) => {
        if (current) setNames({ periods: new Map(services.map((service) => [service.id, dayLabel(service.days)])), lines: new Map(lines.map((line) => [line.id, lineTitle(line)])) })
      },
      () => {},
    )
    return () => {
      current = false
    }
  }, [api, feedId])

  useEffect(() => {
    let current = true
    ;(feedId ? api.history(feedId) : api.accountHistory()).then(
      (loaded) => {
        if (current) setEntries(loaded)
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else if (failure instanceof LicenseRequiredError) setNeedsLicense(true)
        else setError(failure instanceof AdminError ? failure.message : t('The history could not be read.'))
      },
    )
    return () => {
      current = false
    }
  }, [api, feedId, onUnauthorized])

  if (needsLicense) return <LicenseNotice canOpenLicense={canOpenLicense} />
  if (error) return <p role="alert" className="form-error">{error}</p>
  if (!entries) return <p role="status" className="muted">{t('Loading…')}</p>
  if (entries.length === 0) return <p className="muted">{t('No changes yet.')}</p>

  const targetName = (entry: HistoryEntry) =>
    // An import's target is how many stops it added; older entries carry their own text.
    (entry.action === 'import_stops' && /^\d+$/.test(entry.target!) && t('{count} stop|{count} stops', { count: entry.target! }))
    || (NAMED_BY_PERIOD.includes(entry.action) && names.periods.get(entry.target!))
    || (NAMED_BY_LINE.includes(entry.action) && names.lines.get(entry.target!))
    // Ids the panel made start with tl-; one that is no longer in the data was dropped with the corrections.
    || (names.periods.size > 0 && entry.target!.startsWith('tl-') && [...NAMED_BY_PERIOD, ...NAMED_BY_LINE].includes(entry.action) ? t('no longer in the data') : entry.target)

  const draftEnd = unpublished ? entries.findIndex((entry) => DRAFT_ENDS.includes(entry.action)) : 0
  const inDraft = (index: number) => draftEnd === -1 || index < draftEnd

  return (
    <>
    {unpublished && <p className="notice">{t('Marked changes are in the draft: saved, but riders do not see them yet. Publishing opens them to riders all together.')}</p>}
    <ol className="history">
      {entries.map((entry, index) => (
        <li key={index} className={`finding ${inDraft(index) ? 'history-draft' : ''}`}>
          <span className="finding-title">
            <strong>{t(ACTIONS[entry.action] ?? entry.action)}</strong>{entry.target ? ` (${targetName(entry)})` : ''}
            {inDraft(index) && <span className="badge badge-warning">{t('In draft')}</span>}
          </span>
          <span className="muted history-meta">{dateFormat().format(new Date(entry.at))} · {entry.user === 'command-line' ? t('Command line') : entry.user}</span>
          {entry.details && (
            <details>
              <summary>{t('Details')}</summary>
              <pre>{entry.details}</pre>
            </details>
          )}
        </li>
      ))}
    </ol>
    </>
  )
}
