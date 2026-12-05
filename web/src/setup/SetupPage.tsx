import { locale, serverText, t, msg, useLang } from '../i18n'
import { useEffect, useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'
import { StopMap } from '../panel/StopMap'
import { COUNTRY_CODES } from './countries'

type MapStatus = { state: 'missing' | 'downloading' | 'extracting' | 'ready' | 'failed'; downloadedBytes: number; totalBytes: number | null; error: string | null }
type SetupStatus = { cityCreated: boolean; accountCreated: boolean; map: MapStatus }
type Place = { name: string; label: string; latitude: number; longitude: number }

const GENERIC_ERROR = msg('The action could not be completed. Please try again.')
const NETWORK_ERROR = msg('Could not connect. Check your internet connection and try again.')
const JSON_HEADERS = { 'Content-Type': 'application/json' }
const MIN_PASSWORD = 12

/** The wizard answers 401 or 404 when its token is wrong or it is finished. */
class Closed extends Error {}

async function send(token: string, path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers)
  headers.set('X-Setup-Token', token)
  const response = await fetch(path, { ...init, headers })
  if (response.status === 401 || response.status === 404) throw new Closed()
  return response
}

async function failureOf(response: Response): Promise<string> {
  const body: { error?: string } | null = await response.json().catch(() => null)
  return body?.error ? serverText(body.error) : t(GENERIC_ERROR)
}

