import { useState, type FormEvent } from 'react'
import { Megaphone, Plus, Send } from 'lucide-react'
import { locale, msg, t } from '../i18n'
import { toLocalInput } from '../format'
import type { AdminRoute, AdminServiceAlert } from './adminApi'
import { useConfirm } from './Dialog'
import { Feedback, useRunner, type EditorProps } from './FeedEditors'
import { useLeaveWarning } from './useLeaveWarning'

const ALERT_EFFECTS: Record<string, string> = {
  delays: msg('Delays'),
  detour: msg('Detour'),
  no_service: msg('No service'),
  modified_service: msg('Modified service'),
}

const alertTimeFormat = () => new Intl.DateTimeFormat(locale(), { dateStyle: 'short', timeStyle: 'short' })

type Props = EditorProps & { routes: AdminRoute[] | null; alerts: AdminServiceAlert[] }

export function PassengerAlerts({ alerts, ...props }: Props) {
  const { api, feedId, onUnauthorized, onChanged, routes } = props
  const [adding, setAdding] = useState(false)
  const { confirm, dialog } = useConfirm()
  const { message, setMessage, busy, run } = useRunner(onUnauthorized)
  const routeNames = new Map(routes?.map(route => [route.id, [route.shortName, route.longName].filter(Boolean).join(' · ') || route.id]))

  async function removeAlert(alert: AdminServiceAlert) {
    const yes = await confirm({ title: t('End this alert?'), body: t('Riders will no longer see “{title}”.', { title: alert.title }), action: t('End alert'), danger: true })
    if (yes) void run(async () => {
      await api.removeServiceAlert(feedId, alert.id)
      onChanged()
    }, t('Alert removed.'))
  }

  return (
    <section className="record-card passenger-alerts">
      {dialog}
      <div className="live-heading">
        <h3><Megaphone size={18} aria-hidden="true" />{t('Passenger alerts')}<span className="badge">{alerts.length}</span></h3>
        {!adding && <button type="button" className="primary" disabled={busy} onClick={() => setAdding(true)}><Plus size={16} aria-hidden="true" />{t('New alert')}</button>}
      </div>
      {adding ? (
        <AlertForm {...props} routeNames={routeNames} onCancel={() => setAdding(false)} onChanged={() => {
          setAdding(false)
          setMessage({ kind: 'ok', text: t('Alert published. Riders see it now.') })
          onChanged()
        }} />
      ) : <Feedback message={message} />}
      {!adding && !alerts.length && <div className="no-alerts">
        <strong>{t('No active alerts')}</strong>
        <p className="muted">{t('Use an alert to tell riders about delays, detours or suspended service.')}</p>
      </div>}
      {alerts.length > 0 && (
        <ul className="live-alerts">
          {alerts.map((alert) => {
            const scope = [
              alert.routeId ? t('Line {line}', { line: routeNames.get(alert.routeId) ?? alert.routeId }) : null,
              alert.stopId ? t('Stop {stop}', { stop: alert.stopId }) : null,
            ].filter(Boolean).join(' · ') || t('All lines')
            return (
              <li key={alert.id} className="live-alert-item">
                <div className="live-alert-body">
                  <div className="live-alert-head">
                    <span className={`badge ${alert.effect === 'no_service' ? 'badge-bad' : 'badge-warning'}`}>{t(ALERT_EFFECTS[alert.effect] ?? alert.effect)}</span>
                    <span className="muted">{scope}</span>
                    {alert.endsAt && <span className="muted">· {t('Until {time}', { time: alertTimeFormat().format(new Date(alert.endsAt)) })}</span>}
                  </div>
                  <strong>{alert.title}</strong>
                  {alert.description && <p>{alert.description}</p>}
                  <time className="muted" dateTime={alert.createdAt}>{alertTimeFormat().format(new Date(alert.createdAt))}</time>
                </div>
                <button type="button" className="secondary danger" disabled={busy || adding} onClick={() => void removeAlert(alert)}>
                  {t('End alert')}
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

function AlertForm({ api, feedId, routes, routeNames, onChanged, onCancel, onUnauthorized }: Omit<Props, 'alerts'> & { routeNames: Map<string, string>; onCancel: () => void }) {
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [effect, setEffect] = useState('delays')
  const [routeId, setRouteId] = useState('')
  const [stopId, setStopId] = useState('')
  const [endsAt, setEndsAt] = useState('')
  const [earliest, setEarliest] = useState(() => toLocalInput(new Date()))
  const { message, busy, run } = useRunner(onUnauthorized)
  const { confirm, dialog } = useConfirm()
  const dirty = !!(title || description || routeId || stopId || endsAt || effect !== 'delays')
  useLeaveWarning(dirty)

  async function cancel() {
    if (!dirty || await confirm({ title: t('Discard this alert?'), body: t('The alert has not been published.'), action: t('Discard'), danger: true })) onCancel()
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      await api.addServiceAlert(feedId, {
        title: title.trim(), description: description.trim(), effect,
        routeId: routeId || null, stopId: stopId.trim() || null,
        endsAt: endsAt ? new Date(endsAt).toISOString() : null,
      })
      onChanged()
    })
  }

  return (
    <>
      {dialog}
      <form className="live-alert-form" onSubmit={submit}>
        <div className="form-row">
          <label className="field field-grow">
            <span>{t('Alert title')}</span>
            <input
              value={title}
              maxLength={200}
              required
              placeholder={t('For example: Konak tramway suspended between Alsancak and Halkapınar')}
              onChange={(event) => setTitle(event.target.value)}
            />
          </label>
          <label className="field">
            <span>{t('Effect')}</span>
            <select value={effect} onChange={(event) => setEffect(event.target.value)}>
              {Object.entries(ALERT_EFFECTS).map(([key, label]) => (
                <option key={key} value={key}>{t(label)}</option>
              ))}
            </select>
          </label>
        </div>
        <div className="form-row">
          <label className="field">
            <span>{t('Line (optional)')}</span>
            <select disabled={!routes} value={routeId} onChange={(event) => setRouteId(event.target.value)}>
              <option value="">{t('All lines')}</option>
              {routes?.map((route) => (
                <option key={route.id} value={route.id}>{routeNames.get(route.id)}</option>
              ))}
            </select>
          </label>
          <label className="field">
            <span>{t('Stop ID (optional)')}</span>
            <input value={stopId} maxLength={80} onChange={(event) => setStopId(event.target.value)} />
          </label>
          <label className="field">
            <span>{t('Ends at (optional)')}</span>
            <input type="datetime-local" value={endsAt} min={earliest} onFocus={() => setEarliest(toLocalInput(new Date()))} onChange={(event) => setEndsAt(event.target.value)} />
          </label>
        </div>
        <label className="field">
          <span>{t('Details (optional)')}</span>
          <textarea rows={2} value={description} maxLength={1000} onChange={(event) => setDescription(event.target.value)} />
        </label>
        <p className="muted">{t('Riders see this alert immediately. Leave the end time empty to end it manually.')}</p>
        <Feedback message={message} />
        <div className="card-actions">
          <button type="button" className="secondary" disabled={busy} onClick={() => void cancel()}>{t('Cancel')}</button>
          <button type="submit" className="primary" disabled={busy || !title.trim()}><Send size={15} aria-hidden="true" />{busy ? t('Publishing alert…') : t('Publish alert')}</button>
        </div>
      </form>
    </>
  )
}
