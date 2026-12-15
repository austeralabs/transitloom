import { AgencyForm } from './AgencyForm'
import { StartGuide } from './StartGuide'
import { locale, serverText, t, msg, useLang } from '../i18n'
import { ArrowLeft, CalendarDays, Download, Map as MapIcon, Radio, CircleAlert, CircleCheck, ClipboardCheck, History, KeyRound, LayoutDashboard, LoaderCircle, LogOut, Globe, MapPin, Plus, Rocket, Route, ShieldCheck, Users, type LucideIcon } from 'lucide-react'
import { useCallback, useEffect, useState, type FormEvent, type KeyboardEvent } from 'react'
import { feedHealth, modeLabel } from '../format'
import { App } from '../App'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'
import { PasswordInput } from './PasswordInput'
import { AdminApi, AdminError, ROLES, UnauthorizedError, type AdminFeed, type AdminFeedDetail, type AdminFinding, type AdminHealth, type AdminUser, type LicenseStatus, type PublishRequestRow, type PublishResult } from './adminApi'
import { AddFeedForm } from './AddFeedForm'
import { DomainScreen } from './DomainScreen'
import { Modal, useConfirm } from './Dialog'
import { PublishImpactModal } from './PublishImpactModal'
import { hasUnsaved, leaveUnsaved } from './useLeaveWarning'
import { RealtimeEditor, ServicesEditor, StopsEditor } from './FeedEditors'
import { HealthPill, Overview } from './Overview'
import { HistoryList } from './enterprise/HistoryList'
import { LicenseScreen } from './LicenseScreen'
import { LinesEditor } from './LinesEditor'
import { TripsEditor } from './TripsEditor'
import { UsersScreen } from './enterprise/UsersScreen'
import { UpdatesScreen } from './UpdatesScreen'

const api = new AdminApi()
// Trips have no tab of their own: they open from a line, or from a finding about their times.
type Tab = 'lines' | 'stops' | 'dates' | 'live' | 'status' | 'history' | 'trips'
const TABS: { id: Tab; label: string; icon: LucideIcon }[] = [
  { id: 'lines', label: msg('Lines'), icon: Route },
  { id: 'stops', label: msg('Stops'), icon: MapPin },
  { id: 'dates', label: msg('Calendar'), icon: CalendarDays },
  { id: 'live', label: msg('Live data'), icon: Radio },
  { id: 'status', label: msg('Checks'), icon: ClipboardCheck },
  { id: 'history', label: msg('History'), icon: History },
]
// Findings about the order of a trip's times, which the trips tab can list and fix.
const TIME_FINDINGS = ['stop_time_with_arrival_before_previous_departure_time', 'stop_time_with_only_arrival_or_departure_time', 'stop_time_with_departure_before_arrival_time']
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

