import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { AdminApi, type AdminFeedDetail } from './adminApi'
import { QualityScreen, RepairSummary } from './QualityScreen'

const sample: AdminFeedDetail = {
  feed: {
    id: 'rail', name: 'Regional Rail', status: 'rejected', rejectionCode: 'validation_failed', rejectionText: 'Invalid data',
    serviceStart: '2022-01-01', serviceEnd: '2025-01-01', checkedFor: '2026-12-16', errors: 60, warnings: 12,
    published: false, unpublished: false, corrected: false, realtime: false,
  },
  findings: [
    { code: 'stop_time_with_arrival_before_previous_departure_time', severity: 'ERROR', count: 60, explanation: 'Arrival before departure', samples: '[]' },
    { code: 'mixed_case_recommended_field', severity: 'WARNING', count: 12, explanation: 'Check spelling', samples: '[]' },
  ],
  editCount: 0, removesBrokenTrips: false, fixesStopTimes: false, hasFile: true, unreadFiles: [], realtimeUrl: null,
}

function render(detail: AdminFeedDetail) {
  const noop = () => {}
  return renderToStaticMarkup(<QualityScreen api={new AdminApi()} detail={detail} busy={null} onOpen={noop}
    onCheck={noop} onRepair={noop} onDrop={noop} agencyForm={null} onUnauthorized={noop} />)
}

it('separates record counts from error types and puts actions before agency details', () => {
  const html = render(sample)
  expect(html).toContain('1 error type')
  expect(html).toContain('60 records')
  expect(html).toContain('12 warnings')
  expect(html).toContain('Open calendar')
  expect(html).toContain('Show trips with problems')
  expect(html).toContain('Preview repair')
  expect(html.indexOf('Arrival before departure')).toBeLessThan(html.indexOf('Agency details'))
})

it('keeps an active repair accessible after the last error disappears', () => {
  const html = render({ ...sample, feed: { ...sample.feed, status: 'accepted', serviceEnd: '2999-01-01', errors: 0, warnings: 0, rejectionText: null }, findings: [], fixesStopTimes: true })
  expect(html).toContain('No blocking errors')
  expect(html).toContain('Turn off')
  expect(html).not.toContain('Show trips with problems')
})

it('does not offer file operations when there is no source file', () => {
  const html = render({ ...sample, hasFile: false })
  expect(html).toContain('Open lines')
  expect(html).not.toContain('Check the changes')
  expect(html).not.toContain('Preview repair')
  expect(html).not.toContain('Open calendar')
})

it('highlights a blocking service gap even with no validation errors or known end date', () => {
  const html = render({ ...sample, feed: { ...sample.feed, errors: 0, warnings: 1, serviceEnd: null },
    findings: [{ code: 'trip_coverage_not_active_for_next7_days', severity: 'WARNING', count: 1, explanation: 'No trips are valid for the next 7 days.', samples: '[]' }] })
  expect(html).toContain('Calendar blocks publishing')
  expect(html).toContain('Open calendar')
  expect(html).not.toContain('Does not block publishing')
  expect(html).not.toContain('No blocking errors')
})

it('keeps informational notices separate from warning counts', () => {
  const html = render({ ...sample, feed: { ...sample.feed, warnings: 0 }, findings: [
    sample.findings[0], { code: 'note', severity: 'INFO', count: 3, explanation: 'Extra context', samples: '[]' },
  ] })
  expect(html).toContain('Additional information')
  expect(html).toContain('Extra context')
  expect(html).not.toContain('0 warnings')
})

it('names the lines a repair would leave without trips', () => {
  const summary = (emptiedLines: string[]) => renderToStaticMarkup(<RepairSummary kind="removeBrokenTrips" impact={{ trips: 60, stopTimes: 0, emptiedLines }} />)
  expect(summary(['3', 'Rail · South'])).toContain('Lines losing all trips: 3, Rail · South')
  expect(summary([])).not.toContain('Lines losing all trips')
})

it('says which tables could not be read and that the other counts are incomplete', () => {
  expect(render({ ...sample, unreadFiles: ['trips.txt'] })).toContain('could not read trips.txt')
  expect(render(sample)).not.toContain('The check is incomplete')
})

it('links to calendar recovery when a rejected file has no end date and only structural errors', () => {
  const html = render({ ...sample, feed: { ...sample.feed, serviceEnd: null } })
  expect(html).toContain('Check calendar coverage')
  expect(html).toContain('Open calendar')
  expect(html).not.toContain('Calendar ends soon')
})

it('does not give a green light when a validated file has no usable end date', () => {
  const html = render({ ...sample, feed: { ...sample.feed, status: 'accepted', serviceEnd: null, errors: 0 }, findings: [] })
  expect(html).toContain('Open calendar')
  expect(html).not.toContain('No blocking errors')
})
