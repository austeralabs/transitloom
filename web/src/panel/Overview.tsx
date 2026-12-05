import { locale, t, msg, serverText } from '../i18n'
import { ChevronRight, CircleCheck, LoaderCircle, Rocket, RotateCcw } from 'lucide-react'
import { feedHealth, type FeedHealth } from '../format'
import type { AdminApi, AdminFeed, AdminHealth, PublishRequestRow } from './adminApi'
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
}

const engineText = { ok: msg('Running'), failing: msg('Not responding'), unknown: msg('Not checked yet') }

/** Written out in words, so the state reads the same without colour. */
function SystemStatus({ health }: { health: AdminHealth }) {
  const backup = health.lastBackupAt
    ? new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' }).format(new Date(health.lastBackupAt))
    : t('None yet')

  return (
    <section className="publish-card" aria-label={t('System status')}>
      <div>
        <h3>{t('System status')}</h3>
        <p className="muted">{t('Riders’ route search: {v0}', { v0: t(engineText[health.engine]) })}</p>
        {health.liveCoverage !== null && <p className="muted">{t('Trips with live data: {liveCoverage}%', { liveCoverage: health.liveCoverage })}</p>}
        {/* Disk and backups belong to the server, which is shown only where it is one city's install. */}
        {health.disk && <p className="muted">{t('Last backup: {backup}', { backup })}</p>}
        {health.disk && <p className="muted">{t('Disk: {freeGb} GB free', { freeGb: health.disk.freeGb })}</p>}
        {health.certificate && <p className="muted">{t('Certificate: agency certificate, valid until {v0}', { v0: new Intl.DateTimeFormat(locale(), { dateStyle: 'long' }).format(new Date(health.certificate.expiresAt)) })}</p>}
      </div>
    </section>
  )
}

/** The first thing a person sees: is everything fine, and if not, what to do next. */
export function Overview({ api, feeds, alerts, health, isAdmin, busy, publishing, approvalReloadKey, onPublish, onApproveRequest, onChanged, onUnauthorized, onRollback }: Props) {
  const unpublished = feeds.filter((feed) => feed.unpublished)

  return (
    <div className="overview">
      {isAdmin && health && <SystemStatus health={health} />}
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
      <section className={`publish-card ${unpublished.length > 0 ? 'has-changes' : ''}`} aria-label={t('Publishing')}>
        <div>
          <h3>{unpublished.length > 0 ? t('{length} agency has unpublished changes|{length} agencies have unpublished changes', { length: unpublished.length }) : t('No unpublished changes')}</h3>
          <p className="muted">
            {unpublished.length > 0
              ? `${unpublished.map((feed) => feed.name).join(', ')}. ${isAdmin ? t('Riders will see it once published.') : t('Tell the city administrator to publish.')}`
              : t('Every change appears here and reaches riders once published.')}
          </p>
        </div>
        {isAdmin && unpublished.length > 0 && (
          <div className="card-actions">
            <button type="button" className="primary" disabled={busy} onClick={onPublish}>
              {publishing ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <Rocket size={16} aria-hidden="true" />}
              {publishing ? t('Publishing…') : t('Publish the changes')}
            </button>
          </div>
        )}
        {/* Rarely needed and easy to misread, so they wait behind a summary with what each one does. */}
        {isAdmin && (
          <details className="more-actions">
            <summary>{t('Other publishing actions')}</summary>
            <div className="more-action">
              <p className="muted">{t('If riders see an old version or a publish did not finish, this rebuilds what is published without adding any changes.')}</p>
              <button type="button" className="secondary" disabled={busy} onClick={onPublish}><CircleCheck size={16} aria-hidden="true" />{publishing ? t('Publishing…') : t('Publish again')}</button>
            </div>
            <div className="more-action">
              <p className="muted">{t('If the last publish caused a problem, this takes riders back to the one before. Your changes in the panel are kept.')}</p>
              <button type="button" className="secondary" disabled={busy} onClick={onRollback}><RotateCcw size={16} aria-hidden="true" />{t('Return to the previous version')}</button>
            </div>
          </details>
        )}
      </section>

      <section aria-label={t('Agencies')}>
        <h3 className="section-title">{t('Agencies')}</h3>
        {feeds.length === 0 && <p className="muted stop-placeholder">{t('No agencies yet.')}</p>}
        <ul className="feed-cards">
          {feeds.map((feed) => {
            const health = feedHealth(feed)
            return (
              <li key={feed.id}>
                <a href={`#feed/${feed.id}${health.action ? `/${health.action.tab}` : ''}`} className="feed-card">
                  <span className="feed-card-head">
                    <strong>{feed.name}</strong>
                    <HealthPill health={health} />
                  </span>
                  <span className="muted">{health.hint}</span>
                  {health.action && <span className="feed-card-action">{health.action.label}</span>}
                  {feed.unpublished && <span className="feed-card-pending">{t('Unpublished changes')}</span>}
                  <ChevronRight className="feed-card-arrow" size={18} aria-hidden="true" />
                </a>
              </li>
            )
          })}
        </ul>
      </section>

      <FeedAddresses feeds={feeds.filter((feed) => feed.published)} />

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

/** The addresses apps read the published data from: on this city's own host, which is where the panel is open. */
function FeedAddresses({ feeds }: { feeds: AdminFeed[] }) {
  if (feeds.length === 0) return null
  // The city is found from the address it is read on, so an IP address serves nothing.
  if (/^[\d.]+$|^\[/.test(window.location.hostname)) {
    return <p className="muted"><a href="#domain">{t('Bind a domain to get your publishing addresses.')}</a></p>
  }

  const base = `${window.location.origin}/feeds`
  return (
    <section aria-labelledby="feed-addresses-title" className="feed-addresses">
      <h3 id="feed-addresses-title" className="section-title">{t('Feed addresses')}</h3>
      <p className="muted">{t('Give these addresses to Google Maps, Moovit and other apps. No key is needed; after each publish they serve the new data on their own.')}</p>
      {feeds.map((feed) => (
        <div key={feed.id} className="feed-address">
          <strong>{feed.name}</strong>
          <label className="field">
            <span>GTFS</span>
            <input readOnly value={`${base}/${feed.id}/gtfs.zip`} onFocus={(event) => event.target.select()} />
          </label>
          {feed.realtime && (
            <label className="field">
              <span>{t('GTFS-RT (live data)')}</span>
              <input readOnly value={`${base}/${feed.id}/gtfs-rt`} onFocus={(event) => event.target.select()} />
            </label>
          )}
        </div>
      ))}
    </section>
  )
}
