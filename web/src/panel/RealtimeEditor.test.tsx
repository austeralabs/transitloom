import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { FleetSummary } from './RealtimeEditor'

it('shows active vehicles separately from matched and unmatched positions', () => {
  const html = renderToStaticMarkup(<FleetSummary active={12} matched={9} />)
  for (const part of ['>12<', '>9<', '>3<', '75%', 'Last 5 minutes']) expect(html).toContain(part)
})

it('does not imply a match rate when the agency has sent no positions', () => {
  const html = renderToStaticMarkup(<FleetSummary active={0} matched={0} />)
  expect(html).toContain('No vehicle positions')
  expect(html).not.toContain('%')
})