export function SetupPage({ token }: { token: string | null }) {
  useLang()
  useEffect(() => {
    document.title = t('Transitloom Setup')
  })
  const [closed, setClosed] = useState(token === null)
  const [status, setStatus] = useState<SetupStatus | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [mapUrl, setMapUrl] = useState<string | undefined>(undefined)
  const preparing = status !== null && (status.map.state === 'downloading' || status.map.state === 'extracting')

  async function refresh() {
    if (token === null) return
    try {
      const response = await send(token, '/setup/v1/status')
      if (response.ok) {
        setStatus(await response.json())
        setLoadError(null)
      } else {
        setLoadError(t(GENERIC_ERROR))
      }
    } catch (failure) {
      if (failure instanceof Closed) setClosed(true)
      else setLoadError(t(NETWORK_ERROR))
    }
  }

  useEffect(() => {
    void refresh()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token])

  // Only while the map is being made: the timer stops at ready or failed, or on leaving the page.
  useEffect(() => {
    if (!preparing) return
    const timer = window.setInterval(() => void refresh(), 3000)
    return () => window.clearInterval(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [preparing])

  if (closed || token === null) {
    return (
      <Shell>
        <p role="alert" className="form-error">{t('The setup link is invalid, or setup is finished.')}</p>
        <a className="secondary" href="/panel.html">{t('Go to the data panel')}</a>
      </Shell>
    )
  }

  if (status === null) {
    return <Shell>{loadError ? <p role="alert" className="form-error">{loadError}</p> : <p>{t('Loading setup status.')}</p>}</Shell>
  }

  return (
    <Shell>
      <h1>{t('Setup')}</h1>
      {!status.cityCreated && <CityStep token={token} onCreated={(url) => { setMapUrl(url); void refresh() }} onClosed={() => setClosed(true)} />}
      {status.cityCreated && !status.accountCreated && <AccountStep token={token} onCreated={() => void refresh()} onClosed={() => setClosed(true)} />}
      {status.cityCreated && status.accountCreated && <FinishStep token={token} ready={status.map.state === 'ready'} onClosed={() => setClosed(true)} />}
      {status.cityCreated && <MapLine token={token} map={status.map} mapUrl={mapUrl} onChanged={() => void refresh()} onClosed={() => setClosed(true)} />}
    </Shell>
  )
}

function Shell({ children }: { children: ReactNode }) {
  return (
    <main className="login">
      <div className="login-card setup-card">
        <div className="brand">
          <Logo size={40} />
          <p>Transitloom</p>
          <Preferences />
        </div>
        {children}
      </div>
    </main>
  )
}

function browserRegion(): string {
  try {
    return new Intl.Locale(navigator.language).region ?? ''
  } catch {
    return ''
  }
}

function CityStep({ token, onCreated, onClosed }: { token: string; onCreated: (mapUrl: string | undefined) => void; onClosed: () => void }) {
  const [country, setCountry] = useState(browserRegion)
  const [query, setQuery] = useState('')
  const [places, setPlaces] = useState<Place[] | null>(null)
  const [city, setCity] = useState('')
  const [point, setPoint] = useState<{ latitude: number; longitude: number } | null>(null)
  const [manual, setManual] = useState(false)
  const [mapUrl, setMapUrl] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const lang = locale()
  const countries = useMemo(() => {
    const names = new Intl.DisplayNames([locale()], { type: 'region' })
    return COUNTRY_CODES.map((code) => ({ code, name: names.of(code) ?? code })).sort((a, b) => a.name.localeCompare(b.name, lang))
  }, [lang])

  async function run(action: () => Promise<void>) {
    setBusy(true)
    setError(null)
    try {
      await action()
    } catch (failure) {
      if (failure instanceof Closed) onClosed()
      else setError(t(NETWORK_ERROR))
    } finally {
      setBusy(false)
    }
  }

  function search(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      const response = await send(token, `/setup/v1/places?country=${country}&q=${encodeURIComponent(query.trim())}`)
      if (!response.ok) {
        setError(await failureOf(response))
        return
      }
      setPlaces(await response.json())
    })
  }

  function create() {
    if (!point) return
    void run(async () => {
      const address = mapUrl.trim() || undefined
      const response = await send(token, '/setup/v1/city', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify({ city: city.trim(), latitude: point.latitude, longitude: point.longitude, mapUrl: address }) })
      if (response.ok) onCreated(address)
      else setError(await failureOf(response))
    })
  }

  return (
    <div className="setup-form">
      <form className="setup-form" onSubmit={search}>
        <label className="field">
          <span>{t('Country')}</span>
          <select value={country} required onChange={(event) => { setCountry(event.target.value); setPlaces(null) }}>
            <option value="">{t('Choose')}</option>
            {countries.map((item) => <option key={item.code} value={item.code}>{item.name}</option>)}
          </select>
        </label>
        <label className="field">
          <span>{t('City')}</span>
          <input type="text" value={query} minLength={2} maxLength={200} required onChange={(event) => setQuery(event.target.value)} />
        </label>
        <button type="submit" className="secondary" disabled={busy}>{t('Find the city')}</button>
      </form>

      {places?.length === 0 && <p role="status">{t('City not found. Try another spelling.')}</p>}
      {places && places.length > 0 && (
        <fieldset className="choice-group">
          <legend>{t('Choose your city')}</legend>
          {places.map((place) => (
            <label key={`${place.latitude},${place.longitude}`} className="check-row">
              <input type="radio" name="place" checked={point?.latitude === place.latitude && point?.longitude === place.longitude} onChange={() => { setCity(place.name); setPoint(place) }} />
              <span>{place.label}</span>
            </label>
          ))}
        </fieldset>
      )}

      {point && (
        <StopMap zoom={10} latitude={point.latitude} longitude={point.longitude} onMove={(latitude, longitude) => setPoint({ latitude, longitude })} />
      )}
      <small className="muted">{t('City search and maps use OpenStreetMap data.')}</small>

      <details open={manual} onToggle={(event) => setManual(event.currentTarget.open)}>
        <summary>{t('Advanced')}</summary>
        <label className="field">
          <span>{t('City name')}</span>
          <input type="text" value={city} maxLength={200} onChange={(event) => setCity(event.target.value)} />
        </label>
        <div className="form-row">
          <label className="field">
            <span>{t('Latitude')}</span>
            <input type="number" inputMode="decimal" step="any" value={point?.latitude ?? ''} onChange={(event) => setPoint({ latitude: Number(event.target.value), longitude: point?.longitude ?? 0 })} />
          </label>
          <label className="field">
            <span>{t('Longitude')}</span>
            <input type="number" inputMode="decimal" step="any" value={point?.longitude ?? ''} onChange={(event) => setPoint({ latitude: point?.latitude ?? 0, longitude: Number(event.target.value) })} />
          </label>
        </div>
        <label className="field">
          <span>{t('Map file address')}</span>
          <input type="url" value={mapUrl} aria-describedby="map-help" onChange={(event) => setMapUrl(event.target.value)} />
          <small id="map-help">{t('Leave empty and your city’s region is chosen for you.')}</small>
        </label>
      </details>

      {error && <p role="alert" className="form-error">{error}</p>}
      <button type="button" className="primary" onClick={create} disabled={busy || !point || city.trim() === ''}>{busy ? t('Creating') : t('Start the setup')}</button>
    </div>
  )
}

