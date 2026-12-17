import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { PeriodSummary } from './ServicesEditor'
import type { AdminService } from './adminApi'

vi.mock('./StopPicker', () => ({}))

const service: AdminService = {
  id: 'WEEK', days: [true, true, true, true, true, false, false],
  startDate: '20240101', endDate: '20241231', edited: false,
  lines: Array.from({ length: 12 }, (_, i) => 'Route ' + (i + 1)),
}

function summary(period: AdminService) {
  return renderToStaticMarkup(<PeriodSummary service={period} editing={false} onEdit={() => {}} />)
}

it('identifies expired periods and exposes every affected line', () => {
  const html = summary(service)
  expect(html).toContain('Expired')
  expect(html).toContain('Extend the dates · WEEK')
  expect(html).toContain('12 lines')
  expect(html).toContain('Route 12')
  expect(html.match(/class="runs"/g)).toHaveLength(5)
})

it('keeps unused periods editable without showing a misleading date or line count', () => {
  const html = summary({ ...service, lines: [], endDate: '20260230' })
  expect(html).toContain('Unknown')
  expect(html).toContain('No trips use this period.')
  expect(html).toContain('Edit period · WEEK')
  expect(html).not.toContain('Expired')
})
