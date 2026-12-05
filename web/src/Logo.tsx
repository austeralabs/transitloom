const TILE = '#2B59E8'
const DAWN = '#FDBA74'

/** Two threads woven over and under each other, closing into a loom's shuttle around a stop: the Transitloom mark. Decorative, the name always sits beside it. */
export function Logo({ size = 32 }: { size?: number }) {
  return (
    <svg className="logo" width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
      <rect width="32" height="32" rx="8" fill={TILE} />
      <g fill="none" strokeWidth="3" strokeLinecap="round">
        <path d="M6 22c5 0 6-12 10-12" stroke="#FFFFFF" />
        <path d="M16 22c4 0 5-12 10-12" stroke={DAWN} />
        {/* Each thread passes on top once: the tile-colored stroke under it opens the gap in the other thread. */}
        <path d="M6 10c5 0 6 12 10 12" stroke={TILE} strokeWidth="5.4" strokeLinecap="butt" />
        <path d="M6 10c5 0 6 12 10 12" stroke={DAWN} />
        <path d="M16 10c4 0 5 12 10 12" stroke={TILE} strokeWidth="5.4" strokeLinecap="butt" />
        <path d="M16 10c4 0 5 12 10 12" stroke="#FFFFFF" />
      </g>
      <circle cx="16" cy="16" r="2.6" fill="#FFFFFF" />
    </svg>
  )
}
