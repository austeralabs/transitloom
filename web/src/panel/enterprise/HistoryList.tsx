// Transitloom Enterprise License: see the LICENSE file in this folder.
import { useEffect, useState } from 'react'
import { History, LockKeyhole, RefreshCw } from 'lucide-react'
import { t } from '../../i18n'
import { dayLabel } from '../../format'
import { lineTitle } from '../LinesEditor'
import { AdminError, LicenseRequiredError, UnauthorizedError, type AdminApi, type HistoryEntry } from '../adminApi'
import { LicenseNotice } from '../LicenseScreen'
import { HistoryBrowser } from './HistoryTimeline'
import { type HistoryNames } from './history'

type Props = { api: AdminApi; feedId?: string; unpublished?: boolean; canOpenLicense?: boolean; onUnauthorized: () => void }

export function HistoryList({ api, feedId, unpublished = false, canOpenLicense = false, onUnauthorized }: Props) {
  const [entries, setEntries] = useState<HistoryEntry[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [needsLicense, setNeedsLicense] = useState(false)
  const [names, setNames] = useState<HistoryNames>({})
  const [retry, setRetry] = useState(0)

  useEffect(() => {
    let current = true
    const load = feedId ? api.history(feedId) : api.accountHistory()
    load.then((loaded) => {
      if (!current) return
      setEntries(loaded)
      if (!feedId || !loaded.length) return
      // These lookups are optional. Keep the original identifiers if a source is unavailable.
      if (loaded.some(e => e.action === 'edit_calendar' || e.action === 'add_calendar')) {
        void api.services(feedId).then(services => {
          const periods = new Map(services.map(s => [s.id, dayLabel(s.days)]))
          if (current) setNames(previous => ({ ...previous, periods }))
        }, () => {})
      }
      if (loaded.some(e => e.action.includes('routes') || e.action.startsWith('line_'))) {
        void api.lines(feedId).then(lines => {
          const labels = new Map(lines.map(line => [line.id, lineTitle(line)]))
          if (current) setNames(previous => ({ ...previous, lines: labels }))
        }, () => {})
      }
    }, (failure) => {
      if (!current) return
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else if (failure instanceof LicenseRequiredError) setNeedsLicense(true)
      else setError(failure instanceof AdminError ? failure.message : t('The history could not be read.'))
    })
    return () => { current = false }
  }, [api, feedId, onUnauthorized, retry])

  return (
    <section className="transit-screen history-screen" aria-label={feedId ? t('History') : t('Account history')}>
      {feedId && <div className="transit-header"><h2>{t('History')}</h2></div>}
      {needsLicense ? (
        <div className="record-card history-empty">
          <LockKeyhole size={24} aria-hidden="true" />
          <h3>{t('Action history')}</h3>
          <p className="muted">{t('Changes are recorded. A license lets you review who made each change and when.')}</p>
          <LicenseNotice canOpenLicense={canOpenLicense} />
        </div>
      ) : error ? (
        <div className="record-card history-empty">
          <p role="alert" className="form-error">{error}</p>
          <button type="button" className="secondary" onClick={() => { setError(null); setRetry(retry + 1) }}><RefreshCw size={16} aria-hidden="true" />{t('Try again')}</button>
        </div>
      ) : !entries ? <p role="status" className="muted">{t('Loading…')}</p> : entries.length === 0 ? (
        <div className="record-card history-empty"><History size={24} aria-hidden="true" />{t('No changes yet.')}</div>
      ) : <HistoryBrowser entries={entries} names={names} unpublished={unpublished} accounts={!feedId} />}
    </section>
  )
}
