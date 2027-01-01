import { recoveryChange } from './recoveryChange'
import { CalendarEditors, RecoveryForm } from './CalendarRecovery'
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

it('shows affected trips and lines even when weekly periods are missing', () => {
  const html = renderToStaticMarkup(<RecoveryForm issues={[
    { serviceId: 'A/B', reason: 'missing', tripCount: 2, lines: ['Line A'], endDate: '' },
    { serviceId: 'OLD', reason: 'expired', tripCount: 1, lines: ['Line B'], endDate: '20240101' },
    { serviceId: 'SOON', reason: 'expiring', tripCount: 3, lines: ['Line C'], endDate: '20270101' },
  ]} busy={false} onSave={() => {}} />)
  for (const label of ['A/B', 'Missing calendar', '2 trips', 'Line A', 'Expired', '1 trip', 'Line B', 'Calendar ends soon', 'Line C', 'Timetable reference']) {
    expect(html).toContain(label)
  }
  expect(html).not.toContain('checked=""')
  expect(html).toMatch(/<button[^>]*disabled=""/)
})

it('only writes selected calendar IDs with confirmed days, dates and a timetable reference', () => {
  const days = [true, false, false, false, false, false, false]
  const period = { days, start: '2030-01-01', end: '2030-01-31' }
  expect(recoveryChange(['A/B'], period, '   ', true)).toBeNull()
  expect(recoveryChange([], period, 'Doc', true)).toBeNull()
  expect(recoveryChange(['A/B'], period, 'Doc', false)).toBeNull()
  expect(recoveryChange(['A/B'], { ...period, days: Array(7).fill(false) }, 'Doc', true)).toBeNull()
  expect(recoveryChange(['A/B'], { ...period, end: '2029-12-31' }, 'Doc', true)).toBeNull()
  expect(recoveryChange(['A/B', 'B'], period, ' Doc ', true)).toEqual({
    confirmed: true, reference: 'Doc',
    periods: ['A/B', 'B'].map(serviceId => ({ serviceId, days, startDate: '20300101', endDate: '20300131' })),
  })
})

it('only lists active assigned editors and gives the administrator a fallback', () => {
  const editor = { id: 'editor', email: 'editor@example.test', disabled: false, locked: false, self: false, role: 'editor' as const, feedNames: ['Rail'] }
  const others = [
    { ...editor, email: 'disabled@example.test', disabled: true },
    { ...editor, email: 'locked@example.test', locked: true },
    { ...editor, email: 'other@example.test', feedNames: ['Bus'] },
    { ...editor, email: 'admin@example.test', role: 'admin' as const },
  ]
  const active = renderToStaticMarkup(<CalendarEditors agency="Rail" users={[...others, editor]} />)
  expect(active).toContain(editor.email)
  for (const user of others) expect(active).not.toContain(user.email)
  const fallback = renderToStaticMarkup(<CalendarEditors agency="Rail" users={others} />)
  expect(fallback).toContain('The administrator must update this timetable.')
  expect(fallback).toContain('href="#users"')
})
