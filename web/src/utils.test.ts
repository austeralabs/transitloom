import { describe, expect, it } from 'vitest'
import { countFarFrom, dayLabel, daysUntil, describePlace, feedHealth, fileMatches, formatDistance, formatDuration, formatFileSize, formatTime, fromDateInput, minutesLate, runLines, shiftTime, toDateInput, toLocalInput } from './format'
import { setLang } from './i18n'
import { decodePolyline } from './polyline'

setLang('tr')

describe('decodePolyline', () => {
  it('decodes the reference example at precision 5', () => {
    expect(decodePolyline('_p~iF~ps|U_ulLnnqC_mqNvxq`@', 5)).toEqual([
      [-120.2, 38.5],
      [-120.95, 40.7],
      [-126.453, 43.252],
    ])
  })

  it('decodes values at precision 7 that do not fit in 32 bits', () => {
    // 38.4 and 27.1 at precision 7, encoded by the reference algorithm.
    const [[longitude, latitude]] = decodePolyline(encode([384000000, 271000000]), 7)
    expect(latitude).toBeCloseTo(38.4, 7)
    expect(longitude).toBeCloseTo(27.1, 7)
  })

  it('returns nothing for an empty line', () => {
    expect(decodePolyline('', 6)).toEqual([])
  })
})

function encode(values: number[]) {
  return values
    .map((value) => {
      let rest = value < 0 ? -2 * value - 1 : 2 * value
      let text = ''
      while (rest >= 32) {
        text += String.fromCharCode((rest % 32) + 32 + 63)
        rest = Math.floor(rest / 32)
      }
      return text + String.fromCharCode(rest + 63)
    })
    .join('')
}

describe('formatting', () => {
  it('shows times in the given zone', () => {
    expect(formatTime('2026-11-03T05:08:00Z', 'Europe/Istanbul')).toBe('08:08')
  })

  it('shortens durations', () => {
    expect(formatDuration(1200)).toBe('20 dk')
    expect(formatDuration(3600)).toBe('1 sa')
    expect(formatDuration(6060)).toBe('1 sa 41 dk')
  })

  it('shortens distances', () => {
    expect(formatDistance(217)).toBe('217 m')
    expect(formatDistance(1625)).toBe('1,6 km')
  })

  it('describes search results', () => {
    expect(describePlace({ type: 'stop', area: 'Konak Mahallesi', modes: ['subway', 'tram'] })).toBe('Konak Mahallesi · Metro, Tramvay durağı')
    expect(describePlace({ type: 'stop', area: null, modes: [] })).toBe('Durak')
    expect(describePlace({ type: 'stop', area: 'Konak', modes: [], code: '10368', sign: 'T-9' })).toBe('Kod 10368 · Tabela no T-9 · Konak · Durak')
    expect(describePlace({ type: 'address', area: 'Alsancak', modes: [] })).toBe('Alsancak · Adres')
    expect(describePlace({ type: 'place', area: null, modes: [] })).toBe('')
  })

  it('shifts GTFS times, also past midnight', () => {
    expect(shiftTime('08:30:15', 45)).toBe('09:15:15')
    expect(shiftTime('23:50:00', 20)).toBe('24:10:00')
    expect(shiftTime('08:00:00', -10)).toBe('07:50:00')
    expect(shiftTime('00:05:00', -10)).toBeNull()
    expect(shiftTime('', 10)).toBe('')
  })

  it('converts GTFS dates for date inputs', () => {
    expect(toDateInput('20261231')).toBe('2026-12-31')
    expect(toDateInput('')).toBe('')
    expect(fromDateInput('2026-12-31')).toBe('20261231')
  })

  it('keeps local time for date inputs', () => {
    const date = new Date(2026, 10, 3, 8, 5)
    expect(toLocalInput(date)).toBe('2026-11-03T08:05')
  })
})

describe('minutesLate', () => {
  it('counts whole minutes late or early, and nothing under a minute', () => {
    expect(minutesLate('2026-11-03T07:05:00Z', '2026-11-03T07:10:00Z')).toBe(5)
    expect(minutesLate('2026-11-03T07:05:00Z', '2026-11-03T07:03:00Z')).toBe(-2)
    expect(minutesLate('2026-11-03T07:05:00Z', '2026-11-03T07:05:59Z')).toBe(0)
    expect(minutesLate('2026-11-03T07:05:00Z', '2026-11-03T07:06:00Z')).toBe(1)
    expect(minutesLate('2026-11-03T07:05:00Z', '2026-11-03T07:03:30Z')).toBe(-2)
  })
})

