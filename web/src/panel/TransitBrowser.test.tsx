import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { LineSummary, TripItem } from './TransitBrowser'
import type { AdminLine, AdminTrip } from './adminApi'

const line: AdminLine = { id: 'A', type: '0', shortName: 'T1', longName: 'Konak', tripCount: 240, approximate: false, edited: false, carriesCars: false }
const trip: AdminTrip = { id: 'A5', routeId: 'A', routeName: 'Konak', headsign: 'Gar', serviceId: 'WK', stopCount: 22,
  firstDeparture: '23:45:00', lastArrival: '25:10:00', removed: false, edited: true, problemCount: 4 }

it('ranks lines by trip count without changing list order or dropping empty lines from totals', () => {
  const lines = [{ ...line, id: 'B', longName: 'Çiğli', tripCount: 32 }, line, { ...line, id: 'C', tripCount: 0 }]
  const html = renderToStaticMarkup(<LineSummary lines={lines} onSelect={() => {}} />)
  expect(html.indexOf('Konak')).toBeLessThan(html.indexOf('Çiğli'))
  expect(html).toContain('272')
  expect(html).toContain('>3<')
  expect(lines[0].id).toBe('B')
})

it('keeps the extended service day, trip identity and problem count visible together', () => {
  const html = renderToStaticMarkup(<TripItem trip={trip} selected onSelect={() => {}} />)
  for (const label of ['25:10', 'A5', 'Gar', '4 problem times', 'Corrected', 'aria-pressed="true"']) expect(html).toContain(label)
})

it('distinguishes excluded trips from missing timetable data', () => {
  const html = renderToStaticMarkup(<TripItem trip={{ ...trip, firstDeparture: null, lastArrival: null, removed: true }} selected={false} onSelect={() => {}} />)
  expect(html).toContain('Will leave publishing')
  expect(html).toContain('No times')
})
