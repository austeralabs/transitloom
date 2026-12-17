// Transitloom Enterprise License: see the LICENSE file in this folder.
import { Fragment, useState } from 'react'
import { CalendarDays, CheckCheck, ChevronDown, FilePenLine, History, Radio, UserRound } from 'lucide-react'
import { locale, t } from '../../i18n'
import { RecordSearch } from '../TransitBrowser'
import { historyRows, type HistoryNames, type HistoryRow } from './history'
import type { HistoryEntry } from '../adminApi'

function formatDetails(text: string) {
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

export function HistoryTimeline({ rows, accounts }: { rows: HistoryRow[]; accounts?: boolean }) {
  const day = new Intl.DateTimeFormat(locale(), { dateStyle: 'long' })
  const time = new Intl.DateTimeFormat(locale(), { timeStyle: 'short' })
  return (
    <ol className="record-card history-list">
      {rows.map((row, index) => {
        const at = new Date(row.at)
        const date = day.format(at)
        const Icon = accounts ? UserRound : row.category === 'live' ? Radio : row.category === 'publication' ? History :
          row.action === 'checked' ? CheckCheck : FilePenLine
        return (
          <Fragment key={row.index}>
            {(index === 0 || day.format(new Date(rows[index - 1].at)) !== date) && (
              <li className="history-day"><CalendarDays size={15} aria-hidden="true" />{date}</li>
            )}
            <li className="history-event">
              <time dateTime={row.at}>{time.format(at)}</time>
              <span className={`history-icon ${row.category}`}><Icon aria-hidden="true" size={16} /></span>
              <div className="history-copy">
                <div>
                  <strong>{row.title}</strong>
                  {row.draft && <span className="badge badge-warning">{t('In draft')}</span>}
                </div>
                {row.label && <span>{row.label}</span>}
                {row.details && <details>
                  <summary><ChevronDown size={14} aria-hidden="true" />{t('Details')}</summary>
                  <pre className="code-sample">{formatDetails(row.details)}</pre>
                </details>}
              </div>
              <span className="history-user">{row.user}</span>
            </li>
          </Fragment>
        )
      })}
    </ol>
  )
}

type Props = { entries: HistoryEntry[]; names: HistoryNames; unpublished: boolean; accounts: boolean }

export function HistoryBrowser({ entries, names, unpublished, accounts }: Props) {
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')
  const rows = historyRows(entries, unpublished, names)
  const search = query.trim().toLocaleLowerCase(locale())
  const visible = rows.filter(row => {
    if (filter === 'draft' ? !row.draft : filter !== 'all' && row.category !== filter) return false
    return !search || [row.title, row.user, row.label, row.target].some(value => value?.toLocaleLowerCase(locale()).includes(search))
  })
  const filters = [
    { id: 'all', label: t('All activity') },
    { id: 'draft', label: t('In draft') },
    { id: 'live', label: t('Live data') },
    { id: 'publication', label: t('Publishing') },
  ]
  return (
    <>
      {unpublished && <p className="quality-draft">{t('Draft edits take effect at the next publication. Passenger alerts take effect immediately.')}</p>}
      <div className="history-tools">
        <RecordSearch label={t('Search actions, names or users')} value={query} onChange={setQuery} />
        {!accounts && <div className="segments" role="group" aria-label={t('Filter activity')}>
          {filters.map(({ id, label }) => (
            <button key={id} className={`segment ${filter === id ? 'selected' : ''}`} type="button" aria-pressed={filter === id}
              onClick={() => setFilter(id)}>{label}</button>
          ))}
        </div>}
      </div>
      <p className="history-count muted" role="status">{!search && filter === 'all'
        ? t('{count} recent event|{count} recent events', { count: rows.length })
        : t('Showing {shown} of {total} recent events', { shown: visible.length, total: rows.length })}</p>
      {visible.length > 0 ? <HistoryTimeline rows={visible} accounts={accounts} /> : (
        <div className="record-card history-empty">
          <p>{t('No matching activity.')}</p>
          <button type="button" className="secondary" onClick={() => { setFilter('all'); setQuery('') }}>{t('Clear filters')}</button>
        </div>
      )}
    </>
  )
}
