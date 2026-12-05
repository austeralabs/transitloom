import { Bus, CableCar, CircleDot, Footprints, Ship, TrainFront, TrainFrontTunnel, TrainTrack, TramFront, type LucideIcon } from 'lucide-react'

const ICONS: Record<string, LucideIcon> = { walk: Footprints, bus: Bus, subway: TrainFrontTunnel, tram: TramFront, rail: TrainFront, ferry: Ship, funicular: TrainTrack, aeriallift: CableCar }

/** Decorative: every use has the mode's name in text or an aria-label next to it. */
export function ModeIcon({ mode, size = 16 }: { mode: string; size?: number }) {
  const Icon = ICONS[mode] ?? CircleDot
  return <Icon size={size} aria-hidden="true" />
}
