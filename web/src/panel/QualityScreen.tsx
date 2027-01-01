import { useState, type ReactNode } from 'react'
import { Building2, CalendarDays, ChevronDown, CircleAlert, CircleCheck, Clock3, FileWarning, Info, ListFilter, LoaderCircle, RotateCcw, TriangleAlert, Wrench } from 'lucide-react'
import { locale, msg, serverText, t } from '../i18n'
import { daysUntil } from '../format'
import { UnauthorizedError, type AdminApi, type AdminFeedDetail, type AdminFinding, type RepairImpact, type RepairKind } from './adminApi'
import { Modal } from './Dialog'

type Props = {
  api: AdminApi
  detail: AdminFeedDetail
  busy: 'repair' | 'check' | 'drop' | 'publish' | null
  onOpen: (tab: 'dates' | 'trips' | 'lines') => void
  onCheck: () => void
  onDrop: () => void
  onRepair: (change: { removeBrokenTrips?: boolean; fixStopTimes?: boolean }) => void
  agencyForm: ReactNode
  onUnauthorized: () => void
}

// The validator calls this a warning, but the feed acceptance policy requires service.
const NO_SERVICE = 'trip_coverage_not_active_for_next7_days'
const TIME_FINDINGS = ['stop_time_with_arrival_before_previous_departure_time', 'stop_time_with_only_arrival_or_departure_time', 'stop_time_with_departure_before_arrival_time']

function formatDate(date: string | null) {
  return date ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(`${date}T00:00:00`)) : t('Unknown')
}

const repairs = {
  fixStopTimes: {
    title: msg('Correct stop times'),
    description: msg('Fill in missing arrival or departure times and move backward times forward.'),
    codes: TIME_FINDINGS,
  },
  removeBrokenTrips: {
    title: msg('Exclude broken trips'),
    description: msg('Exclude trips without a valid line, calendar or two known stops. Also exclude stop times with no matching trip or stop.'),
    codes: ['foreign_key_violation', 'unusable_trip', 'unused_trip'],
  },
}

function Finding({ finding, onTrips }: { finding: AdminFinding; onTrips?: () => void }) {
  const { code, severity, count, explanation, samples } = finding
  const Icon = severity === 'ERROR' ? CircleAlert : severity === 'WARNING' ? TriangleAlert : Info
  const hasSamples = samples && samples !== '[]' && samples !== 'null'
  return (
    <li className="quality-finding">
      <div className="finding-message">
        <Icon size={18} aria-hidden="true" />
        <p>{serverText(explanation)} {code === NO_SERVICE && <strong>{t('Calendar blocks publishing')}</strong>}</p>
        <span className="finding-count">{t('{v0} record|{v0} records', { v0: count.toLocaleString(locale()) })}</span>
      </div>
      {onTrips && TIME_FINDINGS.includes(code) && (
        <button type="button" className="secondary" onClick={onTrips}><ListFilter size={16} aria-hidden="true" />{t('Show trips with problems')}</button>
      )}
      <details>
        <summary>{t('Technical details')}</summary>
        <code>{code}</code>
        {hasSamples && <pre>{samples}</pre>}
      </details>
    </li>
  )
}

export function RepairSummary({ kind, impact }: { kind: RepairKind; impact: RepairImpact }) {
  return (
    <>
      <p>{kind === 'fixStopTimes' ? t('Correcting a time can move later stops forward too. The number of changed records may exceed the error count.') : t('The draft will exclude these trips and stop times.')}</p>
      <dl className="facts repair-impact">
        <div><dt>{kind === 'fixStopTimes' ? t('Trips affected') : t('Trips excluded')}</dt><dd>{impact.trips.toLocaleString(locale())}</dd></div>
        <div><dt>{t('Stop time records')}</dt><dd>{impact.stopTimes.toLocaleString(locale())}</dd></div>
      </dl>
      {impact.emptiedLines.length > 0 && <p className="form-error">{t('Lines losing all trips: {lines}', { lines: impact.emptiedLines.join(', ') })}</p>}
      <p className="muted">{t('This rule also applies to future files. Check the draft before publishing. Calendar dates will not change.')}</p>
    </>
  )
}

type Review = { kind: RepairKind; disabling: boolean; impact?: RepairImpact; failed?: boolean }

