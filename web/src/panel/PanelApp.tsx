import { QualityScreen } from './QualityScreen'
import { AgencyForm } from './AgencyForm'
import { LoadError } from './LoadError'
import { StartGuide } from './StartGuide'
import { locale, t, msg, useLang } from '../i18n'
import { Clock3, CalendarDays, ChevronRight, Radio, CircleAlert, CircleCheck, ClipboardCheck, History, LoaderCircle, MapPin, Rocket, Route, type LucideIcon } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, useSyncExternalStore, type FormEvent, type KeyboardEvent } from 'react'
import { feedHealth, modeLabel } from '../format'
import { App } from '../App'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'
import { PasswordInput } from './PasswordInput'
import { AdminApi, AdminError, UnauthorizedError, type AdminFeed, type AdminFeedDetail, type AdminHealth, type AdminUser, type DomainStatus, type LicenseStatus, type PublishRequestRow, type PublishResult } from './adminApi'
import { AddFeedForm } from './AddFeedForm'
import { SettingsScreen, type SettingsRoute } from './SettingsScreen'
import { Modal, useConfirm } from './Dialog'
import { PublishImpactModal } from './PublishImpactModal'
import { hasUnsaved, leaveUnsaved } from './useLeaveWarning'
import { RealtimeEditor } from './RealtimeEditor'
import { ServicesEditor } from './ServicesEditor'
import { StopsEditor } from './StopsEditor'
import { HealthPill, Overview } from './Overview'
import { HistoryList } from './enterprise/HistoryList'
import { LinesEditor, lineTitle } from './LinesEditor'
import { TripsEditor } from './TripsEditor'
import { NavigationDrawer, PanelNavigation } from './PanelNavigation'

const compactScreen = window.matchMedia('(max-width: 860px)')
function subscribeScreen(onChange: () => void) {
  compactScreen.addEventListener('change', onChange)
  return () => compactScreen.removeEventListener('change', onChange)
}

const api = new AdminApi()
type TripOrigin = 'status' | { id: string; name: string } | null
type Notice = { kind: 'ok' | 'error'; text: string }
type Tab = 'lines' | 'stops' | 'dates' | 'live' | 'status' | 'history' | 'trips'
const TABS: { id: Tab; label: string; icon: LucideIcon }[] = [
  { id: 'lines', label: msg('Lines'), icon: Route },
  { id: 'trips', label: msg('Trips'), icon: Clock3 },
  { id: 'stops', label: msg('Stops'), icon: MapPin },
  { id: 'dates', label: msg('Calendar'), icon: CalendarDays },
  { id: 'live', label: msg('Live data'), icon: Radio },
  { id: 'status', label: msg('Checks'), icon: ClipboardCheck },
  { id: 'history', label: msg('History'), icon: History },
]
const PUBLISH_ERRORS: Record<string, string> = {
  no_publishable_feeds: msg('There is no valid data to publish.'),
  map_not_found: msg('The map file was not found.'),
  import_failed: msg('The routing engine could not load the data.'),
  engine_start_failed: msg('The new routing engine could not be started.'),
  engine_not_ready: msg('The new routing engine was not ready in time.'),
  interrupted: msg('Publishing stopped halfway when the server restarted; publish again.'),
  no_previous_release: msg('There is no previous version to return to.'),
  previous_files_missing: msg('The previous version’s files no longer exist.'),
}

function describeError(error: unknown) {
  return error instanceof AdminError ? error.message : t('The action could not be completed. Try again.')
}

function describePublish(result: PublishResult) {
  if (result.status !== 'active') {
    const code = result.error ?? ''
    if (code.startsWith('smoke_test_failed:')) return t('Publishing cancelled: the new engine found no route for "{v0}". The running engine did not change.', { v0: code.split(':')[1] })
    return t('Publishing cancelled: {v0} The running engine did not change.', { v0: t(PUBLISH_ERRORS[code] ?? msg('Something unexpected went wrong.')) })
  }
  const excluded = result.excluded.length > 0 ? t(' Not published: {v0}.', { v0: result.excluded.join(', ') }) : ''
  const rejected = result.rejected?.length ? t(' Changes to {v0} failed the check, so riders keep seeing the old version; see the Check tab.', { v0: result.rejected.join(', ') }) : ''
  const outside = result.outsidePackage?.length ? t(' There is {v0} data, but it is not in the city’s package and is not shown to riders.', { v0: result.outsidePackage.map((mode) => modeLabel(mode)).join(', ') }) : ''
  const lost = result.impact && result.impact.lostCorridors > 0 ? t(' {lost} sample corridor lost its route.| {lost} sample corridors lost their routes.', { lost: result.impact.lostCorridors }) : ''
  const slower = result.impact && result.impact.slowerCorridors > 0 ? t(' {slower} sample corridor is up to {minutes} min slower.| {slower} sample corridors are up to {minutes} min slower.', { slower: result.impact.slowerCorridors, minutes: result.impact.maxAddedMinutes }) : ''
  return t('Published: {v0}.{excluded}{rejected}{outside}', { v0: result.feeds.join(', '), excluded, rejected, outside }) + lost + slower
}

function Login({ onSignedIn, notice }: { onSignedIn: () => void; notice: string | null }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(notice)
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.login(email, password)
      onSignedIn()
    } catch (failure) {
      setError(failure instanceof UnauthorizedError ? failure.message || t('Wrong email or password.') : describeError(failure))
      setPassword('')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="login">
      <section className="login-story" aria-hidden="true">
        <LoginLines />
        <div className="login-story-text">
          <p className="login-story-title">{t("Your city's transit data, in one panel.")}</p>
          <ul>
            <li><Route size={18} />{t('Correct lines, stops and times.')}</li>
            <li><ClipboardCheck size={18} />{t('The data is checked automatically before every publish.')}</li>
            <li><History size={18} />{t('Every change is recorded with who made it.')}</li>
          </ul>
        </div>
      </section>
      <div className="login-side">
        <div className="login-top">
          <div className="brand">
            <Logo size={36} />
            <div>
              <h1>Transitloom</h1>
              <p>{t('Data Panel')}</p>
            </div>
          </div>
          <Preferences />
        </div>
        <form className="login-card" onSubmit={submit}>
          <div className="login-heading">
            <h2>{t('Sign in to the panel')}</h2>
            <p className="muted">{t('Use the email and password your city admin gave you.')}</p>
          </div>
          <label className="field">
            <span>{t('Email')}</span>
            <input type="email" value={email} autoComplete="username" required autoFocus onChange={(event) => setEmail(event.target.value)} />
          </label>
          <label className="field">
            <span>{t('Password')}</span>
            <PasswordInput value={password} autoComplete="current-password" required onChange={(event) => setPassword(event.target.value)} />
          </label>
          {error && <p role="alert" className="form-error">{error}</p>}
          <button type="submit" className="primary" disabled={busy}>{busy ? t('Signing in…') : t('Sign in')}</button>
          <p className="muted login-help">{t('If you forgot your password, ask your city admin to reset it. After five wrong tries the account is locked for 15 minutes.')}</p>
        </form>
      </div>
    </main>
  )
}

/** Route lines with stations on the sign-in screen's colored side, purely decorative. */
function LoginLines() {
  return (
    <svg className="login-lines" viewBox="0 0 720 900" preserveAspectRatio="xMidYMid slice" fill="none" strokeLinecap="round" strokeLinejoin="round">
      <path d="M-20 700H180L380 500H560L740 320" stroke="#ffffff" strokeOpacity="0.28" strokeWidth="6" />
      <path d="M-20 160H140L300 320V560L440 700H740" stroke="var(--color-accent)" strokeOpacity="0.7" strokeWidth="6" />
      <path d="M120 -20V120L260 260H500L600 160V-20" stroke="#ffffff" strokeOpacity="0.14" strokeWidth="6" />
      <g fill="var(--color-primary)" strokeWidth="4">
        <circle cx="180" cy="700" r="9" stroke="#ffffff" />
        <circle cx="560" cy="500" r="9" stroke="#ffffff" />
        <circle cx="300" cy="320" r="9" stroke="var(--color-accent)" />
        <circle cx="440" cy="700" r="9" stroke="var(--color-accent)" />
        <circle cx="260" cy="260" r="9" stroke="#ffffff" strokeOpacity="0.6" />
      </g>
    </svg>
  )
}

function PasswordForm({ onDone, onCancel }: { onDone: () => void; onCancel: () => void }) {
  const [current, setCurrent] = useState('')
  const [replacement, setReplacement] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.changePassword(current, replacement)
      onDone()
    } catch (failure) {
      setError(describeError(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={t('Change password')} onClose={onCancel}>
    <form onSubmit={submit}>
      <label className="field"><span>{t('Current password')}</span><PasswordInput value={current} autoComplete="current-password" required onChange={(event) => setCurrent(event.target.value)} /></label>
      <label className="field"><span>{t('New password (at least 12 characters)')}</span><PasswordInput value={replacement} autoComplete="new-password" minLength={12} required onChange={(event) => setReplacement(event.target.value)} /></label>
      {error && <p role="alert" className="form-error">{error}</p>}
      <div className="modal-actions">
        <button type="button" className="secondary" onClick={onCancel}>{t('Cancel')}</button>
        <button type="submit" className="primary" disabled={busy}>{t('Change password')}</button>
      </div>
    </form>
    </Modal>
  )
}

/** Where the panel is, kept in the address so that reload and the back button work. */
function readRoute(hash = window.location.hash.slice(1)) {
  const selectedId = hash.startsWith('feed/') ? hash.split('/')[1] || null : null
  const settingsRoute: SettingsRoute | null = hash === 'settings' || hash === 'users' || hash === 'domain' || hash === 'updates' || hash === 'license' ? hash : null
  return { showingPublications: hash === 'publishing', settingsRoute, showingPreview: hash === 'preview', selectedId }
}

/** A feed's tab, as in #feed/<id>/dates, so that a link can open a feed where its next step is done. */
function readTab(): Tab {
  const tab = window.location.hash.slice(1).split('/')[2]
  return TABS.some((item) => item.id === tab) ? (tab as Tab) : 'lines'
}

function go(hash: string) {
  window.location.hash = hash
}

export function PanelApp() {
  useLang()
  const compact = useSyncExternalStore(subscribeScreen, () => compactScreen.matches)
  useEffect(() => {
    document.title = t('Transitloom Data Panel')
  })
  const [user, setUser] = useState<AdminUser | null | undefined>(undefined)
  const [loginNotice, setLoginNotice] = useState<string | null>(null)
  const [changingPassword, setChangingPassword] = useState(false)
  const [addingFeed, setAddingFeed] = useState(false)
  const [alerts, setAlerts] = useState<{ at: string; message: string }[]>([])
  const [systemHealth, setSystemHealth] = useState<AdminHealth | null>(null)
  const [feeds, setFeeds] = useState<AdminFeed[] | null>(null)
  const [{ showingPublications, settingsRoute, showingPreview, selectedId }, setRoute] = useState(readRoute)
  const [license, setLicense] = useState<LicenseStatus | null>(null)
  // Only a self-hosted install's API answers this.
  const [domain, setDomain] = useState<DomainStatus | null>(null)
  const [detail, setDetail] = useState<AdminFeedDetail | null>(null)
  const [feedsError, setFeedsError] = useState<string | null>(null)
  const [detailError, setDetailError] = useState<string | null>(null)
  const feedsRequest = useRef(0)
  const detailRequest = useRef(0)
  const [tab, setTab] = useState<Tab>(readTab)
  const [agencyRevision, setAgencyRevision] = useState(0)
  const [tripOrigin, setTripOrigin] = useState<TripOrigin>(null)
  const [notice, setNotice] = useState<Notice | null>(null)
  const [busy, setBusy] = useState<'check' | 'drop' | 'publish' | 'repair' | null>(null)
  const [publishReview, setPublishReview] = useState<{ request: PublishRequestRow | null } | null>(null)
  const [approvalReloadKey, setApprovalReloadKey] = useState(0)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    let agreed = false
    // A link is stopped before it moves, so staying leaves the history as it was.
    const clicked = (event: MouseEvent) => {
      const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[href^="#"]') : null
      if (!link || link.hash === window.location.hash || !hasUnsaved() || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
      event.preventDefault()
      void leaveUnsaved(confirm, () => {
        agreed = true
        window.location.hash = link.hash
      })
    }
    // Back, forward and a typed address cannot be stopped: the old address is put back while the user decides.
    const changed = (event: HashChangeEvent) => {
      if (!agreed && hasUnsaved()) {
        window.history.pushState(null, '', event.oldURL)
        void leaveUnsaved(confirm, () => {
          agreed = true
          window.history.back()
        })
        return
      }
      agreed = false
      const next = readRoute()
      setRoute(next)
      setAddingFeed(false)
      setChangingPassword(false)
      setPublishReview(null)
      if (readRoute(new URL(event.oldURL).hash.slice(1)).selectedId !== next.selectedId) setDetailError(null)
      // Moving between a feed's tabs by address keeps what is loaded.
      setDetail((loaded) => (loaded && loaded.feed.id === next.selectedId ? loaded : null))
      setTab(readTab())
      setTripOrigin(null)
      setNotice(null)
      // A screen reader is told where it arrived, and the keyboard carries on from there.
      requestAnimationFrame(() => {
        document.querySelector('.workspace')?.scrollTo(0, 0)
        document.getElementById('page-title')?.focus({ preventScroll: true })
      })
    }
    document.addEventListener('click', clicked, true)
    window.addEventListener('hashchange', changed)
    return () => {
      document.removeEventListener('click', clicked, true)
      window.removeEventListener('hashchange', changed)
    }
    // confirm only sets state, so the first render's copy stays valid.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const signedOut = useCallback((message: string | null = null) => {
    setUser(null)
    feedsRequest.current++
    detailRequest.current++
    setFeeds(null)
    setFeedsError(null)
    setDetailError(null)
    setNotice(null)
    setAddingFeed(false)
    setPublishReview(null)
    setSystemHealth(null)
    setDomain(null)
    setLicense(null)
    setDetail(null)
    setChangingPassword(false)
    setLoginNotice(message)
    go('')
  }, [])

  const handleUnauthorized = useCallback(() => signedOut(t('Your session has ended. Sign in again.')), [signedOut])

  const loadUser = useCallback(async () => {
    try {
      setUser(await api.me())
      setLoginNotice(null)
    } catch (error) {
      setUser(null)
      if (!(error instanceof UnauthorizedError)) setLoginNotice(describeError(error))
    }
  }, [])

  const refresh = useCallback(async () => {
    const request = ++feedsRequest.current
    setFeedsError(null)
    try {
      const loaded = await api.feeds()
      if (request !== feedsRequest.current) return
      setFeeds(loaded)
      const messages = await api.alerts()
      if (request === feedsRequest.current) setAlerts(messages)
    } catch (error) {
      if (request !== feedsRequest.current) return
      if (error instanceof UnauthorizedError) handleUnauthorized()
      else setFeedsError(describeError(error))
    }
  }, [handleUnauthorized])

  const refreshDetail = useCallback(async () => {
    if (!user || !selectedId || readRoute().selectedId !== selectedId) return
    const request = ++detailRequest.current
    const current = () => request === detailRequest.current && readRoute().selectedId === selectedId
    setDetailError(null)
    try {
      const result = await api.feed(selectedId)
      if (current()) setDetail(result)
    } catch (error) {
      if (!current()) return
      if (error instanceof UnauthorizedError) handleUnauthorized()
      else setDetailError(describeError(error))
    }
  }, [user, selectedId, handleUnauthorized])

  useEffect(() => {
    void loadUser()
  }, [loadUser])

  useEffect(() => {
    if (user) void refresh()
  }, [user, refresh])

  // Only admins may see the server's state; a failed request simply leaves the block out.
  useEffect(() => {
    if (user?.role === 'admin') api.health().then(setSystemHealth, () => setSystemHealth(null))
  }, [user, feeds])

  useEffect(() => {
    if (user?.role !== 'admin') return
    let current = true
    api.domain().then(value => { if (current) setDomain(value) }, () => { if (current) setDomain(null) })
    api.license().then(value => { if (current) setLicense(value) }, () => { if (current) setLicense(null) })
    return () => { current = false }
  }, [user])

  useEffect(() => {
    void refreshDetail()
  }, [refreshDetail])

  if (user === undefined) return <main className="login"><p role="status" className="muted">{t('Loading…')}</p></main>
  if (user === null) return <Login onSignedIn={() => void loadUser()} notice={loginNotice} />
  // The rider screen, on this city's published data and with this session; it brings its own full-screen map.
  if (showingPreview) return <App noPublication={user.role === 'admin' && feeds !== null && !feeds.some(feed => feed.published)} />

  async function act(kind: NonNullable<typeof busy>, action: () => Promise<string | Notice>) {
    const stillHere = () => kind === 'publish' || readRoute().selectedId === selectedId
    setBusy(kind)
    setNotice(null)
    try {
      const result = await action()
      if (stillHere()) setNotice(typeof result === 'string' ? { kind: 'ok', text: result } : result)
      await refresh()
      if (stillHere()) await refreshDetail()
    } catch (error) {
      if (error instanceof UnauthorizedError) handleUnauthorized()
      else if (stillHere()) setNotice({ kind: 'error', text: describeError(error) })
    } finally {
      if (stillHere() && kind !== 'publish') document.querySelector('.workspace')?.scrollTo(0, 0)
      setBusy(null)
    }
  }

  function moveTab(event: KeyboardEvent) {
    const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0
    if (!step && event.key !== 'Home' && event.key !== 'End') return
    event.preventDefault()
    const current = TABS.findIndex((item) => item.id === tab)
    const index = event.key === 'Home' ? 0 : event.key === 'End' ? TABS.length - 1 : (current + step + TABS.length) % TABS.length
    showTab(TABS[index].id)
  }

  function publish() {
    setPublishReview({ request: null })
  }

  function confirmPublish() {
    const request = publishReview?.request ?? null
    setPublishReview(null)
    void act('publish', async () => {
      const result = request ? await api.approvePublishRequest(request.id) : await api.publish()
      setApprovalReloadKey((value) => value + 1)
      return describePublish(result)
    })
  }

  /** Switches a feed's tab and keeps it in the address, without a new history entry or a reload of the feed. */
  function showTab(next: Tab, origin: TripOrigin = null) {
    if (next === tab || !selectedId) return
    // Cancelling a tab click should put the keyboard back on the selected tab.
    if (hasUnsaved() && document.activeElement?.getAttribute('role') === 'tab') {
      document.getElementById(`tab-${tab}`)?.focus({ preventScroll: true })
    }
    void leaveUnsaved(confirm, () => {
      setTripOrigin(origin)
      setTab(next)
      setNotice(null)
      window.history.replaceState(null, '', `#feed/${selectedId}${next === 'lines' ? '' : `/${next}`}`)
      requestAnimationFrame(() => {
        document.querySelector('.workspace')?.scrollTo(0, 0)
        const control = document.getElementById(`tab-${next}`) ?? document.getElementById('section-select')
        control?.focus({ preventScroll: true })
      })
    })
  }

  /** Saved edits wait as a draft on the server, so signing out loses nothing; the user is told so before going. */
  async function logOut() {
    const names = unpublished.map((item) => item.name).join(', ')
    if (unpublished.length > 0 && !(await confirm({
      title: t('There are changes in the draft'),
      body: user?.role === 'admin'
        ? t('The changes you saved for {v0} are kept as a draft and stay if you sign out. Riders see them once you publish.', { v0: names })
        : t('The changes you saved for {v0} are kept as a draft and stay if you sign out. Riders see them once your city admin publishes.', { v0: names }),
      action: t('Keep the draft and sign out'),
    }))) return
    await api.logout().finally(() => signedOut())
  }

  async function rollback() {
    const yes = await confirm({ title: t('Return to the previous version?'), body: t('The previous publish comes back. Automatic publishing stops until you publish again.'), action: t('Return to the previous version') })
    if (!yes) return
    void act('publish', async () => {
      const result = await api.rollback()
      return result.status === 'active' ? t('Returned to the previous version: {v0}. Automatic publishing is stopped; press "Publish" once the data is fixed.', { v0: result.feeds.join(', ') }) : describePublish(result)
    })
  }

  async function dropCorrections() {
    const yes = await confirm({
      title: t('Undo all changes?'),
      body: detail!.editCount === 0
        ? t('Check the source file again and return to the original data?')
        : t('The {editCount} changes made to this data are deleted for good and it goes back to the source file. Extended dates, added lines and corrected stops go too; this cannot be undone. Riders keep seeing the current version until you publish.', { editCount: detail!.editCount }),
      action: t('Undo'),
      danger: true,
    })
    if (!yes) return
    void act('drop', async () => {
      await api.dropCorrections(selectedId!)
      if (readRoute().selectedId === selectedId) setAgencyRevision((value) => value + 1)
      return t('Changes undone, the data is back to its source file. Riders will see it once published.')
    })
  }

  const feed = detail?.feed
  const unpublished = feeds?.filter((item) => item.unpublished) ?? []
  const health = feed ? feedHealth(feed) : null
  const scopedLine = tripOrigin && tripOrigin !== 'status' ? tripOrigin : null
  const showSetup = tab === 'lines' || tab === 'stops'
  const changed = () => {
    void refresh()
    void refreshDetail()
  }
  // The license screen is only for admins, and only where a license is required.
  const canOpenLicense = user.role === 'admin' && license?.required === true
  const settings = user.role === 'admin' ? settingsRoute : null
  const active = selectedId ? `feed/${selectedId}` : showingPublications ? 'publishing' : settings ? 'settings' : ''
  const showingHome = active === ''
  const navigation = (
    <PanelNavigation user={user} feeds={feeds} active={active}
      onAdd={() => setAddingFeed(true)} onPassword={() => setChangingPassword(true)}
      onLogout={() => void leaveUnsaved(confirm, () => void logOut())} />
  )

  return (
    <div className="panel-page">
      <button type="button" className="skip-link" onClick={() => document.getElementById('main-content')?.focus()}>{t('Skip to main content')}</button>
      {dialog}
      {publishReview && (
        <PublishImpactModal
          api={api}
          approvingFrom={publishReview.request?.requestedBy ?? null}
          onConfirm={confirmPublish}
          onCancel={() => setPublishReview(null)}
        />
      )}
      {addingFeed && <AddFeedForm api={api} onClose={() => setAddingFeed(false)} onUnauthorized={() => signedOut()} onAdded={(added) => { setAddingFeed(false); void refresh(); window.location.hash = `feed/${added.id}` }} />}
      {changingPassword && <PasswordForm onDone={() => signedOut(t('Your password changed. Sign in with the new one.'))} onCancel={() => setChangingPassword(false)} />}

      {!compact && navigation}
      <div className="workspace">
        <header className="topbar">
          {compact && <NavigationDrawer>{navigation}</NavigationDrawer>}
          <div id="page-title" className="feed-title" tabIndex={-1}>
            {user.cityName && (
              <a href="#" className="city-link" title={user.cityName}><MapPin size={16} aria-hidden="true" /><span>{user.cityName}</span><ChevronRight size={15} aria-hidden="true" /></a>
            )}
            {showingPublications && <h2>{t('Publications')}</h2>}
            {showingHome && <h2>{t('Overview')}</h2>}
            {settings && <h2>{t('Settings')}</h2>}
            {selectedId && (feed ? (
              <>
                <h2 title={feed.name}>{feed.name}</h2>
                <HealthPill health={health!} />
              </>
            ) : <h2>{feeds?.find(item => item.id === selectedId)?.name ?? (detailError ? t('Agency') : t('Loading…'))}</h2>)}
          </div>
          <div className="topbar-actions">
            {user.role === 'admin' && !showingHome && !showingPublications && unpublished.length > 0 && (
              <button type="button" className="primary" disabled={busy !== null} onClick={() => void publish()}>
                {busy === 'publish' ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <Rocket size={16} aria-hidden="true" />}
                {busy === 'publish' ? t('Publishing…') : compact ? t('Publish') : t('Publish the changes')}
              </button>
            )}
            {!compact && <time className="panel-today">{new Intl.DateTimeFormat(locale(), { dateStyle: 'long' }).format(new Date())}</time>}
            <Preferences />
          </div>
        </header>

        {busy === 'publish' && (
          <p role="status" className="banner form-busy">
            <LoaderCircle size={16} className="spin" aria-hidden="true" />
            <span>{t('Checking the changes, then building and testing the new routing engine. This can take a few minutes; the running engine keeps serving meanwhile.')}</span>
          </p>
        )}
        {notice && (
          <p role={notice.kind === 'error' ? 'alert' : 'status'} className={`banner ${notice.kind === 'error' ? 'form-error' : 'form-ok'}`}>
            {notice.kind === 'error' ? <CircleAlert size={16} aria-hidden="true" /> : <CircleCheck size={16} aria-hidden="true" />}
            <span>{notice.text}</span>
          </p>
        )}

        <main id="main-content" className="feed-main" tabIndex={-1}>
          {feedsError && <LoadError message={feedsError} retry={refresh} />}
          {selectedId && detailError && <LoadError message={detailError} retry={refreshDetail} />}
          {settings && (
            <SettingsScreen active={settings} api={api} feeds={feeds ?? []} email={user.email} license={license} domain={domain}
              onPassword={() => setChangingPassword(true)} onLicense={setLicense} onDomain={setDomain} onUnauthorized={handleUnauthorized} />
          )}
          {(showingHome || showingPublications) && !feeds && !feedsError && <p role="status" className="muted">{t('Loading…')}</p>}
          {(showingHome || showingPublications) && feeds && (
            <Overview
              publishingPage={showingPublications}
              canOpenDomain={domain !== null}
              onAdd={() => setAddingFeed(true)}
              api={api}
              feeds={feeds}
              alerts={alerts}
              health={systemHealth}
              isAdmin={user.role === 'admin'}
              busy={busy !== null}
              publishing={busy === 'publish'}
              approvalReloadKey={approvalReloadKey}
              onPublish={publish}
              onApproveRequest={(request) => setPublishReview({ request })}
              onChanged={() => {
                setApprovalReloadKey((value) => value + 1)
                changed()
              }}
              onUnauthorized={handleUnauthorized}
              onRollback={() => void rollback()}
            />
          )}
          {selectedId && !detail && !detailError && <p role="status" className="muted">{t('Loading…')}</p>}
          {selectedId && detail && feed && (
            <>
              {feed.unpublished && tab !== 'history' && (
                <div className="quality-draft">
                  <span>{t('Unpublished changes')}</span>
                  <button type="button" className="secondary" onClick={() => showTab('history')}><History size={16} aria-hidden="true" />{t('See the draft')}</button>
                </div>
              )}
              {showSetup && health!.action && health!.action.tab !== tab && (
                <div className={`next-step next-step-${health!.tone}`}>
                  <span><strong>{health!.label}.</strong> {health!.hint}</span>
                  <button type="button" className="secondary" onClick={() => showTab(health!.action!.tab)}>{health!.action.label}</button>
                </div>
              )}
              {showSetup && detail.hasFile && !feed.published && (feed.status === null || feed.corrected) && <StartGuide api={api} feedId={selectedId} revision={detail} onOpen={showTab} />}

              {compact ? (
                <label className="field section-picker">
                  <span>{t('Data sections')}</span>
                  <select id="section-select" value={tab} onChange={(event) => showTab(event.target.value as Tab)}>
                    {TABS.map((item) => <option key={item.id} value={item.id}>{t(item.label)}{item.id === 'status' && feed.errors > 0 ? ` (${feed.errors.toLocaleString(locale())})` : ''}</option>)}
                  </select>
                </label>
              ) : (
                <div role="tablist" aria-label={t('Data sections')} className="tabs" onKeyDown={moveTab}>
                  {TABS.map((item) => (
                    <button key={item.id} id={`tab-${item.id}`} type="button" role="tab" aria-selected={tab === item.id} aria-controls="tab-panel" tabIndex={tab === item.id ? 0 : -1} className={`tab ${tab === item.id ? 'selected' : ''}`} onClick={() => showTab(item.id)}>
                      <item.icon size={16} aria-hidden="true" />
                      {t(item.label)}
                      {item.id === 'status' && feed.errors > 0 && <span className="tab-count">{feed.errors.toLocaleString(locale())}<span className="visually-hidden">{' '}{t('problems')}</span></span>}
                    </button>
                  ))}
                </div>
              )}

              <div id="tab-panel" role={compact ? undefined : "tabpanel"} aria-labelledby={compact ? undefined : `tab-${tab}`}>
              {tab === 'status' && (
                <QualityScreen
                  key={selectedId}
                  api={api}
                  detail={detail}
                  busy={busy}
                  onUnauthorized={handleUnauthorized}
                  agencyForm={<AgencyForm key={agencyRevision} api={api} feedId={selectedId} onChanged={changed} onUnauthorized={handleUnauthorized} />}
                  onDrop={() => void dropCorrections()}
                  onOpen={(next) => showTab(next, next === 'trips' ? 'status' : null)}
                  onCheck={() => void act('check', async () => {
                    const result = await api.check(selectedId)
                    return result.status === 'accepted' && feedHealth(result).tone !== 'bad'
                      ? t('Check complete. No blocking errors found.')
                      : { kind: 'error', text: t('Check complete. Publishing is still blocked. Review the results below.') }
                  })}
                  onRepair={(change) => void act('repair', async () => {
                    await api.saveRepairs(selectedId, change)
                    return t('Repair setting saved to the draft. Check the changes to update the results.')
                  })}
                />
              )}
              {(tab === 'lines' || scopedLine) && (
                <div hidden={tab !== 'lines'}>
                  <LinesEditor key={selectedId} api={api} feedId={selectedId} active={tab === 'lines'} hasFile={detail.hasFile}
                    onTrips={(line) => showTab('trips', { id: line.id, name: lineTitle(line) })}
                    onChanged={changed} onUnauthorized={handleUnauthorized} />
                </div>
              )}
              {tab === 'live' && <RealtimeEditor key={selectedId} api={api} feedId={selectedId} initialUrl={detail.realtimeUrl} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {detail.hasFile && tab === 'dates' && <ServicesEditor key={selectedId} adminAgency={user.role === 'admin' ? feed.name : undefined} api={api} feedId={selectedId} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {detail.hasFile && tab === 'trips' && (
                <TripsEditor
                  key={scopedLine?.id ?? selectedId}
                  api={api}
                  feedId={selectedId}
                  line={scopedLine}
                  fromCheck={tripOrigin === 'status'}
                  onBack={tripOrigin ? () => showTab(scopedLine ? 'lines' : 'status') : undefined}
                  onChanged={changed}
                  onUnauthorized={handleUnauthorized}
                />
              )}
              {detail.hasFile && tab === 'stops' && <StopsEditor key={selectedId} api={api} feedId={selectedId} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {!detail.hasFile && (tab === 'dates' || tab === 'trips' || tab === 'stops') && (
                <div className="stop-placeholder">
                  <p>{t('This agency has no readable file. You can enter its lines by hand here.')}</p>
                  <button type="button" className="secondary" onClick={() => showTab('lines')}>{t('Open lines')}</button>
                </div>
              )}
              {tab === 'history' && <HistoryList key={selectedId} api={api} feedId={selectedId} unpublished={feed.unpublished} canOpenLicense={canOpenLicense} onUnauthorized={handleUnauthorized} />}
              </div>
            </>
          )}
        </main>
      </div>
    </div>
  )
}
