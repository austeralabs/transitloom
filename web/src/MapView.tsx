import { t } from './i18n'
import { LngLatBounds, Map as MapLibreMap, Marker, NavigationControl, type GeoJSONSource } from 'maplibre-gl'
import { useEffect, useRef, useState } from 'react'
import type { Coordinate, Info, Itinerary } from './api'
import { modeColors } from './format'
import { basemap, reducedMotion, useBasemap } from './mapSetup'
import { decodePolyline } from './polyline'

function toLngLat(coordinate: Coordinate): [number, number] {
  return [coordinate.longitude, coordinate.latitude]
}

/** The planner card floats over the map on wide screens, so the map centers on the part left visible. */
function coverPadding(instance: MapLibreMap) {
  const wide = instance.getContainer().clientWidth >= 768
  instance.setPadding(wide ? { top: 0, right: 0, bottom: 0, left: 452 } : { top: 0, right: 0, bottom: 16, left: 0 })
}

function createPin(kind: 'from' | 'to', label: string) {
  const element = document.createElement('div')
  element.className = `pin pin-${kind}`
  element.setAttribute('role', 'img')
  element.setAttribute('aria-label', label)
  element.textContent = kind === 'from' ? 'A' : 'B'
  return element
}

type Props = {
  info: Info
  from: Coordinate | null
  to: Coordinate | null
  itinerary: Itinerary | null
  focusPoint: Coordinate | null
  onPick: (coordinate: Coordinate) => void
  onMove: (kind: 'from' | 'to', coordinate: Coordinate) => void
}

export function MapView({ info, from, to, itinerary, focusPoint, onPick, onMove }: Props) {
  const container = useRef<HTMLDivElement>(null)
  const map = useRef<MapLibreMap | null>(null)
  const pins = useRef<Partial<Record<'from' | 'to', Marker>>>({})
  const callbacks = useRef({ onPick, onMove })
  const routeBounds = useRef<LngLatBounds | null>(null)
  const [ready, setReady] = useState(false)
  const [drawn, setDrawn] = useState(false)
  useBasemap(map)

  useEffect(() => {
    callbacks.current = { onPick, onMove }
  })

  useEffect(() => {
    const instance = new MapLibreMap({
      container: container.current!,
      style: basemap(),
      center: toLngLat(info.map),
      zoom: info.map.zoom,
    })
    instance.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    // The first tiles take a moment on a slow connection; until they are drawn the page says so.
    instance.once('idle', () => setDrawn(true))
    instance.on('click', (event) => callbacks.current.onPick({ latitude: event.lngLat.lat, longitude: event.lngLat.lng }))
    // Rotating a phone changes the map's size, which would otherwise leave the route out of view.
    coverPadding(instance)
    instance.on('resize', () => {
      coverPadding(instance)
      if (routeBounds.current) instance.fitBounds(routeBounds.current, { padding: 56, maxZoom: 15, duration: 0 })
    })
    instance.on('load', () => {
      instance.addSource('route', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } })
      instance.addLayer({
        id: 'route-casing',
        type: 'line',
        source: 'route',
        filter: ['!=', ['get', 'mode'], 'walk'],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': '#FFFFFF', 'line-width': 9 },
      })
      instance.addLayer({
        id: 'route-transit',
        type: 'line',
        source: 'route',
        filter: ['!=', ['get', 'mode'], 'walk'],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': ['get', 'color'], 'line-width': 5 },
      })
      instance.addLayer({
        id: 'route-walk',
        type: 'line',
        source: 'route',
        filter: ['==', ['get', 'mode'], 'walk'],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': ['get', 'color'], 'line-width': 4, 'line-dasharray': [0.5, 2] },
      })
      setReady(true)
    })
    map.current = instance
    return () => {
      setReady(false)
      map.current = null
      pins.current = {}
      instance.remove()
    }
  }, [info.map])

  useEffect(() => {
    const instance = map.current
    if (!instance) return
    for (const [kind, coordinate, label] of [
      ['from', from, t('Start point')],
      ['to', to, t('End point')],
    ] as const) {
      const pin = pins.current[kind]
      if (!coordinate) {
        pin?.remove()
        delete pins.current[kind]
      } else if (pin) {
        pin.setLngLat(toLngLat(coordinate))
      } else {
        const marker = new Marker({ element: createPin(kind, label), draggable: true })
          .setLngLat(toLngLat(coordinate))
          .addTo(instance)
        marker.on('dragend', () => {
          const position = marker.getLngLat()
          callbacks.current.onMove(kind, { latitude: position.lat, longitude: position.lng })
        })
        pins.current[kind] = marker
      }
    }
  }, [from, to, ready])

  useEffect(() => {
    const instance = map.current
    if (!instance || !ready || !focusPoint) return
    instance.easeTo({ center: toLngLat(focusPoint), zoom: Math.max(instance.getZoom(), 14), duration: reducedMotion() ? 0 : 400 })
  }, [focusPoint, ready])

  useEffect(() => {
    const instance = map.current
    if (!instance || !ready) return
    const legs = (itinerary?.legs ?? []).map((leg) => ({
      mode: leg.mode,
      points: decodePolyline(leg.geometry.polyline, leg.geometry.precision),
    }))
    ;(instance.getSource('route') as GeoJSONSource | undefined)?.setData({
      type: 'FeatureCollection',
      features: legs.map((leg) => ({
        type: 'Feature',
        properties: { mode: leg.mode, color: modeColors[leg.mode] ?? modeColors.other },
        geometry: { type: 'LineString', coordinates: leg.points },
      })),
    })

    // Without a route, still show both chosen points so the user can see why none was found.
    const routePoints = legs.flatMap((leg) => leg.points)
    const points = routePoints.length > 1 || !from || !to ? routePoints : [toLngLat(from), toLngLat(to)]
    routeBounds.current = points.length > 1 ? points.reduce((box, point) => box.extend(point), new LngLatBounds(points[0], points[0])) : null
    if (routeBounds.current) {
      instance.fitBounds(routeBounds.current, { padding: 56, maxZoom: 15, duration: reducedMotion() ? 0 : 400 })
    }
  }, [itinerary, from, to, ready])

  return (
    <>
      <div ref={container} className="map" role="application" aria-label={t('Route map. Click to choose points.')} />
      {!drawn && <p className="map-loading" role="status">{t('Loading the map…')}</p>}
    </>
  )
}