function AccountStep({ token, onCreated, onClosed }: { token: string; onCreated: () => void; onClosed: () => void }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (password !== repeat) {
      setError(t('The passwords do not match.'))
      return
    }
    setBusy(true)
    setError(null)
    try {
      const response = await send(token, '/setup/v1/account', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify({ email: email.trim(), password }) })
      if (!response.ok) {
        setError(await failureOf(response))
        return
      }
      // Signs in here, so that the panel opens without asking for what was just typed.
      await fetch('/admin/v1/login', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify({ email: email.trim(), password }) }).catch(() => null)
      onCreated()
    } catch (failure) {
      if (failure instanceof Closed) onClosed()
      else setError(t(NETWORK_ERROR))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="setup-form" onSubmit={submit}>
      <p>{t('The map is being prepared. Create your administrator account meanwhile.')}</p>
      <label className="field">
        <span>{t('Email')}</span>
        <input type="email" value={email} maxLength={254} autoComplete="email" required onChange={(event) => setEmail(event.target.value)} />
      </label>
      <label className="field">
        <span>{t('Password')}</span>
        <input type="password" value={password} minLength={MIN_PASSWORD} autoComplete="new-password" required onChange={(event) => setPassword(event.target.value)} />
      </label>
      <label className="field">
        <span>{t('Password (again)')}</span>
        <input type="password" value={repeat} minLength={MIN_PASSWORD} autoComplete="new-password" required onChange={(event) => setRepeat(event.target.value)} />
      </label>
      {error && <p role="alert" className="form-error">{error}</p>}
      <button type="submit" className="primary" disabled={busy}>{busy ? t('Creating') : t('Create the account')}</button>
    </form>
  )
}

/** Closes the wizard and opens the panel as soon as the map is ready. */
function FinishStep({ token, ready, onClosed }: { token: string; ready: boolean; onClosed: () => void }) {
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!ready) return
    send(token, '/setup/v1/finish', { method: 'POST' })
      .then(async (response) => {
        if (response.ok) window.location.replace('/panel.html')
        else setError(await failureOf(response))
      })
      .catch((failure) => {
        if (failure instanceof Closed) onClosed()
        else setError(t(NETWORK_ERROR))
      })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready, token])

  return error ? <p role="alert" className="form-error">{error}</p> : <p role="status">{ready ? t('Opening the panel') : t('Your account is ready. The panel opens when the map is done.')}</p>
}

function MapLine({ token, map, mapUrl, onChanged, onClosed }: { token: string; map: MapStatus; mapUrl: string | undefined; onChanged: () => void; onClosed: () => void }) {
  const [retrying, setRetrying] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const canRetry = map.state === 'failed' || map.state === 'missing'

  async function retry() {
    setRetrying(true)
    setError(null)
    try {
      const response = await send(token, '/setup/v1/map', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify({ mapUrl }) })
      if (response.ok) onChanged()
      else setError(await failureOf(response))
    } catch (failure) {
      if (failure instanceof Closed) onClosed()
      else setError(t(NETWORK_ERROR))
    } finally {
      setRetrying(false)
    }
  }

  return (
    <div className="setup-form">
      <p role="status">{mapText(map)}</p>
      {canRetry && <button type="button" className="secondary" onClick={retry} disabled={retrying}>{t('Try again')}</button>}
      {error && <p role="alert" className="form-error">{error}</p>}
    </div>
  )
}

function mapText(map: MapStatus): string {
  switch (map.state) {
    case 'downloading':
      return map.totalBytes ? t('Downloading the map: {v0} MB / {v1} MB', { v0: megabytes(map.downloadedBytes), v1: megabytes(map.totalBytes) }) : t('Downloading the map: {v0} MB', { v0: megabytes(map.downloadedBytes) })
    case 'extracting':
      return t('Cutting the map to the city')
    case 'ready':
      return t('The map is ready')
    case 'failed':
      return map.error ? serverText(map.error) : t('The map could not be prepared.')
    default:
      return t('The map is not prepared yet.')
  }
}

function megabytes(bytes: number): number {
  return Math.round(bytes / (1024 * 1024))
}
