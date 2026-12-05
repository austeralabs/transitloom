import { useEffect, useRef } from 'react'

/** On phones the detail sits below a long list, where nobody would notice it opening. */
export function useReveal(opened: unknown) {
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (opened && window.matchMedia('(max-width: 860px)').matches) ref.current?.scrollIntoView({ block: 'start' })
  }, [opened])

  return ref
}
