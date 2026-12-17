import { t } from '../i18n'
import { LngLatBounds, Map as MapLibreMap, Marker, NavigationControl } from 'maplibre-gl'
import { useEffect, useRef, useState } from 'react'
import { validPosition } from '../format'
import { basemap, useBasemap } from '../mapSetup'

// Keep editing and search usable when WebGL or the tile provider is unavailable.
function openMap(options: ConstructorParameters<typeof MapLibreMap>[0], unavailable: (failed: boolean) => void) {
  try {
    const instance = new MapLibreMap(options)
    instance.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    instance.on('error', () => {
      if (!instance.isStyleLoaded() && !instance.getStyle()?.layers?.length) unavailable(true)
    })
    instance.on('load', () => unavailable(false))
    return instance
  } catch {
    unavailable(true)
    return null
  }
}

type Props = {
  latitude: number
  longitude: number
  onMove: (latitude: number, longitude: number) => void
  zoom?: number
  /** Where the map opens while the position is still empty; the pin appears once there is one. */
  center?: [number, number]
}

/** A small map whose pin can be dragged or moved by clicking; the form's fields remain the keyboard way. */
export function StopMap({ latitude, longitude, onMove, zoom = 16, center }: Props) {
  const [failed, setFailed] = useState(false)
  const placed = validPosition({ latitude, longitude })
  const position: [number, number] = placed ? [longitude, latitude] : center ?? [0, 0]
  const container = useRef<HTMLDivElement>(null)
  const marker = useRef<Marker | null>(null)
  const map = useRef<MapLibreMap | null>(null)
  const moved = useRef(onMove)
  useBasemap(map)

  useEffect(() => {
    moved.current = onMove
  })

  // Created once per stop (the parent sets a key); later coordinate changes only move the pin.
  useEffect(() => {
    const instance = openMap({ container: container.current!, style: basemap(), attributionControl: { compact: true }, center: position, zoom }, setFailed)
    if (!instance) return
    const pin = new Marker({ draggable: true, color: '#1D4ED8' }).setLngLat(position)
    if (placed) pin.addTo(instance)
    pin.on('dragend', () => {
      const position = pin.getLngLat()
      moved.current(position.lat, position.lng)
    })
    instance.on('click', (event) => moved.current(event.lngLat.lat, event.lngLat.lng))
    map.current = instance
    marker.current = pin
    return () => {
      map.current = null
      marker.current = null
      instance.remove()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!marker.current || !map.current) return
    if (!placed) {
      marker.current.remove()
      return
    }
    if (!map.current.getBounds().contains([longitude, latitude])) map.current.jumpTo({ center: [longitude, latitude] })
    marker.current.setLngLat([longitude, latitude])
    if (!marker.current.getElement().isConnected) marker.current.addTo(map.current)
  }, [placed, latitude, longitude])

  return <>
    <div ref={container} hidden={failed} className="stop-map" role="application" aria-label={t('Stop position map')} />
    {failed && <p className="notice" role="status">{t('Map unavailable. You can still enter coordinates.')}</p>}
  </>
}

/** Shows where a file's stops fall. The city stays in view, so that stops placed far away are plain to see. */
export function StopsPreviewMap({ stops, center, onSelect }: {
  stops: { latitude: number; longitude: number; name: string; code?: string | null }[]
  center: [number, number] | null
  onSelect?: (index: number) => void
}) {
  const [failed, setFailed] = useState(false)
  const select = useRef(onSelect)
  useEffect(() => { select.current = onSelect })
  const container = useRef<HTMLDivElement>(null)
  const map = useRef<MapLibreMap | null>(null)
  useBasemap(map)

  useEffect(() => {
    if (stops.length === 0) return
    const points = stops.map((stop): [number, number] => [stop.longitude, stop.latitude])
    const bounds = (center ? [...points, center] : points).reduce((box, point) => box.extend(point), new LngLatBounds(points[0], points[0]))
    const instance = openMap({ container: container.current!, style: basemap(), attributionControl: { compact: true }, bounds, fitBoundsOptions: { padding: 42, maxZoom: 16 } }, setFailed)
    if (!instance) return
    // The browser shows at most one page of keyboard-accessible markers. File imports can contain thousands of points.
    if (select.current) {
      points.forEach((coordinates, index) => {
        const stop = stops[index]
        const button = document.createElement('button')
        button.type = 'button'
        button.className = 'stop-dot'
        button.title = [stop.name || t('Unnamed stop'), stop.code].filter(Boolean).join(' · ')
        button.setAttribute('aria-label', button.title)
        button.addEventListener('click', () => select.current?.(index))
        new Marker({ element: button }).setLngLat(coordinates).addTo(instance)
      })
    } else instance.on('load', () => {
      instance.addSource('stops', {
        type: 'geojson',
        data: { type: 'FeatureCollection', features: points.map((coordinates) => ({ type: 'Feature', properties: {}, geometry: { type: 'Point', coordinates } })) },
      })
      instance.addLayer({ id: 'stops', type: 'circle', source: 'stops', paint: { 'circle-radius': 5, 'circle-color': '#1D4ED8', 'circle-stroke-color': '#ffffff', 'circle-stroke-width': 1.5 } })
    })
    map.current = instance
    return () => {
      map.current = null
      instance.remove()
    }
  }, [stops, center])

  return <>
    <div ref={container} hidden={failed} className={onSelect ? 'stop-map page-map' : 'stop-map import-map'} role={onSelect ? 'group' : 'img'}
      aria-label={onSelect ? t('Stop map') : t('Map of the stops to be added')} />
    {failed && <p className="notice" role="status">{t('Map unavailable. The stop list is still accessible.')}</p>}
  </>
}
