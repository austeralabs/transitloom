import { t } from './i18n'
export type Coordinate = { latitude: number; longitude: number }

export type Info = {
  name: string
  modes: string[]
  availableModes: string[]
  requestsPerMinute: number
  map: Coordinate & { zoom: number }
  /** True on a self-hosted install without a license. */
}

export type Place = Coordinate & { name: string | null }

export type PlaceMatch = Coordinate & {
  type: 'stop' | 'address' | 'place'
  name: string
  area: string | null
  code?: string
  sign?: string
  modes: string[]
}

export type Leg = {
  mode: string
  departure: string
  arrival: string
  durationSeconds: number
  distanceMeters: number | null
  from: Place
  to: Place
  line: { name: string | null; longName: string | null; headsign: string | null; agency: string | null; carriesCars: boolean; approximate: boolean } | null
  intermediateStops: (Place & { name: string })[]
  geometry: { polyline: string; precision: number }
  /** Whether departure and arrival are live times; the scheduled ones are kept beside them. */
  realtime: boolean
  scheduledDeparture: string
  scheduledArrival: string
  cancelled: boolean
  alerts: { title: string | null; description: string | null }[]
}

export type Itinerary = {
  departure: string
  arrival: string
  durationSeconds: number
  transfers: number
  legs: Leg[]
}

export type Plan = { itineraries: Itinerary[]; direct: Itinerary[] }

/** An error whose message is ready to show to the user. */
export class ApiError extends Error {}

const REQUEST_TIMEOUT_MS = 20_000

/** Gives up on a server that went silent, whose connection would otherwise hang until the browser's own long limit. */
async function fetchWithTimeout(path: string, signal?: AbortSignal) {
  const controller = new AbortController()
  const abort = () => controller.abort()
  signal?.addEventListener('abort', abort)
  const timer = setTimeout(abort, REQUEST_TIMEOUT_MS)
  try {
    return await fetch(path, { signal: controller.signal })
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', abort)
  }
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  let response: Response
  try {
    // Every request here only reads, so one more try is safe, and it reaches another server when this one has just gone down.
    response = await fetchWithTimeout(path, signal).catch((error) => {
      if (signal?.aborted) throw error
      return fetchWithTimeout(path, signal)
    })
    if (response.status === 502) response = await fetchWithTimeout(path, signal)
  } catch (error) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
    throw new ApiError(t('Could not reach the server. Check your connection and try again.'))
  }

  if (response.ok) return (await response.json()) as T
  switch (response.status) {
    case 401:
      throw new ApiError(t('Your session has ended. Sign in again.'))
    case 403:
      throw new ApiError(t('The chosen transit mode is not in this package.'))
    case 429:
      throw new ApiError(t('Too many requests. Try again in {v0} seconds.', { v0: response.headers.get('Retry-After') ?? '10' }))
    case 502:
      throw new ApiError(t('The routing engine is not responding. Try again shortly.'))
    default:
      throw new ApiError(t('Something unexpected went wrong. Try again.'))
  }
}

export const fetchInfo = () => get<Info>('/v1/info')

export const fetchPlaces = (text: string, signal: AbortSignal) =>
  get<{ places: PlaceMatch[] }>(`/v1/places?${new URLSearchParams({ q: text })}`, signal)

export function fetchPlan(from: Coordinate, to: Coordinate, time: Date, modes: string[], signal: AbortSignal) {
  const query = new URLSearchParams({
    from: `${from.latitude},${from.longitude}`,
    to: `${to.latitude},${to.longitude}`,
    time: time.toISOString(),
    modes: modes.join(','),
  })
  return get<Plan>(`/v1/plan?${query}`, signal)
}