function formatDate(date: string | null) {
  return date ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(new Date(`${date}T00:00:00`)) : t('Unknown')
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
function readRoute() {
  const hash = window.location.hash.slice(1)
  const [, feedId] = hash.startsWith('feed/') ? hash.split('/') : []
  return { showingUsers: hash === 'users', showingPreview: hash === 'preview', licenseRoute: hash === 'license', domainRoute: hash === 'domain', updatesRoute: hash === 'updates', selectedId: feedId ?? null }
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
  const [{ showingUsers, showingPreview, licenseRoute, domainRoute, updatesRoute, selectedId }, setRoute] = useState(readRoute)
  const [license, setLicense] = useState<LicenseStatus | null>(null)
  // Only a self-hosted install's API answers this.
  const [canOpenDomain, setCanOpenDomain] = useState(false)
  const [detail, setDetail] = useState<AdminFeedDetail | null>(null)
  const [tab, setTab] = useState<Tab>(readTab)
  const [onlyProblemTrips, setOnlyProblemTrips] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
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
      // Moving between a feed's tabs by address keeps what is loaded.
      setDetail((loaded) => (loaded && loaded.feed.id === next.selectedId ? loaded : null))
      setTab(readTab())
      setOnlyProblemTrips(false)
      setNotice(null)
      // A screen reader is told where it arrived, and the keyboard carries on from there.
      requestAnimationFrame(() => document.getElementById('page-title')?.focus({ preventScroll: true }))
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
    setFeeds(null)
    setSystemHealth(null)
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
    try {
      setFeeds(await api.feeds())
      setAlerts(await api.alerts())
    } catch (error) {
      if (error instanceof UnauthorizedError) handleUnauthorized()
      else setNotice({ kind: 'error', text: describeError(error) })
    }
  }, [handleUnauthorized])

  const refreshDetail = useCallback(async () => {
    if (!user || !selectedId) return
    try {
      setDetail(await api.feed(selectedId))
    } catch (error) {
      if (error instanceof UnauthorizedError) handleUnauthorized()
      else setNotice({ kind: 'error', text: describeError(error) })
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
    if (user?.role === 'admin') api.domain().then(() => setCanOpenDomain(true), () => setCanOpenDomain(false))
  }, [user])

  useEffect(() => {
    if (user) api.license().then(setLicense, () => setLicense(null))
  }, [user])

  useEffect(() => {
    void refreshDetail()
  }, [refreshDetail])

  if (user === undefined) return <main className="login"><p role="status" className="muted">{t('Loading…')}</p></main>
  if (user === null) return <Login onSignedIn={() => void loadUser()} notice={loginNotice} />
  // The rider screen, on this city's published data and with this session; it brings its own full-screen map.
  if (showingPreview) return <App />

  async function act(kind: NonNullable<typeof busy>, action: () => Promise<string>) {
    setBusy(kind)
    setNotice(null)
    try {
      setNotice({ kind: 'ok', text: await action() })
      await refresh()
      await refreshDetail()
    } catch (error) {
      if (error instanceof UnauthorizedError) handleUnauthorized()
      else setNotice({ kind: 'error', text: describeError(error) })
    } finally {
      setBusy(null)
    }
  }

  function moveTab(event: KeyboardEvent) {
    const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0
    if (!step) return
    const next = TABS[(TABS.findIndex((item) => item.id === (tab === 'trips' ? 'status' : tab)) + step + TABS.length) % TABS.length]
    void leaveUnsaved(confirm, () => {
      showTab(next.id)
      document.getElementById(`tab-${next.id}`)?.focus()
    })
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
  function showTab(next: Tab) {
    setTab(next)
    if (selectedId && next !== 'trips') window.history.replaceState(null, '', `#feed/${selectedId}${next === 'lines' ? '' : `/${next}`}`)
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
    const yes = await confirm({ title: t('Undo all changes?'), body: t('The {editCount} changes made to this data are deleted for good and it goes back to the source file. Extended dates, added lines and corrected stops go too; this cannot be undone. Riders keep seeing the current version until you publish.', { editCount: detail!.editCount }), action: t('Undo'), danger: true })
    if (!yes) return
    void act('drop', async () => {
      await api.dropCorrections(selectedId!)
      return t('Changes undone, the data is back to its source file. Riders will see it once published.')
    })
  }

  const feed = detail?.feed
  const unpublished = feeds?.filter((item) => item.unpublished) ?? []
  const health = feed ? feedHealth(feed) : null
  const errorFindings = detail?.findings.filter((finding) => finding.severity === 'ERROR') ?? []
  const otherFindings = detail?.findings.filter((finding) => finding.severity !== 'ERROR') ?? []
  const changed = () => {
    void refresh()
    void refreshDetail()
  }
  const brokenTripsFound = detail?.findings.some((finding) => ['foreign_key_violation', 'unusable_trip', 'unused_trip'].includes(finding.code))
  const timeProblemsFound = detail?.findings.some((finding) => TIME_FINDINGS.includes(finding.code))
  // The license screen is only for admins, and only where a license is required.
  const canOpenLicense = user.role === 'admin' && license?.required === true
  const showingLicense = licenseRoute && canOpenLicense
  const showingDomain = domainRoute && canOpenDomain
  const showingUpdates = updatesRoute && user.role === 'admin'
  const showingHome = !showingUsers && !showingLicense && !showingDomain && !showingUpdates && !selectedId

  const findingCard = (finding: AdminFinding) => (
    <li key={finding.code} className={`finding ${finding.severity === 'ERROR' ? 'finding-error' : ''}`}>
      <span className="finding-head">
        <span className="muted">{t('{v0} record|{v0} records', { v0: finding.count.toLocaleString(locale()) })}</span>
      </span>
      <p>{serverText(finding.explanation)}</p>
      {detail!.hasFile && TIME_FINDINGS.includes(finding.code) && (
        <button
          type="button"
          className="secondary finding-action"
          onClick={() => {
            setOnlyProblemTrips(true)
            setTab('trips')
          }}
        >{t('Show trips with problems')}</button>
      )}
      <details>
        <summary>{t('Technical details')}</summary>
        <code>{finding.code}</code>
        <pre>{finding.samples}</pre>
      </details>
    </li>
  )

  return (
    <div className="panel-page">
      <button type="button" className="skip-link" onClick={() => document.getElementById('page-title')?.focus()}>{t('Skip to main content')}</button>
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

      <aside className="side">
        <div className="brand">
          <Logo />
          <div>
            <h1>Transitloom</h1>
            <p>{t('Data Panel')}</p>
          </div>
        </div>

        <nav aria-label={t('Panel')} className="side-nav">
          <a href="#" className={`nav-item ${showingHome ? 'selected' : ''}`} aria-current={showingHome ? 'page' : undefined}>
            <LayoutDashboard size={18} aria-hidden="true" />
            <span>{t('Overview')}</span>
          </a>
          <a href="#preview" className="nav-item">
            <MapIcon size={18} aria-hidden="true" />
            <span>{t('Route preview')}</span>
          </a>
          <p className="nav-title">{t('Agencies')}</p>
          {feeds === null && notice?.kind !== 'error' && <p role="status" className="muted nav-note">{t('Loading…')}</p>}
          {feeds?.length === 0 && <p className="muted nav-note">{t('No agencies yet.')}</p>}
          {feeds?.map((item) => {
            const state = feedHealth(item)
            return (
              <a key={item.id} href={`#feed/${item.id}`} className={`nav-item ${item.id === selectedId ? 'selected' : ''}`} aria-current={item.id === selectedId ? 'page' : undefined} title={state.label}>
                <span className={`nav-dot dot-${state.tone}`} aria-hidden="true" />
                <span className="nav-label">{item.name}</span>
                <span className="visually-hidden">: {state.label}</span>
                {item.unpublished && <span className="nav-pending" title={t('Unpublished changes')}>{t('Draft')}</span>}
              </a>
            )
          })}
          {user.role === 'admin' && (
            <>
              <button type="button" className="nav-item" onClick={() => setAddingFeed(true)}>
                <Plus size={18} aria-hidden="true" />
                <span>{t('Add agency')}</span>
              </button>
              <p className="nav-title">{t('Administration')}</p>
              <a href="#users" className={`nav-item ${showingUsers ? 'selected' : ''}`} aria-current={showingUsers ? 'page' : undefined}>
                <Users size={18} aria-hidden="true" />
                <span>{t('Users')}</span>
              </a>
              {canOpenDomain && (
                <a href="#domain" className={`nav-item ${showingDomain ? 'selected' : ''}`} aria-current={showingDomain ? 'page' : undefined}>
                  <Globe size={18} aria-hidden="true" />
                  <span>{t('Domain')}</span>
                </a>
              )}
              <a href="#updates" className={`nav-item ${showingUpdates ? 'selected' : ''}`} aria-current={showingUpdates ? 'page' : undefined}>
                <Download size={18} aria-hidden="true" />
                <span>{t('Updates')}</span>
              </a>
              {canOpenLicense && (
                <a href="#license" className={`nav-item ${showingLicense ? 'selected' : ''}`} aria-current={showingLicense ? 'page' : undefined}>
                  <ShieldCheck size={18} aria-hidden="true" />
                  <span>{t('License')}</span>
                </a>
              )}
            </>
          )}
        </nav>

        <div className="side-user">
          <span className="avatar" aria-hidden="true">{user.email.charAt(0).toLocaleUpperCase('tr-TR')}</span>
          <p className="side-email">{user.email}<span className="side-role">{t(ROLES[user.role] ?? user.role)}</span></p>
          <button type="button" className="icon-button" aria-label={t('Change password')} title={t('Change password')} onClick={() => setChangingPassword(true)}><KeyRound size={18} aria-hidden="true" /></button>
          <button type="button" className="icon-button" aria-label={t('Sign out')} title={t('Sign out')} onClick={() => void leaveUnsaved(confirm, () => void logOut())}><LogOut size={18} aria-hidden="true" /></button>
        </div>
      </aside>

      <div className="workspace">
        <header className="topbar">
          <div id="page-title" className="feed-title" tabIndex={-1}>
            {showingHome && <h2>{t('Overview')}</h2>}
            {showingUsers && <h2>{t('Users')}</h2>}
            {showingDomain && <h2>{t('Domain')}</h2>}
            {showingUpdates && <h2>{t('Updates')}</h2>}
            {showingLicense && <h2>{t('License')}</h2>}
            {selectedId && (feed ? (
              <>
                <h2>{feed.name}</h2>
                <HealthPill health={health!} />
              </>
            ) : <h2>{t('Loading…')}</h2>)}
          </div>
          <div className="topbar-actions">
            {user.role === 'admin' && !showingHome && unpublished.length > 0 && (
              <button type="button" className="primary" disabled={busy !== null} onClick={() => void publish()}>
                {busy === 'publish' ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <Rocket size={16} aria-hidden="true" />}
                {busy === 'publish' ? t('Publishing…') : t('Publish the changes')}
              </button>
            )}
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

        <main className="feed-main">
          {showingUsers && <UsersScreen api={api} feeds={feeds ?? []} canOpenLicense={canOpenLicense} onUnauthorized={handleUnauthorized} />}
          {showingDomain && <DomainScreen api={api} onUnauthorized={handleUnauthorized} />}
          {showingUpdates && <UpdatesScreen api={api} onUnauthorized={handleUnauthorized} />}
          {showingLicense && license && <LicenseScreen api={api} license={license} onChanged={setLicense} onUnauthorized={handleUnauthorized} />}
          {showingHome && feeds && (
            <Overview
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
          {selectedId && !detail && <p role="status" className="muted">{t('Loading…')}</p>}
          {selectedId && detail && feed && (
            <>
              {feed.unpublished && tab !== 'history' && (
                <div className="draft-note">
                  <span>{user.role === 'admin'
                    ? t('This agency has changes waiting in the draft: they are saved, but riders will not see them until they are published.')
                    : t('This agency has changes waiting in the draft: they are saved, but riders will not see them until your city admin publishes.')}</span>
                  <button type="button" className="secondary" onClick={() => void leaveUnsaved(confirm, () => showTab('history'))}><History size={16} aria-hidden="true" />{t('See the draft')}</button>
                </div>
              )}
              {health!.action && health!.action.tab !== tab && (
                <div className={`next-step next-step-${health!.tone}`}>
                  <span><strong>{health!.label}.</strong> {health!.hint}</span>
                  <button type="button" className="secondary" onClick={() => void leaveUnsaved(confirm, () => showTab(health!.action!.tab))}>{health!.action.label}</button>
                </div>
              )}
              {detail.hasFile && !feed.published && (feed.status === null || feed.corrected) && <StartGuide api={api} feedId={selectedId} revision={detail} onOpen={showTab} />}

              <div role="tablist" aria-label={t('Data sections')} className="tabs" onKeyDown={moveTab}>
                {TABS.map((item) => (
                  <button key={item.id} id={`tab-${item.id}`} type="button" role="tab" aria-selected={tab === item.id} aria-controls="tab-panel" tabIndex={tab === item.id || (tab === 'trips' && item.id === 'status') ? 0 : -1} className={`tab ${tab === item.id || (tab === 'trips' && item.id === 'status') ? 'selected' : ''}`} onClick={() => void leaveUnsaved(confirm, () => showTab(item.id))}>
                    <item.icon size={16} aria-hidden="true" />
                    {t(item.label)}
                    {item.id === 'status' && errorFindings.length > 0 && <span className="tab-count">{errorFindings.length}<span className="visually-hidden">{' '}{t('problems')}</span></span>}
                  </button>
                ))}
              </div>

              <div id="tab-panel" role="tabpanel" aria-labelledby={`tab-${tab === 'trips' ? 'status' : tab}`}>
              {tab === 'status' && (
                <section aria-label={t('Check')} className="status-section">
                  {feed.status === 'accepted' && <p className="banner form-ok flush"><CircleCheck size={16} aria-hidden="true" /><span>{t('Passed the last check. {hint}', { hint: health!.hint })}</span></p>}
                  {feed.status !== 'accepted' && (feed.status !== null && feed.rejectionText
                    ? <p className="banner form-error flush"><CircleAlert size={16} aria-hidden="true" /><span>{serverText(feed.rejectionText)}</span></p>
                    : <p className="next-step next-step-idle"><span>{health!.hint}</span></p>)}

                  <dl className="facts">
                    {(feed.serviceStart || feed.serviceEnd) && <div><dt>{t('Validity')}</dt><dd>{formatDate(feed.serviceStart)} – {formatDate(feed.serviceEnd)}</dd></div>}
                    <div><dt>{t('Last check')}</dt><dd>{formatDate(feed.checkedFor)}</dd></div>
                  </dl>

                  {detail.hasFile && <AgencyForm key={selectedId} api={api} feedId={selectedId} onChanged={changed} onUnauthorized={handleUnauthorized} />}

                  {!detail.hasFile && <p className="notice">{t('The source link has not yet given a readable file. You can start the data from scratch in the Lines tab.')}</p>}

                  {detail.hasFile && (
                    <>
                      {feed.corrected && <p className="notice">{t('Changes and repairs made in the panel are re-applied automatically when new data arrives from the source. Undoing the changes returns it to the source.')}</p>}
                      {(brokenTripsFound || detail.removesBrokenTrips) && (
                        <label className="repair">
                          <input
                            type="checkbox"
                            checked={detail.removesBrokenTrips}
                            disabled={busy !== null}
                            onChange={(event) => {
                              const remove = event.target.checked
                              void act('repair', async () => {
                                await api.saveRepairs(selectedId!, { removeBrokenTrips: remove })
                                return t('Saved. Riders will see it once published.')
                              })
                            }}
                          />
                          <span>{t('Remove broken trip records: trips with fewer than two known stops or without a known line or calendar, and stop times at stops that do not exist')}</span>
                        </label>
                      )}
                      {(timeProblemsFound || detail.fixesStopTimes) && (
                        <label className="repair">
                          <input
                            type="checkbox"
                            checked={detail.fixesStopTimes}
                            disabled={busy !== null}
                            onChange={(event) => {
                              const fix = event.target.checked
                              void act('repair', async () => {
                                await api.saveRepairs(selectedId!, { fixStopTimes: fix })
                                return t('Saved. Riders will see it once published.')
                              })
                            }}
                          />
                          <span>{t('Fix backward or incomplete stop times: fill a missing arrival or departure time and move backward times forward')}</span>
                        </label>
                      )}
                      <div className="card-actions">
                        {user.role !== 'admin' && (
                          <button type="button" className="primary" disabled={busy !== null} onClick={() => void act('check', async () => {
                            const result = await api.check(selectedId!)
                            return result.status === 'accepted' ? t('Check complete: the data is fine. Tell the city administrator to publish it.') : t('Check complete: the data is still rejected, see the findings below. The last good published data did not change.')
                          })}>
                            {busy === 'check' && <LoaderCircle size={16} className="spin" aria-hidden="true" />}
                            {busy === 'check' ? t('Checking…') : t('Check the changes')}
                          </button>
                        )}
                        {(detail.editCount > 0 || feed.corrected) && (
                          <button type="button" className="secondary danger" disabled={busy !== null} onClick={() => void dropCorrections()}>
                            {busy === 'drop' ? t('Undoing…') : t('Undo all changes ({editCount})', { editCount: detail.editCount })}
                          </button>
                        )}
                      </div>
                    </>
                  )}

                  {errorFindings.length > 0 && (
                    <>
                      <h3>{t('To be fixed')}</h3>
                      <p className="muted">{t('These are errors in the file the agency sent; the data cannot be published like this. Fix the ones about the agency\'s details above, and the repair options above clear broken trip records and stop-time order errors automatically. For the rest, pass each finding\'s "Technical details" to whoever prepares the file.')}</p>
                      <ul className="findings">{errorFindings.map(findingCard)}</ul>
                    </>
                  )}
                  {otherFindings.length > 0 && (
                    <details className="more-findings">
                      <summary>{t('{length} kind of warning · does not block publishing|{length} kinds of warning · do not block publishing', { length: otherFindings.length })}</summary>
                      <ul className="findings">{otherFindings.map(findingCard)}</ul>
                    </details>
                  )}
                </section>
              )}

              {tab === 'lines' && <LinesEditor key={selectedId} api={api} feedId={selectedId} hasFile={detail.hasFile} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {tab === 'live' && <RealtimeEditor key={selectedId} api={api} feedId={selectedId} initialUrl={detail.realtimeUrl} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {tab === 'dates' && <ServicesEditor api={api} feedId={selectedId} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {tab === 'trips' && (
                <div className="editor-list">
                  <div><button type="button" className="secondary" onClick={() => void leaveUnsaved(confirm, () => showTab('status'))}><ArrowLeft size={16} aria-hidden="true" />{t('Back to the check')}</button></div>
                  <TripsEditor
                    key={selectedId}
                    api={api}
                    feedId={selectedId}
                    onlyProblems={onlyProblemTrips}
                    onOnlyProblemsChange={setOnlyProblemTrips}
                    onChanged={changed}
                    onUnauthorized={handleUnauthorized}
                  />
                </div>
              )}
              {tab === 'stops' && <StopsEditor api={api} feedId={selectedId} onChanged={changed} onUnauthorized={handleUnauthorized} />}
              {tab === 'history' && <HistoryList key={selectedId} api={api} feedId={selectedId} unpublished={feed.unpublished} canOpenLicense={canOpenLicense} onUnauthorized={handleUnauthorized} />}
              </div>
            </>
          )}
        </main>
      </div>
    </div>
  )
}
