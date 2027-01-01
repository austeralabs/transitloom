import { useState, type FormEvent } from 'react'
import { ChevronDown, Copy, KeyRound, Link2, SatelliteDish, Save } from 'lucide-react'
import { t } from '../i18n'
import { Modal, useConfirm } from './Dialog'
import { Feedback, useRunner, type EditorProps } from './FeedEditors'
import { VehicleSourceConnection, type SourceProps } from './VehicleSourceForm'
import { useLeaveWarning } from './useLeaveWarning'

type Props = EditorProps & SourceProps & { initialUrl: string | null; hasKey?: boolean; onKey: () => void }

export function LiveConnections({ hasKey, onKey, initialUrl, currentSource, onSourceChange, onDenied, ...props }: Props) {
  return (
    <section className="record-card live-connections">
      <div className="live-heading"><h3>{t('Data connections')}</h3></div>
      <VehicleSourceConnection {...props} currentSource={currentSource} onSourceChange={onSourceChange} onDenied={onDenied} />
      {hasKey !== undefined && <details>
        <summary>
          <SatelliteDish size={18} aria-hidden="true" />
          <span>{t('Vehicle GPS bridge')}<small>{hasKey ? t('Vehicle key created') : t('No vehicle key')}</small></span>
          <ChevronDown size={17} aria-hidden="true" />
        </summary>
        <VehicleConnection {...props} hasKey={hasKey} onChanged={onKey} />
      </details>}
      <details key="gtfs">
        <summary>
          <Link2 size={18} aria-hidden="true" />
          <span>{t('External GTFS-RT')}<small>{initialUrl ? t('Address saved') : t('No address')}</small></span>
          <ChevronDown size={17} aria-hidden="true" />
        </summary>
        <FeedAddress {...props} initialUrl={initialUrl} />
      </details>
    </section>
  )
}

function VehicleConnection({ api, feedId, onUnauthorized, hasKey, onChanged }: EditorProps & { hasKey: boolean }) {
  const [vehicleKey, setVehicleKey] = useState<string | null>(null)
  const [copied, setCopied] = useState<boolean | null>(null)
  const { confirm, dialog } = useConfirm()
  const { message, busy, run } = useRunner(onUnauthorized)
  const pushUrl = `${window.location.origin}/v1/realtime/${feedId}/vehicles`
  const sampleJson = JSON.stringify({ vehicles: [{
    id: 'bus-1', latitude: 10.001, longitude: 20.002, line: 'M1', tripId: 'T1',
    startDate: '20270115', startTime: '09:10:00', directionId: 0,
  }] }, null, 2)

  async function createVehicleKey() {
    if (hasKey && !await confirm({
      title: t('Replace the vehicle key?'), body: t('Devices using the current key stop being accepted at once. Enter the new key on every device.'),
      action: t('Replace'), danger: true,
    })) return
    void run(async () => {
      const { key } = await api.createVehicleKey(feedId)
      setCopied(null)
      setVehicleKey(key)
      onChanged()
    })
  }

  async function copy(key: string) {
    try {
      await navigator.clipboard.writeText(key)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="connection-body">
      {dialog}
      <p>{t('Send tripId with every position. If the line runs more than once that day or overlaps a trip from another service day, also send startDate (YYYYMMDD) and the scheduled startTime (HH:MM:SS) from dispatch. Without a verified trip, only the position is shared.')}</p>
      <label className="field">
        <span>{t('Vehicle push address')}</span>
        <input className="mono-input" value={`POST ${pushUrl}`} readOnly onFocus={(event) => event.target.select()} />
      </label>
      <div>
        <p>{t('Send JSON with header X-Vehicle-Key:')}</p>
        <pre className="code-sample">{sampleJson}</pre>
      </div>
      <Feedback message={message} />
      <button type="button" className="secondary" disabled={busy} onClick={() => void createVehicleKey()}><KeyRound size={16} aria-hidden="true" />
        {hasKey ? t('Replace the vehicle key') : t('Create a vehicle key')}
      </button>
      {vehicleKey && (
        <Modal title={t('Vehicle key (shown only now)')} onClose={() => setVehicleKey(null)}>
          <p>{t("The vehicle key only sends positions for this agency. Give it to your vehicles' devices, not to API customers: the city's API key is not accepted here.")}</p>
          <label className="field">
            <span>{t('Vehicle key')}</span>
            <input className="mono-input" value={vehicleKey} readOnly onFocus={event => event.target.select()} />
          </label>
          {copied === false && <p className="form-error" role="alert">{t('Select the key and copy it manually.')}</p>}
          <div className="modal-actions">
            <button type="button" className="secondary" onClick={() => void copy(vehicleKey)}><Copy size={16} aria-hidden="true" />{copied ? t('Copied') : t('Copy')}</button>
            <button type="button" className="primary" onClick={() => setVehicleKey(null)}>{t('OK')}</button>
          </div>
        </Modal>
      )}
    </div>
  )
}

function FeedAddress({ api, feedId, initialUrl, onChanged, onUnauthorized }: EditorProps & { initialUrl: string | null }) {
  const [url, setUrl] = useState(initialUrl ?? '')
  const [savedUrl, setSavedUrl] = useState(url)
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null)
  const { message, busy, run } = useRunner(onUnauthorized)
  useLeaveWarning(url.trim() !== savedUrl)

  function submit(event: FormEvent) {
    event.preventDefault()
    setResult(null)
    void run(async () => {
      const address = url.trim() || null
      const saved = await api.saveRealtime(feedId, address)
      setResult(
        address === null ? { ok: true, text: t('Saved. Riders will see it once published.') }
          : !saved.reachable ? { ok: false, text: t('Saved, but the address is not responding now. Check it.') }
            : !saved.realtime ? { ok: false, text: t('Saved, and the address answers, but what it sends does not look like GTFS-Realtime. Enter the address of the feed itself, not of a web page.') }
              : { ok: true, text: t('Saved. The address sends GTFS-Realtime data.') },
      )
      setUrl(address ?? '')
      setSavedUrl(address ?? '')
      onChanged()
    })
  }

  return (
    <form className="connection-body" onSubmit={submit}>
      <label className="field">
        <span>{t('Live data address')}</span>
        <input type="url" value={url} maxLength={2000} placeholder="https://data.example.org/gtfs-rt/trip-updates" disabled={busy}
          aria-describedby="realtime-help" onChange={event => { setUrl(event.target.value); setResult(null) }} />
      </label>
      <p id="realtime-help">{t('Use the direct TripUpdates URL. Trip IDs must match the published schedule. Clear the field to disconnect at the next publication.')}</p>
      <button type="submit" className="secondary" disabled={busy || (!url.trim() && !savedUrl)}>
        <Save size={16} aria-hidden="true" />{busy ? t('Saving…') : t('Save and check')}
      </button>
      <Feedback message={message} />
      {result && <p role="status" className={result.ok ? 'form-ok' : 'notice'}>{result.text}</p>}
    </form>
  )
}