function Repairs({ api, detail, busy, onUnauthorized, onRepair }: Pick<Props, 'api' | 'detail' | 'busy' | 'onUnauthorized' | 'onRepair'>) {
  const [review, setReview] = useState<Review | null>(null)
  const enabled = { fixStopTimes: detail.fixesStopTimes, removeBrokenTrips: detail.removesBrokenTrips }
  const options = (Object.keys(repairs) as RepairKind[]).filter((kind) =>
    enabled[kind] || detail.findings.some(({ code }) => repairs[kind].codes.includes(code)))
  if (!options.length) return null

  async function preview(kind: RepairKind) {
    const request = { kind, disabling: enabled[kind] }
    setReview(request)
    if (request.disabling) return
    try {
      const impact = await api.previewRepair(detail.feed.id, kind)
      setReview((current) => current === request ? { ...request, impact } : current)
    } catch (error) {
      if (error instanceof UnauthorizedError) onUnauthorized()
      else setReview((current) => current === request ? { ...request, failed: true } : current)
    }
  }

  return (
    <section className="quality-card repair-options">
      <h3><Wrench size={17} aria-hidden="true" />{t('Automatic repairs')}</h3>
      {options.map((kind) => (
        <div className="repair-choice" key={kind}>
          <h4>{t(repairs[kind].title)} {enabled[kind] && <span className="badge badge-ok">{t('Enabled')}</span>}</h4>
          <p className="muted">{t(repairs[kind].description)}</p>
          <button type="button" className={enabled[kind] ? 'secondary' : 'primary'} disabled={busy !== null} onClick={() => void preview(kind)}>
            {enabled[kind] ? t('Turn off') : t('Preview repair')}
          </button>
        </div>
      ))}
      {review && (
        <Modal title={t(repairs[review.kind].title)} onClose={() => setReview(null)}>
          {review.disabling
            ? <p>{t('Turn off this repair for the draft? The published data stays as it is.')}</p>
            : review.failed
              ? <p role="alert" className="form-error">{t('Could not calculate the impact. No changes were saved.')}</p>
              : review.impact
                ? <RepairSummary kind={review.kind} impact={review.impact} />
                : <p role="status" className="muted">{t('Calculating the impact on trips and stop times…')}</p>}
          <div className="modal-actions">
            <button type="button" className="secondary" onClick={() => setReview(null)}>{t('Cancel')}</button>
            {review.failed && <button type="button" className="primary" onClick={() => void preview(review.kind)}>{t('Try again')}</button>}
            {(review.impact || review.disabling) && (
              <button type="button" className="primary" disabled={busy !== null} onClick={() => {
                onRepair({ [review.kind]: !review.disabling })
                setReview(null)
              }}>{review.disabling ? t('Turn off') : t('Save to draft')}</button>
            )}
          </div>
        </Modal>
      )}
    </section>
  )
}

