import { useState } from 'react'
import { locale, t, msg, serverText } from '../i18n'
import { Activity, Building2, CircleAlert, Database, FilePenLine, HardDrive, Plus, RadioTower, ShieldCheck, ChevronRight, LoaderCircle, Rocket } from 'lucide-react'
import { daysUntil, feedHealth, type FeedHealth } from '../format'
import type { AdminApi, AdminFeed, AdminHealth, PublishRequestRow } from './adminApi'
import { Publications } from './Publications'
import { ApprovalCard } from './enterprise/ApprovalCard'

export function HealthPill({ health }: { health: FeedHealth }) {
  return <span className={`pill pill-${health.tone}`}><span className={`nav-dot dot-${health.tone}`} aria-hidden="true" />{health.label}</span>
}

type Props = {
  api: AdminApi
  feeds: AdminFeed[]
  alerts: { at: string; message: string }[]
  health: AdminHealth | null
  isAdmin: boolean
  busy: boolean
  publishing: boolean
  approvalReloadKey: number
  onPublish: () => void
  onApproveRequest: (request: PublishRequestRow) => void
  onChanged: () => void
  onUnauthorized: () => void
  onRollback: () => void
  onAdd: () => void
  publishingPage: boolean
  canOpenDomain: boolean
}

const engineText = { ok: msg('Running'), failing: msg('Not responding'), unknown: msg('Not checked yet') }

/** Written out in words, so the state reads the same without colour. */
function SystemStatus({ health }: { health: AdminHealth }) {
  const backup = health.lastBackupAt
    ? new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' }).format(new Date(health.lastBackupAt))
    : t('None yet')

  return (
    <section className="system-status" aria-label={t('System status')}>
      <p className={health.engine === 'failing' ? 'form-error' : ''}><Activity size={16} aria-hidden="true" />{t('Riders’ route search: {v0}', { v0: t(engineText[health.engine]) })}</p>
      {health.liveCoverage !== null && <p><RadioTower size={16} aria-hidden="true" />{t('Trips with live data: {liveCoverage}%', { liveCoverage: health.liveCoverage })}</p>}
      {health.disk && <p><Database size={16} aria-hidden="true" />{t('Last backup: {backup}', { backup })}</p>}
      {health.disk && <p><HardDrive size={16} aria-hidden="true" />{t('Disk: {freeGb} GB free', { freeGb: health.disk.freeGb })}</p>}
      {health.certificate && <p><ShieldCheck size={16} aria-hidden="true" />{t('Certificate: agency certificate, valid until {v0}', { v0: new Intl.DateTimeFormat(locale(), { dateStyle: 'long' }).format(new Date(health.certificate.expiresAt)) })}</p>}
    </section>
  )
}

const filters = { all: msg('All'), problem: msg('Problems'), published: msg('Published now') }
const priority = { bad: 0, warning: 1, idle: 2, ok: 3 }

function dateText(value: string) {
  return new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(value + 'T00:00:00'))
}

function AgencyRow({ feed, health }: { feed: AdminFeed; health: FeedHealth }) {
  const { action, tone } = health
  const expired = feed.serviceEnd && daysUntil(feed.serviceEnd) < 0
  const result = feed.errors > 0
    ? t('{count} error|{count} errors', { count: feed.errors.toLocaleString(locale()) })
    : feed.status === 'accepted' && tone !== 'bad' ? t('Passed') : health.label

  return (
    <li>
      <a className="agency-row" href={`#feed/${feed.id}${action ? `/${action.tab}` : ''}`} title={health.hint}>
        <span className="agency-name">
          <Building2 size={18} aria-hidden="true" />
          <strong>{feed.name}</strong>
          {feed.unpublished && <span className="nav-pending">{t('Draft')}</span>}
        </span>
        <span className={`publication-tag ${feed.published ? 'is-live' : tone === 'bad' ? 'is-blocked' : ''}`}>
          {feed.published ? t('Published now') : t('Not published')}
        </span>
        <span className="agency-date">
          <span className="visually-hidden">{t('Calendar end')} </span>
          {feed.serviceEnd ? <time dateTime={feed.serviceEnd}>{dateText(feed.serviceEnd)}</time> : '—'}
          {(expired || tone === 'warning') && <span className={`check-${tone}`}> · {health.label}</span>}
        </span>
        <span className={`agency-check check-${feed.errors || tone === 'bad' ? 'bad' : feed.status === 'accepted' ? 'ok' : 'idle'}`}>
          {result}
        </span>
        <span className="agency-action">{t('Review')}<ChevronRight size={16} aria-hidden="true" /></span>
        <span className="visually-hidden">{health.hint} {action?.label}</span>
      </a>
    </li>
  )
}

