import { useState } from 'react'
import { t } from '../i18n'
import { Command } from './Command'

const departure = '2026-11-03T05:08:00Z'
const arrival = '2026-11-03T05:26:00Z'

const endpoints = [
  {
    path: '/v1/info',
    query: '',
    response: {
      name: 'Example City',
      modes: ['bus', 'subway'],
      availableModes: ['bus'],
      requestsPerMinute: 60,
      map: { latitude: 38.4189, longitude: 27.1287, zoom: 12 },
    },
  },
  {
    path: '/v1/places',
    query: '?q=konak',
    response: {
      places: [{ type: 'stop', name: 'Konak', area: null, modes: ['bus'], latitude: 38.4189, longitude: 27.1287 }],
    },
  },
  {
    path: '/v1/plan',
    query: '?from=38.4189,27.1287&to=38.435,27.1686&modes=bus',
    response: {
      itineraries: [{
        departure,
        arrival,
        durationSeconds: 1080,
        transfers: 0,
        legs: [{
          mode: 'bus',
          departure,
          arrival,
          durationSeconds: 1080,
          distanceMeters: null,
          from: { name: 'Konak', latitude: 38.4189, longitude: 27.1287 },
          to: { name: 'Halkapınar', latitude: 38.435, longitude: 27.1686 },
          line: { name: 'B42', longName: null, headsign: 'Halkapınar', agency: 'Example Transit', carriesCars: false, approximate: false },
          intermediateStops: [],
          geometry: { polyline: "g|{ghAwvxvr@wzLgx`@oqPock@", precision: 6 },
          realtime: false,
          scheduledDeparture: departure,
          scheduledArrival: arrival,
          cancelled: false,
          alerts: [],
        }],
      }],
      direct: [],
    },
  },
]

export function ApiExamples() {
  const [endpoint, setEndpoint] = useState(0)
  const { path, query, response } = endpoints[endpoint]

  return (
    <div className="api-examples">
      <h3>{t('API examples')}</h3>
      <p>{t('Replace the sample domain and API key to run the request on your own server.')}</p>
      <div className="api-options" role="group" aria-label={t('Endpoints')}>
        {endpoints.map((item, index) => (
          <button key={item.path} type="button" aria-pressed={index === endpoint} onClick={() => setEndpoint(index)}>{item.path}</button>
        ))}
      </div>
      <div className="api-code">
        <div><h4>{t('Request')}</h4><Command key={path}>{`curl -H 'X-Api-Key: YOUR_API_KEY' 'https://map.example.com${path}${query}'`}</Command></div>
        <div><h4>{t('Example response')}</h4><pre><code>{JSON.stringify(response, null, 2)}</code></pre></div>
      </div>
    </div>
  )
}
