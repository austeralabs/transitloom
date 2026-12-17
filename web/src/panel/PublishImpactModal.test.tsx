import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { PublishImpactDialog } from './PublishImpactModal'
import type { PublishImpactPreview } from './adminApi'

function dialog(preview: PublishImpactPreview | null | undefined, approvingFrom?: string) {
  return renderToStaticMarkup(
    <PublishImpactDialog preview={preview} approvingFrom={approvingFrom} onCancel={() => {}} onConfirm={() => {}} onRetry={() => {}} />,
  )
}

it('distinguishes a failed preview from a successful comparison with no differences', () => {
  const failed = dialog(null)
  expect(failed).toContain('role="alert"')
  expect(failed).toContain('Try again')
  expect(failed).not.toContain('No line or stop differences')
  expect(failed).not.toContain('>Publish</button>')
  const empty = dialog({ firstPublish: false, feeds: [] })
  expect(empty).toContain('No line or stop differences')
  expect(empty).toContain('>Publish</button>')
})

it('allows approval only after the preview loads', () => {
  expect(dialog(undefined, 'Editor')).not.toContain('>Approve and publish</button>')
  expect(dialog(null, 'Editor')).not.toContain('>Approve and publish</button>')
  expect(dialog({ firstPublish: false, feeds: [] }, 'Editor')).toContain('>Approve and publish</button>')
})
