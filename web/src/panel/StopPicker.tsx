import { t } from '../i18n'
import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import { LngLatBounds, Map as MapLibreMap, Marker, NavigationControl, type GeoJSONSource } from 'maplibre-gl'
import { useEffect, useRef, useState } from 'react'
import { basemap, useBasemap } from '../mapSetup'
import { AdminError, UnauthorizedError, type AdminApi, type AdminStop } from './adminApi'

export type PickedStop = { id: string; name: string; latitude: number; longitude: number }

type Props = {
  api: AdminApi
  feedId: string
  stops: PickedStop[]
  // A ring: the line is drawn back to the first stop.
  closed?: boolean
  onChange: (stops: PickedStop[]) => void
  onUnauthorized: () => void
}

export const TURKEY: [number, number] = [35, 39]

/** Where the city is, going by the stops of its feeds. */
export async function cityCenter(api: AdminApi): Promise<[number, number]> {
  for (const feed of await api.feeds().catch(() => [])) {
    const { stops } = await api.stops(feed.id, '', 1).catch(() => ({ stops: [] as AdminStop[] }))
    const located = stops.find((stop) => stop.latitude !== null && stop.longitude !== null)
    if (located) return [located.longitude!, located.latitude!]
  }

  return TURKEY
}

/** Lets a person build a line's stops: search the existing ones, or click the map for a new one. */
export function StopPicker({ api, feedId, stops, closed, onChange, onUnauthorized }: Props) {
  const [query, setQuery] = useState('')
  const [results, setResults] = useState<AdminStop[]>([])
  const [point, setPoint] = useState<{ latitude: number; longitude: number } | null>(null)
  const [name, setName] = useState('')
  const [code, setCode] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [center, setCenter] = useState<[number, number] | null>(null)

  useEffect(() => {
    let current = true
    const text = query.trim()
    const timer = window.setTimeout(() => {
      api.stops(feedId, text, 1).then(
        ({ stops: found }) => {
          if (!current) return
          if (text) setResults(found.slice(0, 8))
          const located = found.find((stop) => stop.latitude !== null && stop.longitude !== null)
          if (located) setCenter((known) => known ?? [located.longitude!, located.latitude!])
          else if (!text) void cityCenter(api).then((point) => setCenter((known) => known ?? point))
        },
        (failure) => {
          if (failure instanceof UnauthorizedError) onUnauthorized()
        },
      )
    }, 250)
    return () => {
      current = false
      window.clearTimeout(timer)
    }
  }, [api, feedId, query, onUnauthorized])

  function add(stop: PickedStop) {
    onChange([...stops, stop])
    setQuery('')
    setResults([])
  }

  function move(index: number, step: number) {
    const next = [...stops]
    ;[next[index], next[index + step]] = [next[index + step], next[index]]
    onChange(next)
  }

  async function addNew() {
    if (!point || !name.trim()) return
    setError(null)
    try {
      const { id } = await api.addStop(feedId, { name: name.trim(), code: code.trim(), ...point })
      add({ id, name: name.trim(), ...point })
      setPoint(null)
      setName('')
      setCode('')
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failure instanceof AdminError ? failure.message : t('The stop could not be added.'))
    }
  }

  return (
    <div className="stop-picker">
      <div className="editor-list">
        <div className="place-search">
          <label className="field">
            <span>{t('Search and add stops')}</span>
            <input type="search" value={query} onChange={(event) => setQuery(event.target.value)} />
          </label>
          {results.length > 0 && (
            <ul className="stop-list">
              {results.filter((stop) => stop.latitude !== null && stop.longitude !== null).map((stop) => (
                <li key={stop.id}>
                  <button type="button" className="stop-option" onClick={() => add({ id: stop.id, name: stop.name, latitude: stop.latitude!, longitude: stop.longitude! })}>
                    <span>{stop.name || t('Unnamed stop')}</span>
                    {(!stop.id.startsWith('tl-') || stop.code) && <span className="muted">{[stop.id.startsWith('tl-') ? null : t('Code {id}', { id: stop.id }), stop.code ? t('Sign no. {code}', { code: stop.code }) : null].filter(Boolean).join(' · ')}</span>}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
        <p className="muted">{t('For a stop not on the list, click its place on the map.')}</p>
        {point && (
          <div className="new-stop">
            <div className="form-row form-row-end">
              <label className="field field-grow"><span>{t('Name of the new stop')}</span><input value={name} maxLength={200} autoFocus onChange={(event) => setName(event.target.value)} /></label>
              <label className="field field-short"><span>{t('Sign no. (if any)')}</span><input value={code} maxLength={40} onChange={(event) => setCode(event.target.value)} /></label>
            </div>
            <div className="card-actions">
              <button type="button" className="primary" disabled={!name.trim()} onClick={() => void addNew()}><Plus size={16} aria-hidden="true" />{t('Add the stop')}</button>
              <button type="button" className="secondary" onClick={() => setPoint(null)}>{t('Cancel')}</button>
            </div>
          </div>
        )}
        {error && <p role="alert" className="form-error">{error}</p>}
        {stops.length === 0 && <p className="muted">{t('No stops chosen yet. A line has at least two stops.')}</p>}
        <ol className="picked-stops">
          {stops.map((stop, index) => (
            <li key={`${stop.id}-${index}`}>
              <span className="picked-number" aria-hidden="true">{index + 1}</span>
              <span className="picked-name">{stop.name}</span>
              <button type="button" className="icon-button" aria-label={t('Move {name} up', { name: stop.name })} disabled={index === 0} onClick={() => move(index, -1)}><ArrowUp size={16} aria-hidden="true" /></button>
              <button type="button" className="icon-button" aria-label={t('Move {name} down', { name: stop.name })} disabled={index === stops.length - 1} onClick={() => move(index, 1)}><ArrowDown size={16} aria-hidden="true" /></button>
              <button type="button" className="icon-button" aria-label={t('Remove {name}', { name: stop.name })} onClick={() => onChange(stops.filter((_, i) => i !== index))}><X size={16} aria-hidden="true" /></button>
            </li>
          ))}
        </ol>
      </div>
      {center && <LineMap center={center} stops={stops} closed={closed} pending={point} onPick={setPoint} />}
    </div>
  )
}

function LineMap({ center, stops, closed, pending, onPick }: { center: [number, number]; stops: PickedStop[]; closed?: boolean; pending: { latitude: number; longitude: number } | null; onPick: (point: { latitude: number; longitude: number }) => void }) {
  const container = useRef<HTMLDivElement>(null)
  const map = useRef<MapLibreMap | null>(null)
  const markers = useRef<Marker[]>([])
  const picked = useRef(onPick)
  const [ready, setReady] = useState(false)
  useBasemap(map)

  useEffect(() => {
    picked.current = onPick
  })

  useEffect(() => {
    const instance = new MapLibreMap({ container: container.current!, style: basemap(), attributionControl: { compact: true }, center, zoom: center === TURKEY ? 5 : 12 })
    instance.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    instance.on('click', (event) => picked.current({ latitude: Number(event.lngLat.lat.toFixed(6)), longitude: Number(event.lngLat.lng.toFixed(6)) }))
    instance.on('load', () => {
      instance.addSource('line', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } })
      instance.addLayer({ id: 'line', type: 'line', source: 'line', layout: { 'line-cap': 'round', 'line-join': 'round' }, paint: { 'line-color': '#1D4ED8', 'line-width': 4, 'line-dasharray': [1, 1.5] } })
      setReady(true)
    })
    map.current = instance
    return () => {
      map.current = null
      instance.remove()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    const instance = map.current
    if (!instance || !ready) return
    for (const marker of markers.current) marker.remove()
    markers.current = stops.map((stop, index) => {
      const element = document.createElement('div')
      element.className = 'pin pin-from'
      element.textContent = String(index + 1)
      return new Marker({ element }).setLngLat([stop.longitude, stop.latitude]).addTo(instance)
    })
    if (pending) {
      const element = document.createElement('div')
      element.className = 'pin pin-to'
      element.textContent = '+'
      markers.current.push(new Marker({ element }).setLngLat([pending.longitude, pending.latitude]).addTo(instance))
    }
    ;(instance.getSource('line') as GeoJSONSource | undefined)?.setData({
      type: 'Feature',
      properties: {},
      geometry: { type: 'LineString', coordinates: (closed ? [...stops, ...stops.slice(0, 1)] : stops).map((stop) => [stop.longitude, stop.latitude]) },
    })
    if (stops.length > 1 && !pending) {
      const points = stops.map((stop): [number, number] => [stop.longitude, stop.latitude])
      instance.fitBounds(points.reduce((box, point) => box.extend(point), new LngLatBounds(points[0], points[0])), { padding: 48, maxZoom: 15, duration: 0 })
    }
  }, [stops, closed, pending, ready])

  return <div ref={container} className="stop-map line-map" role="application" aria-label={t('Line map. Click a place for a new stop.')} />
}
