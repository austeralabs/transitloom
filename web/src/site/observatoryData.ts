import snapshot from './observatory.json'

export type CountryScorecard = {
  code: string
  gtfsFeeds: number
  realtimeFeeds: number
  activeGtfs: number
  inactiveGtfs: number
  providerCount: number
  sampleCities: string[]
  lat: number | null
  lon: number | null
}

export type ObservatoryDataset = {
  source: string
  sourceUrl: string
  updatedAt: string
  countries: CountryScorecard[]
}

export type CoverageTier = 'strong' | 'partial' | 'sparse'

/** Classifies a country's listed open transit coverage from its Mobility Database counts. */
export function coverageTier(country: Pick<CountryScorecard, 'activeGtfs' | 'realtimeFeeds'>): CoverageTier {
  if (country.activeGtfs >= 20 && country.realtimeFeeds >= 5) return 'strong'
  if (country.activeGtfs >= 5 || country.realtimeFeeds >= 1) return 'partial'
  return 'sparse'
}

/**
 * MobilityData Mobility Database catalog snapshot. Never edit the figures by hand: scripts/update-observatory.mjs writes
 * them, and .github/workflows/observatory.yml runs it every Monday.
 */
export const OBSERVATORY: ObservatoryDataset = snapshot
