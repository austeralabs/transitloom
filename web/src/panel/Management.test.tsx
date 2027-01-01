import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { SettingsScreen } from './SettingsScreen'
import { PanelNavigation } from './PanelNavigation'
import { FeedAddresses } from './Publications'
import { UpdateDetails } from './UpdatesScreen'
import { AdminApi, type AdminFeed } from './adminApi'

vi.mock('./LinesEditor', () => ({}))

it('keeps the account menu and publications available to editors without admin settings', () => {
  const nav = (role: 'editor' | 'admin') => renderToStaticMarkup(<PanelNavigation
    user={{ role, email: 'user@example.test', cityName: 'Örnekşehir', feedNames: [] }}
    active="settings" feeds={[]} onAdd={() => {}} onPassword={() => {}} onLogout={() => {}} />)
  const editor = nav('editor')
  expect(editor).toContain('href="#publishing"')
  expect(editor).toContain('Change password')
  expect(editor).not.toContain('href="#settings"')
  expect(nav('admin')).toContain('href="#settings"')
})

function settings(canOpenDomain: boolean, canOpenLicense: boolean) {
  return renderToStaticMarkup(<SettingsScreen active="settings" api={new AdminApi()} feeds={[]} domain={canOpenDomain ? { host: null, secure: false } : null}
    license={canOpenLicense ? { required: true, restricted: true, inGracePeriod: false, expiresAt: null, organization: null } : null}
    email="admin@example.test" onPassword={() => {}} onLicense={() => {}} onDomain={() => {}} onUnauthorized={() => {}} />)
}

it('limits settings links to supported features and retains account access', () => {
  const basic = settings(false, false)
  expect(basic).toContain('Change password')
  for (const route of ['users', 'updates']) expect(basic).toContain('href="#' + route + '"')
  for (const route of ['domain', 'license']) {
    expect(basic).not.toContain('href="#' + route + '"')
    expect(settings(true, true)).toContain('href="#' + route + '"')
  }
})

it('shows only available public endpoints and never suggests an IP address', () => {
  const feeds = [{ id: 'tram', name: 'Tram', published: true, realtime: true }, { id: 'bus', name: 'Bus', published: true, realtime: false }] as AdminFeed[]
  const addresses = (origin: string) => renderToStaticMarkup(<FeedAddresses feeds={feeds} origin={origin} canOpenDomain />)
  const page = addresses('https://city.example.com')
  expect(page).toContain('https://city.example.com/feeds/tram/gtfs-rt')
  expect(page).toContain('/feeds/bus/gtfs.zip')
  expect(page).not.toContain('/feeds/bus/gtfs-rt')
  for (const origin of ['http://127.0.0.1', 'https://[::1]', 'http://localhost:5173']) {
    expect(addresses(origin)).toContain('href="#domain"')
    expect(addresses(origin)).not.toContain('gtfs.zip')
  }
})

it('only reports an up-to-date installation after a successful release check', () => {
  const status = { current: '1.2', releases: [], updater: true, checkedAt: '2026-12-17T12:11:00Z', checkEnabled: true, checkFailed: false, request: null, progress: null }
  const render = (overrides = {}) => renderToStaticMarkup(<UpdateDetails status={{ ...status, ...overrides }} now={0} busy={false} error={null} onPlan={() => {}} onCancel={() => {}} />)
  expect(render()).toContain('Transitloom is up to date.')
  for (const overrides of [{ checkFailed: true }, { checkEnabled: false }, { checkedAt: null }, { current: 'dev' }]) {
    expect(render(overrides)).not.toContain('Transitloom is up to date.')
  }
  const planned = render({ request: { version: '1.3', at: '2026-12-18T02:00:00Z' } })
  expect(planned).toContain('Cancel the update')
  expect(planned).not.toContain('Transitloom is up to date.')
})
