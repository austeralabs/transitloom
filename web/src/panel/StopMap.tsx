import { t } from '../i18n'
import { LngLatBounds, Map as MapLibreMap, Marker, NavigationControl } from 'maplibre-gl'
import { useEffect, useRef } from 'react'
import { basemap, useBasemap } from '../mapSetup'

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
  const placed = Number.isFinite(latitude) && Number.isFinite(longitude) && Math.abs(latitude) <= 90 && Math.abs(longitude) <= 180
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
    const instance = new MapLibreMap({ container: container.current!, style: basemap(), attributionControl: { compact: true }, center: position, zoom })
    instance.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    const pin = new Marker({ draggable: true, color: '#1D4ED8' }).setLngLat(position)
    if (placed) pin.addTo(instance)
    pin.on('dragend', () => {
      const position = pin.getLngLat()
      moved.current(position.lat, position.lng)
    })
    instance.on('click', (event) => moved.current(event.lngLat.lat, event.lngLat.lng))
    map.current = instance
    marker.current = pin
    return () => instance.remove()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!placed || !marker.current || !map.current) return
    marker.current.setLngLat([longitude, latitude])
    if (!marker.current.getElement().isConnected) marker.current.addTo(map.current)
  }, [placed, latitude, longitude])

  return <div ref={container} className="stop-map" role="application" aria-label={t('Stop position map')} />
}

/** Shows where a file's stops fall. The city stays in view, so that stops placed far away are plain to see. */
export function StopsPreviewMap({ stops, center }: { stops: { latitude: number; longitude: number }[]; center: [number, number] | null }) {
  const container = useRef<HTMLDivElement>(null)
  const map = useRef<MapLibreMap | null>(null)
  useBasemap(map)

  useEffect(() => {
    if (stops.length === 0) return
    const points = stops.map((stop): [number, number] => [stop.longitude, stop.latitude])
    const bounds = (center ? [...points, center] : points).reduce((box, point) => box.extend(point), new LngLatBounds(points[0], points[0]))
    const instance = new MapLibreMap({ container: container.current!, style: basemap(), attributionControl: { compact: true }, bounds, fitBoundsOptions: { padding: 32, maxZoom: 14 } })
    instance.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    instance.on('load', () => {
      instance.addSource('stops', {
        type: 'geojson',
        data: { type: 'FeatureCollection', features: points.map((coordinates) => ({ type: 'Feature', properties: {}, geometry: { type: 'Point', coordinates } })) },
      })
      instance.addLayer({ id: 'stops', type: 'circle', source: 'stops', paint: { 'circle-radius': 5, 'circle-color': '#1D4ED8', 'circle-stroke-color': '#ffffff', 'circle-stroke-width': 1.5 } })
    })
    map.current = instance
    return () => instance.remove()
  }, [stops, center])

  return <div ref={container} className="stop-map import-map" role="img" aria-label={t('Map of the stops to be added')} />
}
