import { useState } from 'react'
import { ArrowUpRight, CheckCircle2, CircleAlert, PencilLine, Radio, Upload } from 'lucide-react'
import { msg, t } from '../i18n'
import { clamp, smooth, STEP_ENDS } from './motion'

const POINTS = 11
// Where each thread lies once sorted: three lines share the middle row for a stretch, as lines do at a trunk.
const ROWS = [
  (t: number) => 70 + (t > 0.45 ? 140 * Math.min(1, (t - 0.45) / 0.14) : 0),
  () => 140,
  () => 210,
  () => 280,
  (t: number) => 350 - (t > 0.6 ? 140 * Math.min(1, (t - 0.6) / 0.14) : 0),
  (t: number) => 210 + (t < 0.3 ? -70 * (1 - t / 0.3) : 0),
]
const DYES = [1, 2, 3, 4, 5, 1]
const FLAWS = [[170, 120], [330, 250], [470, 150]]
const STOPS = [60, 200, 340, 480, 600]
const TAGS = [msg('Raw data'), msg('Finding problems'), msg('Being corrected'), msg('Live')]
const STEPS = [
  [msg('Bring'), msg('Upload your lines and times file (GTFS, the standard format agencies use) or give its address. No file yet? Enter lines, stops and trips from scratch in the panel.')],
  [msg('Check'), msg('Every feed is validated. A rejected feed says why, and what needs fixing.')],
  [msg('Correct'), msg('Change lines, stops, trips and live data sources in the panel. Import stops in bulk from a file.')],
  [msg('Go live'), msg('New data is first tried with sample trips; if something is wrong, the old version stays published. Published data is served from fixed addresses that you give to Google Maps and Moovit, and you can go back to the previous version.')],
]

// A fixed seed, so that the tangle is the same on every visit and in every screenshot.
let seed = 7
const noise = () => {
  seed = (seed * 16807) % 2147483647
  return seed / 2147483647 - 0.5
}
const WILD = ROWS.map(() => Array.from({ length: POINTS }, () => noise() * 380))

function curve(points: [number, number][]) {
  return points.reduce((d, [x, y], index) => {
    if (index === 0) return `M${x} ${y}`
    const [fromX, fromY] = points[index - 1]
    const middle = (fromX + x) / 2
    return `${d}C${middle} ${fromY} ${middle} ${y} ${x} ${y}`
  }, '')
}

const ICONS = [Upload, CircleAlert, PencilLine, Radio]

/** Each step shows the state of the same feed from import through publication. */
export function DataPathScene() {
  const [step, setStep] = useState(0)
  const progress = STEP_ENDS[step]
  const wildness = 1 - smooth(clamp((progress - 0.31) / 0.29))
  const color = Math.round(smooth(clamp((progress - 0.45) / 0.23)) * 100)

  return (
    <section className="site-section data-path" id="how-it-works">
      <div className="site-wrap">
        <div className="section-heading">
          <div>
            <p className="section-kicker"><span aria-hidden="true" />{t('How it works')}</p>
            <h2>{t('From feed to rider app.')}</h2>
          </div>
          <a className="text-link" href="/docs.html#setup-wizard">{t('Follow the setup guide')} <ArrowUpRight size={17} aria-hidden="true" /></a>
        </div>
        <div className="data-path-layout">
          <ol className="path-steps">
            {STEPS.map(([title, text], index) => {
              const Icon = ICONS[index]
              return (
                <li key={title}>
                  <button type="button" aria-pressed={index === step} onClick={() => setStep(index)} aria-controls="feed-stage">
                    <Icon size={19} aria-hidden="true" />
                    <span><strong>{t(title)}</strong><small>{t(text)}</small></span>
                  </button>
                </li>
              )
            })}
          </ol>
          <div className="path-stage" id="feed-stage">
            <div className="path-stage-head"><span>GTFS</span><span className="path-tag" data-step={step} aria-live="polite">{step === 3 && <CheckCircle2 size={15} aria-hidden="true" />}{t(TAGS[step])}</span></div>
            <svg viewBox="0 0 640 420" aria-hidden="true">
              {ROWS.map((row, thread) => (
                <path key={thread} className="tangle-thread" d={curve(WILD[thread].map((noise, n) => {
                  const along = n / (POINTS - 1)
                  return [30 + along * 580, row(along) + noise * wildness * (0.3 + 0.7 * Math.sin(Math.PI * along))]
                }))} style={{ stroke: `color-mix(in srgb, var(--dye-${DYES[thread]}) ${color}%, var(--thread-strong))` }} />
              ))}
              {step === 1 && FLAWS.map(([x, y]) => (
                <g key={x} className="tangle-flaw">
                  <circle cx={x} cy={y} r="13" />
                  <path d={`M${x - 5} ${y - 5}L${x + 5} ${y + 5}M${x + 5} ${y - 5}L${x - 5} ${y + 5}`} />
                </g>
              ))}
              {step === 3 && STOPS.map((x) => <circle key={x} className="tangle-stop" cx={x} cy="210" r="8" />)}
            </svg>
          </div>
        </div>
      </div>
    </section>
  )
}
