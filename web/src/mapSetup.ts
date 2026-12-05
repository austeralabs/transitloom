import { setWorkerUrl, type Map as MapLibreMap, type StyleSpecification } from 'maplibre-gl'
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url'
import { useEffect, useRef, type RefObject } from 'react'
import { getTheme, useTheme } from './theme'

// MapLibre looks for its worker next to its own file, which a bundled build does not keep.
setWorkerUrl(workerUrl)

// shortcut: a free public basemap, self-host tiles before production so a city does not depend on a third party.
const BASEMAPS = { light: 'https://tiles.openfreemap.org/styles/liberty', dark: 'https://tiles.openfreemap.org/styles/dark' }

export const basemap = () => BASEMAPS[getTheme()]

/** Swaps the base map when the theme changes, and keeps the sources and layers the page drew over it. */
export function useBasemap(map: RefObject<MapLibreMap | null>) {
  const theme = useTheme()
  const applied = useRef(theme)
  useEffect(() => {
    if (applied.current === theme) return
    applied.current = theme
    map.current?.setStyle(BASEMAPS[theme], {
      transformStyle: (previous, next): StyleSpecification => {
        if (!previous) return next
        const own = Object.keys(previous.sources).filter((id) => !(id in next.sources))
        return {
          ...next,
          sources: { ...next.sources, ...Object.fromEntries(own.map((id) => [id, previous.sources[id]])) },
          layers: [...next.layers, ...previous.layers.filter((layer) => 'source' in layer && own.includes(layer.source))],
        }
      },
    })
  }, [theme, map])
}

export const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches
