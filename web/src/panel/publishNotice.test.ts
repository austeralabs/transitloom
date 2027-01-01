import { afterEach, expect, it } from 'vitest'
import { showLang } from '../i18n'
import { describePublish } from './publishNotice'

afterEach(() => showLang('en'))

const failed = { status: 'failed', feeds: ['Metro'], excluded: [], error: 'routing_corridors_lost' }
const impact = { sampledCorridors: 5, lostCorridors: 2, slowerCorridors: 0, maxAddedMinutes: 0 }

it('shows a blocked release as an error and reports how many trips disappeared', () => {
  const notice = describePublish({ ...failed, impact })
  expect(notice.kind).toBe('error')
  expect(notice.text).toContain('2 of 5')
  showLang('tr')
  expect(describePublish({ ...failed, impact }).text).toContain('5 örnek yolculuğun 2')
})

it('distinguishes a failed comparison from a feed without transit', () => {
  const comparison = describePublish({ ...failed, error: 'routing_comparison_failed' })
  expect(comparison.kind).toBe('error')
  expect(comparison.text).toContain('compare')
  const smoke = describePublish({ ...failed, error: 'smoke_test_failed:Metro:East' })
  expect(smoke.kind).toBe('error')
  expect(smoke.text).toContain('Metro:East')
})

it('reports slower trips without marking an active release as failed', () => {
  const notice = describePublish({ ...failed, status: 'active', error: null,
    impact: { ...impact, lostCorridors: 0, slowerCorridors: 1, maxAddedMinutes: 12 } })
  expect(notice.kind).toBe('ok')
  expect(notice.text).toContain('12 min slower')
})
