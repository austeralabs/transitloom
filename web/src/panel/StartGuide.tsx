import { useEffect, useState } from 'react'
import { CircleCheck, Circle } from 'lucide-react'
import { t } from '../i18n'
import type { AdminApi } from './adminApi'

type Props = { api: AdminApi; feedId: string; revision: unknown; onOpen: (tab: 'stops' | 'lines') => void }

/** The order of work for an agency building its data here, until its first publish. */
export function StartGuide({ api, feedId, revision, onOpen }: Props) {
  const [counts, setCounts] = useState<{ stops: number; lines: number } | null>(null)

  useEffect(() => {
    let current = true
    Promise.all([api.stops(feedId, '', 1), api.lines(feedId)]).then(
      ([stops, lines]) => {
        if (current) setCounts({ stops: stops.total, lines: lines.length })
      },
      () => undefined,
    )
    return () => {
      current = false
    }
  }, [api, feedId, revision])

  if (!counts) return null
  const mark = (done: boolean) => (done ? <CircleCheck size={16} aria-label={t('OK')} /> : <Circle size={16} aria-hidden="true" />)
  return (
    <ol className="start-guide" aria-label={t('Steps to build your data')}>
      <li>{mark(counts.lines > 0)}<button type="button" className="link-button" onClick={() => onOpen('lines')}>{t('Add lines: upload an Excel timetable or enter them one by one')}</button></li>
      <li>{mark(counts.stops > 0)}<button type="button" className="link-button" onClick={() => onOpen('stops')}>{t('Check the stops')}</button></li>
      <li>{mark(false)}<span>{t('Publish. After that you can fit bus paths to the roads on the Lines tab.')}</span></li>
    </ol>
  )
}
