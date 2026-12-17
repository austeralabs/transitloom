import { LoadError } from './LoadError'
import { useEffect, useState, type FormEvent } from 'react'
import { t } from '../i18n'
import type { AdminApi, AgencyInfo } from './adminApi'
import { useLeaveWarning } from './useLeaveWarning'
import { Feedback, useRunner } from './FeedEditors'

export const browserTimeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone
const TIME_ZONES = Intl.supportedValuesOf('timeZone')

export function AgencyAddressFields({ url, timeZone, onUrl, onTimeZone }: { url: string; timeZone: string; onUrl: (url: string) => void; onTimeZone: (zone: string) => void }) {
  return (
    <>
      <label className="field"><span>{t('Agency website')}</span><input type="url" value={url} required placeholder="https://" autoComplete="off" onChange={(event) => onUrl(event.target.value)} /></label>
      <label className="field"><span>{t('Time zone')}</span><input value={timeZone} required list="time-zones" autoComplete="off" onChange={(event) => onTimeZone(event.target.value)} /></label>
      <datalist id="time-zones">{TIME_ZONES.map((zone) => <option key={zone} value={zone} />)}</datalist>
    </>
  )
}

/** What riders and Google see as the operator of this data. */
export function AgencyForm({ api, feedId, onChanged, onUnauthorized }: { api: AdminApi; feedId: string; onChanged: () => void; onUnauthorized: () => void }) {
  const [agency, setAgency] = useState<AgencyInfo | null>(null)
  const [saved, setSaved] = useState<AgencyInfo | null>(null)
  const [attempt, setAttempt] = useState(0)
  const dirty = agency !== null && saved !== null && (Object.keys(agency) as (keyof AgencyInfo)[]).some(key => (agency[key] ?? '') !== (saved[key] ?? ''))
  useLeaveWarning(dirty)
  const { message, busy, run } = useRunner(onUnauthorized)

  useEffect(() => {
    void run(async () => {
      const initial = await api.agency(feedId)
      setAgency(initial)
      setSaved(initial)
    })
    // run changes on every render; the form loads once per feed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, feedId, attempt])

  function submit(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      await api.saveAgency(feedId, agency!)
      setSaved(agency)
      onChanged()
    }, t('Agency details saved. Publish to reach riders.'))
  }

  if (!agency) return message ? <LoadError message={message.text} retry={() => setAttempt(attempt + 1)} /> : <p role="status">{t('Loading…')}</p>
  const set = (change: Partial<AgencyInfo>) => setAgency({ ...agency, ...change })
  return (
    <form className="editor-card" aria-label={t('Agency details')} onSubmit={submit}>
      <label className="field"><span>{t('Organization name')}</span><input value={agency.name ?? ''} required maxLength={200} autoComplete="off" onChange={(event) => set({ name: event.target.value })} /></label>
      <AgencyAddressFields url={agency.url ?? ''} timeZone={agency.timeZone ?? ''} onUrl={(url) => set({ url })} onTimeZone={(timeZone) => set({ timeZone })} />
      <div className="form-row">
        <label className="field"><span>{t('Phone (optional)')}</span><input type="tel" value={agency.phone ?? ''} autoComplete="off" onChange={(event) => set({ phone: event.target.value })} /></label>
        <label className="field"><span>{t('Language code (optional)')}</span><input value={agency.language ?? ''} maxLength={12} placeholder="en" autoComplete="off" onChange={(event) => set({ language: event.target.value })} /></label>
      </div>
      <Feedback message={message} />
      <div><button type="submit" className="secondary" disabled={busy || !dirty}>{t('Save')}</button></div>
    </form>
  )
}
