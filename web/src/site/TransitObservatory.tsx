import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { ArrowUpRight, FileText, Server } from 'lucide-react'
import { addressIn, locale, msg, t, useLang } from '../i18n'
import { Globe } from './Globe'
import { TIER_COLORS } from './globeDrawing'
import { OBSERVATORY, coverageTier, type CountryScorecard, type CoverageTier } from './observatoryData'

const GITHUB = 'https://github.com/austeralabs/transitloom'

const TIER_LABELS: Record<CoverageTier, string> = {
  strong: msg('Broad open coverage'),
  partial: msg('Growing open coverage'),
  sparse: msg('Few open feeds listed'),
}

function browserCountryCode(): string {
  try {
    const region = new Intl.Locale(navigator.language).region?.toUpperCase()
    if (region && OBSERVATORY.countries.some((c) => c.code === region)) return region
  } catch {
    // Fall back to TR when navigator.language has no region.
  }
  return 'TR'
}

/** The top of the page: the introduction in `children` beside the globe, and the scorecard of the country picked on it. */
export function TransitObservatory({ children }: { children: ReactNode }) {
  const lang = useLang()
  const [selectedCode, setSelectedCode] = useState<string>('TR')

  useEffect(() => {
    setSelectedCode(browserCountryCode())
  }, [])

  const regionNames = useMemo(() => {
    try {
      return new Intl.DisplayNames([locale()], { type: 'region' })
    } catch {
      return null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lang])

  const countryName = (code: string) => regionNames?.of(code) ?? code

  const sortedCountries = useMemo(
    () => [...OBSERVATORY.countries].sort((a, b) => countryName(a.code).localeCompare(countryName(b.code), locale())),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [lang],
  )

  const selected: CountryScorecard =
    OBSERVATORY.countries.find((c) => c.code === selectedCode) ?? OBSERVATORY.countries[0]
  const tier = coverageTier(selected)
  const stats: [string, number][] = [
    [t('Open GTFS feeds'), selected.gtfsFeeds],
    [t('Active feeds'), selected.activeGtfs],
    [t('Live GTFS-RT feeds'), selected.realtimeFeeds],
    [t('Listed agencies'), selected.providerCount],
  ]

  return (
    <section className="hero">
      <div className="site-wrap">
        <div className="hero-grid">
          <div className="hero-copy">{children}</div>
          <Globe code={selected.code} onPick={setSelectedCode} />
        </div>

        <div className="scorecard" id="observatory">
          <div className="scorecard-head">
            <h2>{t('See which countries publish open transit data.')}</h2>
            <p className="scorecard-legend">
              {(Object.keys(TIER_LABELS) as CoverageTier[]).map((name) => (
                <span key={name}><i style={{ background: TIER_COLORS[name] }} />{t(TIER_LABELS[name])}</span>
              ))}
            </p>
          </div>
          <div className="scorecard-body">
            <label className="scorecard-picker">
              <span>{t('Pick a country here or on the globe')}</span>
              <select value={selected.code} onChange={(event) => setSelectedCode(event.target.value)}>
                {sortedCountries.map((country) => (
                  <option key={country.code} value={country.code}>{countryName(country.code)}</option>
                ))}
              </select>
            </label>
            <dl className="scorecard-stats" aria-live="polite">
              {stats.map(([label, value]) => (
                <div key={label}><dt>{label}</dt><dd>{value.toLocaleString(locale())}</dd></div>
              ))}
            </dl>
          </div>
          <div className="scorecard-foot">
            <p>
              <strong>{t(TIER_LABELS[tier])}.</strong>{' '}
              {selected.sampleCities.length > 0 && <>{t('Listed cities:')} {selected.sampleCities.join(', ')}. </>}
              {t('Source:')} <a href={OBSERVATORY.sourceUrl} target="_blank" rel="noreferrer">{OBSERVATORY.source}</a>, {OBSERVATORY.updatedAt}.
            </p>
            <div className="scorecard-actions">
              <a className="text-link" href={addressIn(lang, '/reports.html')}><FileText size={16} aria-hidden="true" />{t('Data health reports')}</a>
              <a className="text-link" href="/docs.html#install"><Server size={16} aria-hidden="true" />{t('Publish your city')}</a>
              <a className="text-link" href={`${GITHUB}/issues/new?template=broken-feed.yml`}>{t('Report a missing city')} <ArrowUpRight size={15} aria-hidden="true" /></a>
            </div>
          </div>
        </div>
      </div>
    </section>
  )
}
