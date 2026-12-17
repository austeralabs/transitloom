import { useEffect, useState } from 'react'
import { BusFront, CircleCheck, CircleHelp, Radio, RefreshCw } from 'lucide-react'
import { locale, t } from '../i18n'
import { AdminError, UnauthorizedError, type AdminRealtimeState, type AdminRoute } from './adminApi'
import type { EditorProps } from './FeedEditors'
import { PassengerAlerts } from './PassengerAlerts'
import { LiveConnections } from './LiveConnections'

/** Only GPS bridge totals are available here. The refresh time is not the timestamp of a vehicle. */
export function FleetSummary({ active, matched }: { active: number; matched: number }) {
  const unmatched = active - matched
  const percent = active ? matched / active : null
  return (
    <section className="record-card fleet-summary">
      <div className="live-heading">
        <h3><Radio size={19} aria-hidden="true" />{t('Fleet overview')}</h3>
        <span className="muted">GPS · {t('Last 5 minutes')}</span>
      </div>
      <dl className="overview-metrics">
        <div><dt><BusFront size={16} aria-hidden="true" />{t('Active vehicles')}</dt><dd>{active.toLocaleString(locale())}</dd></div>
        <div><dt><CircleCheck size={16} aria-hidden="true" />{t('Matched to trips')}</dt><dd>{matched.toLocaleString(locale())}</dd></div>
        <div><dt><CircleHelp size={16} aria-hidden="true" />{t('Unmatched')}</dt><dd className={unmatched ? 'check-warning' : undefined}>{unmatched.toLocaleString(locale())}</dd></div>
      </dl>
      <div className="fleet-caption">
        {percent === null ? <p>{t('No vehicle positions received in the last 5 minutes.')}</p> : <>
          <span>{t('Trip match rate')}</span>
          <div className="fleet-meter" aria-hidden="true"><div style={{ width: `${percent * 100}%` }} /></div>
          <strong>{percent.toLocaleString(locale(), { style: 'percent', maximumFractionDigits: 1 })}</strong>
        </>}
      </div>
    </section>
  )
}

export function RealtimeEditor({ initialUrl, ...props }: EditorProps & { initialUrl: string | null }) {
  const { api, feedId, onUnauthorized } = props
  const [state, setState] = useState<AdminRealtimeState | null>(null)
  const [updated, setUpdated] = useState<Date | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [routes, setRoutes] = useState<AdminRoute[] | null>(null)
  const [routeError, setRouteError] = useState(false)
  const [revision, setRevision] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const refresh = () => {
    setRefreshing(true)
    setRevision(n => n + 1)
  }

  useEffect(() => {
    if (routes) return
    let current = true
    api.routes(feedId).then(loaded => {
      if (!current) return
      setRoutes(loaded)
      setRouteError(false)
    }, failure => {
      if (!current) return
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setRouteError(true)
    })
    return () => { current = false }
  }, [api, feedId, routes, revision, onUnauthorized])

  useEffect(() => {
    let current = true
    let pending = false
    async function load() {
      if (pending || document.hidden) return
      pending = true
      try {
        const next = await api.serviceAlerts(feedId)
        if (!current) return
        setState(next)
        setUpdated(new Date())
        setError(null)
      } catch (failure) {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else setError(failure instanceof AdminError ? failure.message : t('Live data could not be refreshed.'))
      } finally {
        pending = false
        if (current) setRefreshing(false)
      }
    }
    void load()
    const timer = window.setInterval(load, 30_000)
    document.addEventListener('visibilitychange', load)
    return () => {
      current = false
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', load)
    }
  }, [api, feedId, revision, onUnauthorized])

  return (
    <section className="transit-screen live-screen" aria-label={t('Live data')}>
      <div className="transit-header">
        <h2>{t('Live data')}</h2>
        <div className="live-refresh">
          {updated && <span>{t('Last updated: {date}', { date: updated.toLocaleTimeString(locale()) })}</span>}
          <button className="secondary" type="button" disabled={refreshing} onClick={refresh}>
            <RefreshCw size={15} aria-hidden="true" />{refreshing ? t('Loading…') : t('Refresh')}
          </button>
        </div>
      </div>
      {error && <p className="notice" role="alert">{error} {updated && t('Showing the last successful update.')}</p>}
      {routeError && <p className="notice" role="alert">{t('Lines could not be loaded. Refresh to choose a line for the alert.')}</p>}
      {!state && !error && <p className="muted" role="status">{t('Loading…')}</p>}
      {state && <FleetSummary active={state.activeVehicles} matched={state.matchedVehicles} />}
      {(state || error) && (
        <div className="live-workspace">
          {state && <PassengerAlerts {...props} alerts={state.alerts} routes={routes} onChanged={refresh} />}
          <LiveConnections {...props} initialUrl={initialUrl} hasKey={state?.hasVehicleKey}
            onKey={() => {
              setState(previous => previous && { ...previous, hasVehicleKey: true })
              refresh()
            }} />
        </div>
      )}
    </section>
  )
}