export function QualityScreen(props: Props) {
  const { detail, busy, onOpen, onCheck, onDrop, agencyForm } = props
  const { feed, findings, hasFile } = detail
  const [loadAgency, setLoadAgency] = useState(false)
  const errors = findings.filter((item) => item.severity === 'ERROR')
  const warnings = findings.filter((item) => item.severity === 'WARNING')
  const notes = findings.filter((item) => item.severity !== 'ERROR' && item.severity !== 'WARNING')
  const serviceGap = findings.find(({ code }) => code === NO_SERVICE)
  const remaining = feed.serviceEnd ? daysUntil(feed.serviceEnd) : null
  const expired = remaining !== null && remaining < 0
  const checked = feed.status !== null
  const calendarBlocked = serviceGap || expired || (checked && remaining === null)
  const warningCount = t('{count} warning|{count} warnings', { count: feed.warnings.toLocaleString(locale()) })
  const finding = (item: AdminFinding) => (
    <Finding key={item.code} finding={item} onTrips={hasFile ? () => onOpen('trips') : undefined} />
  )

  return (
    <section className="quality" aria-labelledby="quality-title">
      <div className="quality-header">
        <div>
          <h2 id="quality-title">{t('Data quality')}</h2>
          <p>{checked ? <>{t('Last check')} · {formatDate(feed.checkedFor)}</> : t('Not checked yet')}</p>
        </div>
        {hasFile && (
          <button type="button" className="secondary" disabled={busy !== null} onClick={onCheck}>
            {busy === 'check' ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <RotateCcw size={16} aria-hidden="true" />}
            {busy === 'check' ? t('Checking…') : t('Check the changes')}
          </button>
        )}
      </div>

      <dl className="overview-metrics quality-metrics">
        <div>
          <dt><CircleAlert size={17} aria-hidden="true" />{t('Validation errors')}</dt>
          <dd className={feed.errors ? 'check-bad' : ''}>{checked ? feed.errors.toLocaleString(locale()) : '—'}</dd>
        </div>
        <div>
          <dt><TriangleAlert size={17} aria-hidden="true" />{t('Warnings')}</dt>
          <dd className={feed.warnings ? 'check-warning' : ''}>{checked ? feed.warnings.toLocaleString(locale()) : '—'}</dd>
        </div>
        <div>
          <dt><CalendarDays size={17} aria-hidden="true" />{t('Validity')}</dt>
          <dd className="quality-period">{feed.serviceStart || feed.serviceEnd ? `${formatDate(feed.serviceStart)} – ${formatDate(feed.serviceEnd)}` : '—'}</dd>
        </div>
      </dl>

      <div className="quality-layout">
        <div className="quality-main">
          {!hasFile ? (
            <div className="quality-alert">
              <FileWarning size={19} aria-hidden="true" />
              <p>{feed.rejectionText ? serverText(feed.rejectionText) : t('The source link has not yet given a readable file. You can start the data from scratch in the Lines tab.')}</p>
              <button type="button" className="secondary" onClick={() => onOpen('lines')}>{t('Open lines')}</button>
            </div>
          ) : (serviceGap || (remaining === null ? checked : remaining <= 14)) && (
            <div className="quality-alert">
              <Clock3 size={18} aria-hidden="true" />
              <div>
                <h3>{serviceGap ? t('Calendar blocks publishing') : expired ? t('Calendar expired') : remaining === null ? t('Check calendar coverage') : t('Calendar ends soon')}</h3>
                <p>{expired && serviceGap && <>{t('Calendar expired')}. </>}{serviceGap ? serverText(serviceGap.explanation) : t('Confirm the timetable with the agency before extending the dates.')}</p>
              </div>
              <button type="button" className="secondary" onClick={() => onOpen('dates')}>{t('Open calendar')}</button>
            </div>
          )}

          {hasFile && detail.unreadFiles.length > 0 && (
            <div className="quality-alert">
              <FileWarning size={19} aria-hidden="true" />
              <div>
                <h3>{t('The check is incomplete')}</h3>
                <p>{t('The validator could not read {files} and treated it as empty. It skipped the checks that need it, so the other counts and the dates are incomplete.', { files: detail.unreadFiles.join(', ') })}</p>
              </div>
            </div>
          )}

          {errors.length > 0 ? (
            <section className="quality-card blocking">
              <h3>{t('To be fixed')}<span>{t('{count} error type|{count} error types', { count: errors.length })}</span></h3>
              <ul>{errors.map(finding)}</ul>
            </section>
          ) : hasFile && !calendarBlocked && (
            <div className={`quality-alert ${feed.status === 'accepted' ? 'passed' : 'unchecked'}`}>
              {feed.status === 'accepted' ? <CircleCheck size={19} aria-hidden="true" /> : <FileWarning size={19} aria-hidden="true" />}
              <p>{feed.status === 'accepted' ? t('No blocking errors') : feed.rejectionText ? serverText(feed.rejectionText) : t('Check the draft to see the results here.')}</p>
            </div>
          )}
          {warnings.length > 0 && (
            <details className="quality-card quality-warnings">
              <summary><TriangleAlert size={17} aria-hidden="true" />{warningCount}{!calendarBlocked && <span>{t('Does not block publishing')}</span>}<ChevronDown size={16} aria-hidden="true" /></summary>
              <ul>{warnings.map(finding)}</ul>
            </details>
          )}
          {notes.length > 0 && (
            <details className="quality-card quality-notes">
              <summary><Info size={17} aria-hidden="true" />{t('Additional information')}<ChevronDown size={16} aria-hidden="true" /></summary>
              <ul>{notes.map(finding)}</ul>
            </details>
          )}
        </div>
        {hasFile && (
          <div className="quality-tools">
            <Repairs {...props} />
            <details className="quality-card quality-agency" onToggle={(event) => { if (event.currentTarget.open) setLoadAgency(true) }}>
              <summary><Building2 size={17} aria-hidden="true" />{t('Agency details')}<ChevronDown size={16} aria-hidden="true" /></summary>
              {loadAgency && agencyForm}
            </details>
            {(detail.editCount > 0 || feed.corrected) && (
              <details className="quality-card quality-reset">
                <summary><RotateCcw size={17} aria-hidden="true" />{t('Undo changes')}<ChevronDown size={16} aria-hidden="true" /></summary>
                <div className="repair-choice">
                  <p className="muted">{t('Changes and repairs made in the panel are re-applied automatically when new data arrives from the source. Undoing the changes returns it to the source.')}</p>
                  <button type="button" className="secondary danger" disabled={busy !== null} onClick={onDrop}>
                    {busy === 'drop' ? t('Undoing…') : detail.editCount === 0 ? t('Restore source') : t('Undo all changes ({editCount})', { editCount: detail.editCount })}
                  </button>
                </div>
              </details>
            )}
          </div>
        )}
      </div>
    </section>
  )
}
