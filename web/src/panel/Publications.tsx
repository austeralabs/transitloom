import { useState } from 'react'
import { Building2, Check, ChevronDown, ChevronRight, Copy, FileCheck2, Link2, LoaderCircle, Rocket, RotateCcw } from 'lucide-react'
import { t } from '../i18n'
import { feedHealth } from '../format'
import type { AdminFeed } from './adminApi'

type Props = {
  feeds: AdminFeed[]
  isAdmin: boolean
  canOpenDomain: boolean
  busy: boolean
  publishing: boolean
  onPublish: () => void
  onRollback: () => void
}

export function Publications({ feeds, isAdmin, canOpenDomain, busy, publishing, onPublish, onRollback }: Props) {
  const published = feeds.filter(feed => feed.published)
  const drafts = feeds.filter(feed => feed.unpublished)
  const first = published.length === 0
  const needsReview = (feed: AdminFeed) => feed.unpublished || !feed.published || feedHealth(feed).tone === 'bad'
  const review = feeds.filter(needsReview).sort((a, b) => Number(b.unpublished) - Number(a.unpublished))
  const hasChanges = drafts.length > 0 || (first && feeds.some(feed => feed.status === 'accepted' && feedHealth(feed).tone !== 'bad'))

  return (
    <div className="publication-grid">
      <section className="record-card release-review">
        <div className="management-heading">
          <h3><FileCheck2 size={18} aria-hidden="true" />{t('Publication review')}</h3>
          {isAdmin && hasChanges && (
            <button className="primary" type="button" disabled={busy} onClick={onPublish}>
              {publishing ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <Rocket size={16} aria-hidden="true" />}
              {publishing ? t('Publishing…') : first && !drafts.length ? t('Review first publication') : t('Publish the changes')}
            </button>
          )}
        </div>
        <p className="management-note">
          {hasChanges ? isAdmin ? t('Review the impact on lines, stops and trips before you confirm.') : t('Tell the city administrator to publish.')
            : review.length ? t('Review the latest checks before publishing.') : feeds.length ? t('No unpublished changes') : t('No agencies yet.')}
        </p>
        {review.length > 0 && <ul className="release-list">
          {review.map(feed => {
            const health = feedHealth(feed)
            return (
              <li key={feed.id}>
                <a href={`#feed/${feed.id}/status`}>
                  <Building2 size={17} aria-hidden="true" />
                  <span>
                    <strong>{feed.name}</strong>
                    <small>{feed.published ? t('Published now') : t('Not published')}{feed.unpublished && <span className="nav-pending">{t('Draft')}</span>}</small>
                  </span>
                  <span className={`check-${health.tone}`}>{health.label}</span>
                  <ChevronRight size={17} aria-hidden="true" />
                </a>
              </li>
            )
          })}
        </ul>}
      </section>
      <FeedAddresses feeds={published} canOpenDomain={canOpenDomain && isAdmin} origin={typeof window === 'undefined' ? '' : window.location.origin} />
      {isAdmin && !first && (
        <details className="record-card release-tools">
          <summary>{t('Other publishing actions')}<ChevronDown size={16} aria-hidden="true" /></summary>
          {!drafts.length && <div className="more-action">
            <p>{t('Run the checks and rebuild the publication. You can review the impact before you confirm.')}</p>
            <button type="button" className="secondary" disabled={busy} onClick={onPublish}><Rocket size={16} aria-hidden="true" />{publishing ? t('Publishing…') : t('Publish again')}</button>
          </div>}
          <div className="more-action">
            <p>{t('If the last publish caused a problem, this takes riders back to the one before. Your changes in the panel are kept.')}</p>
            <button type="button" className="secondary danger" disabled={busy} onClick={onRollback}><RotateCcw size={16} aria-hidden="true" />{t('Return to the previous version')}</button>
          </div>
        </details>
      )}
    </div>
  )
}

function Address({ label, url, agency }: { label: string; url: string; agency: string }) {
  const [copied, setCopied] = useState<boolean | null>(null)

  async function copy() {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="release-address">
      <label className="field">
        <span>{label}</span>
        <input readOnly value={url} onFocus={event => event.target.select()} />
      </label>
      <button type="button" className="secondary" aria-label={t('Copy {agency} {type} address', { agency, type: label })}
        onClick={() => void copy()} onBlur={() => setCopied(null)}>
        {copied ? <Check size={16} aria-hidden="true" /> : <Copy size={16} aria-hidden="true" />}
        <span role="status">{copied ? t('Copied') : t('Copy')}</span>
      </button>
      {copied === false && <p className="form-error" role="alert">{t('Select the address and copy it manually.')}</p>}
    </div>
  )
}

/** A public feed needs a city hostname. Never construct an address for a local IP. */
export function FeedAddresses({ feeds, canOpenDomain, origin }: { feeds: AdminFeed[]; canOpenDomain: boolean; origin: string }) {
  const host = origin && new URL(origin).hostname
  const usable = host && !/^[\d.]+$|^\[|(^|\.)localhost$/i.test(host)
  return (
    <section className="record-card release-addresses">
      <div className="management-heading"><h3><Link2 size={18} aria-hidden="true" />{t('Feed addresses')}</h3></div>
      {!feeds.length ? <p className="management-note">{t('No agencies are published yet.')}</p> : usable && (
        <p className="management-note">{t('These public addresses stay the same after each publication. Share them with transit apps.')}</p>
      )}
      {!usable && canOpenDomain && <a className="domain-link" href="#domain">{t('Bind a domain to get your publishing addresses.')}<ChevronRight size={16} aria-hidden="true" /></a>}
      {!usable && !canOpenDomain && feeds.length > 0 && <p className="management-note">{t('Open the panel on the city domain to see the public addresses.')}</p>}
      {feeds.map(feed => (
        <div className="release-endpoint" key={feed.id}>
          <strong>{feed.name}</strong>
          {usable && <>
            <Address agency={feed.name} label="GTFS" url={`${origin}/feeds/${feed.id}/gtfs.zip`} />
            {feed.realtime && <Address agency={feed.name} label={t('GTFS-RT (live data)')} url={`${origin}/feeds/${feed.id}/gtfs-rt`} />}
          </>}
        </div>
      ))}
    </section>
  )
}
