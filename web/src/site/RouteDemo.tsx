import { useEffect, useRef, useState } from 'react'
import { ArrowRight, Bus, MapPin, Ship, TrainFront, TramFront } from 'lucide-react'
import { msg, t, useLang } from '../i18n'

type Point = readonly [number, number]
const market: Point = [91, 281]
const central: Point = [384, 209]
const harbor: Point = [574, 102]

const lines = {
  B42: { color: '#ffba75', icon: Bus, stops: [market, [164, 208], [164, 144], [222, 86], [314, 86], [384, 156], central] },
  M1: { color: '#8fa7ff', icon: TrainFront, stops: [market, [206, 281], [278, 209], central, [491, 102], harbor, [671, 102]] },
  T2: { color: '#78eac3', icon: TramFront, stops: [market, [160, 350], [352, 350], [478, 224], [574, 224], harbor] },
  V1: { color: '#d7a8ff', icon: Ship, stops: [market, [151, 281], [204, 334], [426, 334], [617, 143], harbor] },
} satisfies Record<string, { color: string; icon: typeof Bus; stops: Point[] }>

type Line = keyof typeof lines
const routes: { label: string; departure: string; arrival: string; minutes: number; lines: Line[]; transfers: number }[] = [
  { label: msg('Earliest'), departure: '08:12', arrival: '08:47', minutes: 35, lines: ['B42', 'M1'], transfers: 1 },
  { label: msg('No transfers'), departure: '08:20', arrival: '09:05', minutes: 45, lines: ['T2'], transfers: 0 },
  { label: msg('Less walking'), departure: '08:15', arrival: '08:55', minutes: 40, lines: ['V1'], transfers: 0 },
]

const WIDTH = 680
const HEIGHT = 414
const INK = '#101a2d'

function drawMap(canvas: HTMLCanvasElement, active: Line[]) {
  const bounds = canvas.getBoundingClientRect()
  const scale = Math.min(window.devicePixelRatio || 1, 2)
  canvas.width = Math.max(1, Math.round(bounds.width * scale))
  canvas.height = Math.max(1, Math.round(bounds.height * scale))
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.scale(canvas.width / WIDTH, canvas.height / HEIGHT)

  const track = ([start, ...points]: readonly Point[], color: string, weight: number) => {
    ctx.beginPath()
    ctx.moveTo(...start)
    for (const point of points) ctx.lineTo(...point)
    ctx.strokeStyle = color
    ctx.lineWidth = weight
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    ctx.stroke()
  }

  const stop = ([x, y]: Point, color: string, size: number) => {
    ctx.beginPath()
    ctx.arc(x, y, size, 0, Math.PI * 2)
    ctx.fillStyle = INK
    ctx.fill()
    ctx.lineWidth = size > 6 ? 3 : 2
    ctx.strokeStyle = color
    ctx.stroke()
  }

  for (const name of Object.keys(lines) as Line[]) {
    const { stops, color } = lines[name]
    track(stops, color + '34', 4)
    stops.forEach((point) => stop(point, color + '66', 4))
  }
  for (const name of active) {
    const line = lines[name]
    const points = name === 'M1' ? line.stops.slice(3, 6) : line.stops
    track(points, INK, 11)
    track(points, line.color, 5)
    points.forEach((point) => stop(point, line.color, 5))
  }
  stop(central, active.includes('M1') ? '#f0f3ff' : '#72809a', 7)
  stop(market, '#f0f3ff', 9)
  stop(harbor, '#f0f3ff', 9)
}

export function RouteDemo() {
  useLang()
  const [selected, select] = useState(0)
  const map = useRef<HTMLCanvasElement>(null)
  const route = routes[selected]

  useEffect(() => {
    const canvas = map.current
    if (!canvas) return
    const draw = () => drawMap(canvas, route.lines)
    draw()
    const observer = new ResizeObserver(draw)
    observer.observe(canvas)
    return () => observer.disconnect()
  }, [route])

  return (
    <section className="route-demo" id="route-demo" aria-labelledby="route-demo-title">
      <div className="route-demo-head">
        <h2 id="route-demo-title"><MapPin size={16} aria-hidden="true" />{t('Route explorer')}</h2>
        <span>{t('Sample network')}</span>
      </div>
      <div className="route-map" aria-hidden="true">
        <canvas ref={map} />
        <span className="route-stop route-stop-market">{t('Bazaar')}</span>
        <span className="route-stop route-stop-central">{t('Central')}</span>
        <span className="route-stop route-stop-harbor">{t('Harbor')}</span>
      </div>
      <div className="route-demo-controls">
        <div className="route-choices" role="group" aria-label={t('Route options')}>
          {routes.map(({ label }, index) => (
            <button key={label} type="button" aria-pressed={index === selected} onClick={() => select(index)}>{t(label)}</button>
          ))}
        </div>
        <div className="route-summary" aria-live="polite">
          <div>
            <strong className="route-time">{route.departure}<ArrowRight size={15} aria-hidden="true" />{route.arrival}</strong>
            <p>{t('Bazaar → Harbor')}</p>
          </div>
          <div className="route-modes">
            <div className="route-lines">
              {route.lines.map((name) => {
                const { color, icon: Icon } = lines[name]
                return <span key={name} style={{ color }}><Icon size={14} aria-hidden="true" />{name}</span>
              })}
            </div>
            <p>{t('{minutes} min', { minutes: route.minutes })} · {route.transfers ? t('1 transfer') : t('No transfers')}</p>
          </div>
        </div>
      </div>
    </section>
  )
}