function AgencyList({ rows, isAdmin, onAdd }: { rows: { feed: AdminFeed; health: FeedHealth }[]; isAdmin: boolean; onAdd: () => void }) {
  const [filter, setFilter] = useState<keyof typeof filters>('all')
  const visible = rows.filter(({ feed, health }) => filter === 'all' || (filter === 'published' ? feed.published : health.tone === 'bad'))
  return (
    <section aria-labelledby="agencies-title">
      <div className="agency-toolbar">
        <h3 id="agencies-title">{t('Agencies')}</h3>
        {rows.length > 0 && (
          <div className="agency-filters" role="group" aria-label={t('Filter agencies')}>
            {(Object.keys(filters) as (keyof typeof filters)[]).map((key) => (
              <button type="button" key={key} aria-pressed={filter === key} onClick={() => setFilter(key)}>{t(filters[key])}</button>
            ))}
          </div>
        )}
      </div>
      {visible.length > 0 ? (
        <div className="agency-list">
          <div className="agency-columns" aria-hidden="true">
            <span>{t('Agency')}</span><span>{t('Publishing')}</span><span>{t('Calendar end')}</span><span>{t('Data check')}</span>
          </div>
          <ul>
            {visible.map(({ feed, health }) => <AgencyRow key={feed.id} feed={feed} health={health} />)}
          </ul>
        </div>
      ) : (
        <div className="agency-empty">
          <p role="status">{rows.length === 0 ? t('No agencies yet.') : filter === 'problem' ? t('No agencies with problems.') : t('No agencies are published yet.')}</p>
          {rows.length === 0 && isAdmin && <button type="button" className="primary" onClick={onAdd}><Plus size={16} aria-hidden="true" />{t('Add agency')}</button>}
        </div>
      )}
    </section>
  )
}

export function Overview({ api, feeds, alerts, health, isAdmin, busy, publishing, approvalReloadKey, onPublish, onApproveRequest, onChanged, onUnauthorized, onRollback, onAdd, publishingPage, canOpenDomain }: Props) {
  const unpublished = feeds.filter((feed) => feed.unpublished)
  const published = feeds.filter((feed) => feed.published)
  const rows = feeds.map((feed) => ({ feed, health: feedHealth(feed) }))
    .sort((a, b) => priority[a.health.tone] - priority[b.health.tone])
  const problems = rows.filter(({ health }) => health.tone === 'bad').length
  const latest = feeds.reduce((date, feed) => feed.checkedFor && feed.checkedFor > date ? feed.checkedFor : date, '')
  const system = isAdmin && health && <SystemStatus health={health} />

  return (
    <div className="overview">
      <div className="overview-title">
        <h2>{publishingPage ? t('Publishing actions') : t('Publication status')}</h2>
        {latest && <p>{t('Last check')} · <time dateTime={latest}>{dateText(latest)}</time></p>}
      </div>
      <dl className="overview-metrics">
        <div><dt><RadioTower size={18} aria-hidden="true" />{t('Published now')}</dt><dd>{published.length} <span>/ {feeds.length}</span></dd></div>
        <div><dt><CircleAlert size={18} aria-hidden="true" />{t('Agencies with problems')}</dt><dd className={problems ? 'check-bad' : ''}>{problems}</dd></div>
        <div><dt><FilePenLine size={18} aria-hidden="true" />{t('Drafts')}</dt><dd>{unpublished.length}</dd></div>
      </dl>
      {health?.engine === 'failing' && system}
      <ApprovalCard
        api={api}
        isAdmin={isAdmin}
        hasUnpublished={unpublished.length > 0}
        busy={busy}
        reloadKey={approvalReloadKey}
        onApprove={onApproveRequest}
        onChanged={onChanged}
        onUnauthorized={onUnauthorized}
      />
      {publishingPage ? (
        <Publications feeds={feeds} isAdmin={isAdmin} busy={busy} publishing={publishing} onPublish={onPublish} onRollback={onRollback} canOpenDomain={canOpenDomain} />
      ) : unpublished.length > 0 && (
        <section className="publish-card has-changes" aria-label={t('Publishing')}>
          <div>
            <h3>{t('{length} agency has unpublished changes|{length} agencies have unpublished changes', { length: unpublished.length })}</h3>
            <p className="muted">
              {`${unpublished.map((feed) => feed.name).join(', ')}. ${isAdmin ? t('Riders will see it once published.') : t('Tell the city administrator to publish.')}`}
            </p>
          </div>
          {isAdmin && (
            <div className="card-actions">
              <button type="button" className="primary" disabled={busy} onClick={onPublish}>
                {publishing ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <Rocket size={16} aria-hidden="true" />}
                {publishing ? t('Publishing…') : t('Publish the changes')}
              </button>
            </div>
          )}
        </section>
      )}
      {!publishingPage && <AgencyList rows={rows} isAdmin={isAdmin} onAdd={onAdd} />}
      {health?.engine !== 'failing' && system}
      {alerts.length > 0 && (
        <details className="alerts">
          <summary>{t('Recent alerts ({length})', { length: alerts.length })}</summary>
          <ul>
            {alerts.map((alert, index) => (
              <li key={index}>
                <span className="muted">{new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' }).format(new Date(alert.at))}</span> {serverText(alert.message)}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}
