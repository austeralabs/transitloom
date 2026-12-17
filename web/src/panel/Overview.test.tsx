import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { AdminApi, type AdminFeed } from './adminApi'
import { Overview } from './Overview'

const agency: AdminFeed = {
  id: 'rail', name: 'Metro', status: 'accepted', checkedFor: '2026-12-16',
  rejectionCode: null, rejectionText: null, serviceStart: null, serviceEnd: null,
  errors: 0, warnings: 0, corrected: false, unpublished: false, published: false, realtime: false,
}

function overview(feeds: AdminFeed[], isAdmin = true, publishingPage = false) {
  const noop = () => {}
  return renderToStaticMarkup(<Overview
    api={new AdminApi()} feeds={feeds} alerts={[]} health={null} isAdmin={isAdmin} busy={false} publishing={false}
    approvalReloadKey={0} onPublish={noop} onApproveRequest={noop} onChanged={noop} onUnauthorized={noop} onRollback={noop} onAdd={noop} canOpenDomain={false} publishingPage={publishingPage}
  />)
}

it('puts agencies with errors first and links to the relevant check', () => {
  const page = overview([agency, { ...agency, name: 'İZBAN', id: 'izban', status: 'rejected', errors: 60, serviceEnd: '2025-01-01' }])
  expect(page.indexOf('İZBAN')).toBeLessThan(page.indexOf('Metro'))
  expect(page).toContain('href="#feed/izban/status"')
  expect(page).toContain('60 errors')
  expect(page).toContain('Expired')
})

it('keeps publication separate from a rejected draft and hides admin actions from editors', () => {
  const page = overview([{ ...agency, published: true, unpublished: true, status: 'rejected', errors: 2 }], false)
  const row = page.slice(page.indexOf('href="#feed/rail/status"'))
  expect(row).toContain('Published now')
  expect(page).toContain('2 errors')
  expect(row).toContain('>Draft<')
  expect(page).not.toContain('Publish the changes')
  expect(page).not.toContain('Add agency')
})

it('offers an administrator a first step for an empty city', () => {
  expect(overview([])).toContain('Add agency')
})

it('keeps rollback and republishing on the administrator’s Publications page', () => {
  const live = { ...agency, published: true }
  const home = overview([live])
  const publications = overview([live], true, true)
  const editor = overview([live], false, true)
  for (const action of ['Publish again', 'Return to the previous version']) {
    expect(home).not.toContain(action)
    expect(publications).toContain(action)
    expect(editor).not.toContain(action)
  }
})

it('allows first publication without an edit and points to checks for rejected data', () => {
  const feeds: AdminFeed[] = [agency, { ...agency, id: 'bus', name: 'Bus', status: 'rejected', errors: 3 }]
  const page = overview(feeds, true, true)
  expect(page).toContain('Review first publication')
  expect(page).toContain('href="#feed/bus/status"')
  expect(page).toContain('No agencies are published yet.')
  expect(overview(feeds, false, true)).not.toContain('Review first publication')
})

it('keeps live and pending data distinct and avoids republishing past an unreviewed draft', () => {
  const page = overview([{ ...agency, published: true, unpublished: true, status: 'rejected', errors: 2 }], true, true)
  expect(page).toContain('href="#feed/rail/status"')
  expect(page).toContain('Publish the changes')
  expect(page).not.toContain('Publish again')
  expect(page).toContain('Published now')
})

it('keeps expired service in the review list while its earlier publication is live', () => {
  const page = overview([{ ...agency, published: true, serviceEnd: '2020-01-01' }], true, true)
  expect(page).toContain('href="#feed/rail/status"')
  expect(page).toContain('Expired')
})