describe('daysUntil', () => {
  const today = new Date(2026, 10, 3, 23, 30)

  it('counts whole days whatever the time of day', () => {
    expect(daysUntil('2026-11-03', today)).toBe(0)
    expect(daysUntil('2026-11-04', today)).toBe(1)
  })

  it('goes negative once the date has passed', () => {
    expect(daysUntil('2026-11-02', today)).toBe(-1)
  })
})

describe('dayLabel', () => {
  it('names the usual groups', () => {
    expect(dayLabel([true, true, true, true, true, false, false])).toBe('Hafta içi')
    expect(dayLabel([false, false, false, false, false, true, true])).toBe('Hafta sonu')
    expect(dayLabel([true, true, true, true, true, true, true])).toBe('Her gün')
  })

  it('lists anything else', () => {
    expect(dayLabel([false, false, false, false, false, false, true])).toBe('Pazar')
    expect(dayLabel([true, false, true, false, false, false, false])).toBe('Pazartesi, Çarşamba')
  })
})

describe('runLines', () => {
  it('writes frequencies and gathers lone departures', () => {
    expect(runLines([
      { from: '05:50', to: '05:50', every: null },
      { from: '06:10', to: '06:10', every: null },
      { from: '07:00', to: '09:00', every: 15 },
      { from: '23:30', to: '23:30', every: null },
    ])).toEqual(['05:50, 06:10', '07:00 – 09:00, 15 dakikada bir', '23:30'])
  })
})

describe('feedHealth', () => {
  const today = new Date(2026, 10, 3)

  it('says what a feed needs', () => {
    expect(feedHealth({ status: 'accepted', serviceEnd: '2027-01-01', errors: 0 }, today).label).toBe('Hazır')
    expect(feedHealth({ status: 'accepted', serviceEnd: '2026-11-10', errors: 0 }, today).label).toBe('7 gün kaldı')
    expect(feedHealth({ status: 'rejected', serviceEnd: '2027-01-01', errors: 12 }, today).label).toBe('Sorunlu')
    expect(feedHealth({ status: 'rejected', serviceEnd: null, errors: 0 }, today).label).toBe('Dosya yok')
    expect(feedHealth({ status: null, serviceEnd: null, errors: 0 }, today).label).toBe('Boş')
    expect(feedHealth({ status: null, serviceEnd: null, errors: 0, unpublished: true }, today).label).toBe('Taslak')
  })

  it('shows both expiry and blocking errors and opens the findings', () => {
    const health = feedHealth({ status: 'rejected', serviceEnd: '2025-01-01', errors: 60 }, today)
    expect(health.label).toContain('Süresi doldu')
    expect(health.hint).toContain('60 hata')
    expect(health.hint).toContain('2025')
    expect(health.action?.tab).toBe('status')
  })

  it('opens checks for a rejected calendar with no record errors', () => {
    const health = feedHealth({ status: 'rejected', rejectionCode: 'validation_failed', serviceEnd: '2027-01-01', errors: 0 }, today)
    expect(health.action?.tab).toBe('status')
  })

  it('opens the calendar when only the dates need attention', () => {
    const health = feedHealth({ status: 'accepted', serviceEnd: '2026-11-02', errors: 0 }, today)
    expect(health.tone).toBe('bad')
    expect(health.action?.tab).toBe('dates')
  })
})

describe('countFarFrom', () => {
  it('counts only points beyond the distance', () => {
    const center: [number, number] = [12.34, 45.67]
    // The second has its latitude and longitude swapped.
    expect(countFarFrom(center, [{ latitude: 45.68, longitude: 12.36 }, { latitude: 12.34, longitude: 45.67 }])).toBe(1)
  })
})

describe('files', () => {
  it('checks a dropped file against the accepted kinds', () => {
    expect(fileMatches({ name: 'duraklar.CSV', type: '' }, '.csv,text/csv')).toBe(true)
    expect(fileMatches({ name: 'liste', type: 'text/csv' }, '.csv,text/csv')).toBe(true)
    expect(fileMatches({ name: 'foto.png', type: 'image/png' }, '.csv,text/csv')).toBe(false)
    expect(fileMatches({ name: 'veri.zip.exe', type: '' }, '.zip,application/zip')).toBe(false)
  })

  it('says a size in the unit that fits', () => {
    expect(formatFileSize(512)).toBe('512 B')
    expect(formatFileSize(2048)).toBe('2 KB')
    expect(formatFileSize(5 * 1024 * 1024 + 300 * 1024)).toBe('5,3 MB')
  })
})
