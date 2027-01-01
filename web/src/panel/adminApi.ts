import { msg, serverText, t } from '../i18n'
export type AdminFeed = {
  id: string
  name: string
  status: 'accepted' | 'rejected' | null
  rejectionCode: string | null
  rejectionText: string | null
  checkedFor: string | null
  serviceStart: string | null
  serviceEnd: string | null
  errors: number
  warnings: number
  corrected: boolean
  unpublished: boolean
  /** In the running release, so its public addresses serve it. */
  published: boolean
  /** Has a live-data source, which its public GTFS-RT address passes on. */
  realtime: boolean
}

export type DomainStatus = { host: string | null; secure: boolean }

export type RepairKind = 'fixStopTimes' | 'removeBrokenTrips'
export type RepairImpact = { trips: number; stopTimes: number; emptiedLines: string[] }
export type AdminFinding = { code: string; severity: string; count: number; explanation: string; samples: string }

export type AdminFeedDetail = {
  feed: AdminFeed
  findings: AdminFinding[]
  editCount: number
  removesBrokenTrips: boolean
  fixesStopTimes: boolean
  hasFile: boolean
  /** Tables the validator could not read; the other findings are then incomplete. */
  unreadFiles: string[]
  realtimeUrl: string | null
}

export type AdminStop = { id: string; name: string; code: string | null; latitude: number | null; longitude: number | null; edited: boolean }
export type AdminRoute = { id: string; shortName: string | null; longName: string | null; type: string; edited: boolean }
export type AdminService = { id: string; days: boolean[]; startDate: string; endDate: string; edited: boolean; lines: string[] }
/** serviceIds also names the calendars that only have dates, which the weekly periods leave out. */
export type CalendarIssue = {
  serviceId: string; reason: 'missing' | 'expired' | 'expiring'; tripCount: number; lines: string[]; endDate: string
}
export type CalendarReview = { revision: string; issues: CalendarIssue[] }
export type CalendarChange = {
  confirmed: boolean; reference: string
  periods: { serviceId: string; days: boolean[]; startDate: string; endDate: string }[]
}
export type AdminCalendarDates = { serviceIds: string[]; dates: AdminCalendarDate[] }
export type AdminCalendarDate = { serviceId: string; date: string; exceptionType: string; edited: boolean }
export type AdminTrip = {
  id: string
  routeId: string
  routeName: string | null
  headsign: string | null
  serviceId: string
  stopCount: number
  firstDeparture: string | null
  lastArrival: string | null
  problemCount: number
  edited: boolean
  removed: boolean
}
export type AdminStopTime = { sequence: string; stopId: string; stopName: string; arrival: string; departure: string; edited: boolean; problem: boolean }
export type AdminTripDetail = { id: string; routeId: string; routeName: string | null; headsign: string | null; serviceId: string; stopTimes: AdminStopTime[]; removed: boolean }
export type StopTimeChange = { sequence: string; arrival: string; departure: string }
export type AdminServiceAlert = {
  id: string
  title: string
  description: string | null
  effect: string
  routeId: string | null
  stopId: string | null
  createdAt: string
  endsAt: string | null
}
export type VehicleSourceReport = {
  stats: { total: number; valid: number; stale: number; future: number; matched: number; uncertain: number; unmatched: number; offDuty: number }
  hasSchedule: boolean
}
export type VehicleSourceStatus = VehicleSourceReport & {
  revision: string
  state: 'waiting' | 'live' | 'error'
  lastAttemptAt: string | null
  lastSuccessAt: string | null
  nextAttemptAt: string | null
  errorCode: string | null
}
type VehicleSourceSettings = { enabled: boolean; url: string; authKind: 'none' | 'bearer' | 'apiKey'; intervalSeconds: 15 | 30 | 60 }
export type VehicleSourceDraft = VehicleSourceSettings & { revision?: string; secret?: string }
export type SavedVehicleSource = VehicleSourceSettings & { configured: true; revision: string; hasSecret: boolean; sourceStatus?: VehicleSourceStatus }
type FleetSource = { source: 'gps'; sourceStatus?: never } | { source: 'agencyApi'; sourceStatus: VehicleSourceStatus }
export type AdminRealtimeState = FleetSource & {
  activeVehicles: number
  matchedVehicles: number
  uncertainVehicles?: number
  unmatchedVehicles?: number
  offDutyVehicles?: number
  hasVehicleKey: boolean
  alerts: AdminServiceAlert[]
}
export type AdminVehicle = {
  id: string
  latitude: number
  longitude: number
  recordedAt: string
  bearing: number | null
  speedKmh: number | null
  routeId: string | null
  routeLabel: string | null
  tripId: string | null
  stopId: string | null
  stopName: string | null
  delaySeconds: number | null
  // Absent for GPS vehicles.
  matchStatus?: string
  matchMethod?: string
  matchReason?: string
}
export type AdminFleetSnapshot = FleetSource & { asOf: string; vehicles: AdminVehicle[] }
export type NewServiceAlert = { title: string; description: string; effect: string; routeId: string | null; stopId: string | null; endsAt: string | null }
export type RoutingImpact = { sampledCorridors: number; lostCorridors: number; slowerCorridors: number; maxAddedMinutes: number }
export type PublishResult = { status: string; error: string | null; feeds: string[]; excluded: string[]; rejected?: string[]; outsidePackage?: string[]; impact?: RoutingImpact | null }
export type FeedImpact = {
  feed: string
  isNew: boolean
  linesAdded: string[]
  linesRemoved: string[]
  stopsAdded: number
  stopsRemoved: number
  tripsBefore: number
  tripsAfter: number
}
export type PublishImpactPreview = { firstPublish: boolean; feeds: FeedImpact[] }
export type PublishRequestRow = {
  id: string
  requestedBy: string
  requestedAt: string
  feeds: string[]
  note: string
  status: 'pending' | 'approved' | 'rejected'
  reviewedBy: string | null
  reviewedAt: string | null
  reviewNote: string | null
}
export type AdminLine = { id: string; shortName: string | null; longName: string | null; type: string; tripCount: number; edited: boolean; carriesCars: boolean; approximate: boolean }
export type AdminLineStop = { id: string; name: string; code: string | null; latitude: number | null; longitude: number | null }
export type AdminRun = { from: string; to: string; every: number | null; count: number }
export type AdminSchedule = { serviceId: string; days: boolean[] | null; startDate: string | null; endDate: string | null; templateTripId: string; tripCount: number; minutes: number; runs: AdminRun[] }
export type AdminDirection = { templateTripId: string; headsign: string | null; ring: boolean; stops: AdminLineStop[]; schedules: AdminSchedule[] }
export type AdminLineDetail = { line: AdminLine; directions: AdminDirection[] }
export type TimeBand = { from: string; to: string; every: number | null }
export type NewSchedule = { days: boolean[]; startDate: string; endDate: string; bands: TimeBand[] }

export class UnauthorizedError extends Error {}
export class AdminError extends Error {
  /** Stop sequences the server found wrong, when it can tell. */
  readonly sequences: string[]
  readonly status?: number
  readonly errorCode?: string
  readonly report?: VehicleSourceReport

  constructor(message: string, sequences: string[] = [], status?: number, errorCode?: string, report?: VehicleSourceReport) {
    super(message)
    this.sequences = sequences
    this.status = status
    this.errorCode = errorCode
    this.report = report
  }
}

/** A feature that needs a license was asked for on a self-hosted install without one. */
export class LicenseRequiredError extends AdminError {}

export type LicenseStatus = { required: boolean; restricted: boolean; organization: string | null; expiresAt: string | null; inGracePeriod: boolean }
export type UpdateRelease = { version: string; name: string; notes: string; url: string; publishedAt: string }
export type UpdateState = 'running' | 'done' | 'failed' | 'rolled_back' | 'rollback_failed'
export type UpdateStep = 'verify' | 'backup' | 'pull' | 'restart' | 'check' | 'rollback' | 'restore'
export type UpdateStatus = {
  /** Running version, e.g. "0.1.0"; "dev" for a development build. */
  current: string
  /** False when the install turned off the release check. */
  checkEnabled: boolean
  checkedAt: string | null
  /** The last check failed (network etc.). */
  checkFailed: boolean
  /** Releases newer than current, newest first. */
  releases: UpdateRelease[]
  /** The host updater service runs; without it the panel cannot update. */
  updater: boolean
  /** A planned update not yet started; `at` is when it starts (RFC3339). */
  request: { version: string; at: string } | null
  /** The last update run. */
  progress: { state: UpdateState; step: UpdateStep; from: string; to: string; updatedAt: string } | null
}
export type AdminUser = { cityName: string; email: string; role: 'admin' | 'editor'; feedNames: string[] }
export type UserAccess = { role: 'admin' | 'editor'; feedNames: string[] }
export const ROLES: Record<string, string> = { admin: msg('City administrator'), editor: msg('Agency editor') }

export type PanelUserRow = UserAccess & { id: string; email: string; disabled: boolean; locked: boolean; self: boolean }
export type AgencyInfo = { name: string | null; url: string | null; timeZone: string | null; phone: string | null; language: string | null }
export type TimetableImportResult = { lines: { name: string; direction: string | null; stops: number; trips: number; sheet: string | null }[]; problems: { line: number; message: string; sheet: string | null }[]; missingStops: string[] }
export type SuggestedPlace = { latitude: number; longitude: number; exact: boolean }
export type TimetableFile = { csv: string } | { workbook: string }
export type PlacedStop = { name: string; latitude: number; longitude: number }
export type TimetableImportRequest = { days: boolean[]; startDate: string; endDate: string; type: number; newStops: PlacedStop[] }
export type StopImportResult = { new: number; existing: number; stops: { name: string; latitude: number; longitude: number }[]; problemCount: number; problems: { line: number; message: string }[] }
export type HistoryEntry = { at: string; user: string; action: string; target: string | null; details: string | null }
export type AdminHealth = {
  engine: 'ok' | 'failing' | 'unknown'
  liveCoverage: number | null
  disk: { freeGb: number; freePercent: number } | null
  lastBackupAt: string | null
  certificate: { expiresAt: string } | null
}

export class AdminApi {
  private async request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal, headers: Record<string, string> = {}): Promise<T> {
    let response: Response
    try {
      response = await fetch(`/admin/v1${path}`, {
        method,
        signal,
        headers: body === undefined || body instanceof File ? headers : { ...headers, 'Content-Type': 'application/json' },
        body: body === undefined || body instanceof File ? body : JSON.stringify(body),
      })
    } catch {
      throw new AdminError(t('Could not reach the server. Check your connection and try again.'))
    }

    if (response.status === 401) {
      const problem = await response.json().catch(() => null)
      throw new UnauthorizedError(problem?.error && serverText(problem.error))
    }
    if (response.status === 204) return undefined as T
    if (response.status === 502 || response.status === 503) throw new AdminError(t('Could not reach the server. Try again shortly.'), [], response.status)
    if (response.ok) return (await response.json()) as T

    const problem = await response.json().catch(() => null)
    if (response.status === 403 && problem?.error === 'license_required') throw new LicenseRequiredError(t('This feature needs a license.'), [], response.status)
    const report = problem?.stats && typeof problem.hasSchedule === 'boolean'
      ? { stats: problem.stats, hasSchedule: problem.hasSchedule } : undefined
    throw new AdminError(problem?.error ? serverText(problem.error) : t('The action could not be completed. Try again.'), problem?.sequences ?? [], response.status, problem?.errorCode, report)
  }

  login = (email: string, password: string) => this.request<void>('POST', '/login', { email, password })
  logout = () => this.request<void>('POST', '/logout')
  me = () => this.request<AdminUser>('GET', '/me')
  changePassword = (current: string, replacement: string) => this.request<void>('POST', '/password', { current, replacement })
  users = () => this.request<PanelUserRow[]>('GET', '/users')
  accountHistory = () => this.request<HistoryEntry[]>('GET', '/users/history')
  addUser = (user: UserAccess & { email: string }) => this.request<{ password: string }>('POST', '/users', user)
  changeUser = (id: string, change: UserAccess & { disabled: boolean }) => this.request<void>('PUT', `/users/${id}`, change)
  resetUserPassword = (id: string) => this.request<{ password: string }>('POST', `/users/${id}/password`)
  history = (id: string) => this.request<HistoryEntry[]>('GET', `/feeds/${id}/history`)
  feeds = () => this.request<AdminFeed[]>('GET', '/feeds')
  addFeedFromAddress = (name: string, url: string) => this.request<AdminFeed>('POST', '/feeds', { name, url })
  addBlankFeed = (name: string, agencyUrl: string, timeZone: string) => this.request<AdminFeed>('POST', '/feeds/blank', { name, agencyUrl, timeZone })
  domain = () => this.request<DomainStatus>('GET', '/domain')
  setDomain = (host: string, ownCertificate: boolean) => this.request<DomainStatus>('PUT', '/domain', { host, ownCertificate })
  setDomainCertificate = (certificate: string, privateKey: string) => this.request<void>('PUT', '/domain/certificate', { certificate, privateKey })
  addFeedFromFile = (name: string, file: File) => this.request<AdminFeed>('POST', `/feeds/upload?name=${encodeURIComponent(name)}`, file)
  alerts = () => this.request<{ at: string; message: string }[]>('GET', '/alerts')
  health = () => this.request<AdminHealth>('GET', '/health')
  feed = (id: string) => this.request<AdminFeedDetail>('GET', `/feeds/${id}`)
  stops = (id: string, query: string, page: number) =>
    this.request<{ total: number; stops: AdminStop[] }>('GET', `/feeds/${id}/stops?${new URLSearchParams({ q: query, page: String(page) })}`)
  saveStop = (id: string, stopId: string, change: { name: string; code: string; latitude: number; longitude: number }) =>
    this.request<void>('PUT', `/feeds/${id}/stops/${encodeURIComponent(stopId)}`, change)
  routes = (id: string) => this.request<AdminRoute[]>('GET', `/feeds/${id}/routes`)
  saveRoute = (id: string, routeId: string, change: { shortName: string; longName: string }) =>
    this.request<void>('PUT', `/feeds/${id}/routes/${encodeURIComponent(routeId)}`, change)
  services = (id: string) => this.request<AdminService[]>('GET', `/feeds/${id}/services`)
  saveService = (id: string, serviceId: string, change: { days: boolean[]; startDate: string; endDate: string }) =>
    this.request<void>('PUT', `/feeds/${id}/services/${encodeURIComponent(serviceId)}`, change)
  calendarReview = (id: string) => this.request<CalendarReview>('GET', `/feeds/${id}/calendar-recovery`)
  recoverCalendar = (id: string, revision: string, change: CalendarChange) =>
    this.request<void>('PUT', `/feeds/${id}/calendar-recovery`, { revision, ...change })
  calendarDates = (id: string) => this.request<AdminCalendarDates>('GET', `/feeds/${id}/calendar-dates`)
  saveCalendarDate = (id: string, change: { serviceId: string; date: string; exceptionType: '1' | '2' }) =>
    this.request<void>('POST', `/feeds/${id}/calendar-dates`, change)
  removeCalendarDate = (id: string, serviceId: string, date: string) =>
    this.request<void>('DELETE', `/feeds/${id}/calendar-dates/${encodeURIComponent(serviceId)}/${encodeURIComponent(date)}`)
  trips = (id: string, query: string, onlyProblems: boolean, page: number, routeId?: string) =>
    this.request<{ total: number; problemTrips: number; trips: AdminTrip[] }>(
      'GET',
      `/feeds/${id}/trips?${new URLSearchParams({ q: query, problems: String(onlyProblems), page: String(page), ...(routeId ? { routeId } : {}) })}`,
    )
  trip = (id: string, tripId: string) => this.request<AdminTripDetail>('GET', `/feeds/${id}/trips/${encodeURIComponent(tripId)}`)
  saveStopTimes = (id: string, tripId: string, changes: StopTimeChange[]) =>
    this.request<void>('PUT', `/feeds/${id}/trips/${encodeURIComponent(tripId)}/stop-times`, { changes })
  setTripRemoved = (id: string, tripId: string, removed: boolean) =>
    this.request<void>('PUT', `/feeds/${id}/trips/${encodeURIComponent(tripId)}/removal`, { removed })
  agency = (id: string) => this.request<AgencyInfo>('GET', `/feeds/${id}/agency`)
  saveAgency = (id: string, agency: AgencyInfo) => this.request<void>('PUT', `/feeds/${id}/agency`, agency)
  importTimetable = (id: string, file: TimetableFile, request: TimetableImportRequest, apply: boolean) => this.request<TimetableImportResult>('POST', `/feeds/${id}/lines/import`, { ...request, ...file, apply })
  suggestPlace = (id: string, name: string) => this.request<SuggestedPlace | undefined>('GET', `/feeds/${id}/place-suggestion?${new URLSearchParams({ q: name })}`)
  drawShape = (id: string, routeId: string) => this.request<void>('POST', `/feeds/${id}/lines/${encodeURIComponent(routeId)}/shape`)
  importStops = (id: string, csv: string, apply: boolean) => this.request<StopImportResult>('POST', `/feeds/${id}/stops/import`, { csv, apply })
  addStop = (id: string, stop: { name: string; code: string; latitude: number; longitude: number }) => this.request<{ id: string }>('POST', `/feeds/${id}/stops`, stop)
  addTrip = (id: string, trip: { routeId: string; serviceId: string; headsign: string; stops: { stopId: string; arrival: string; departure: string }[] }) =>
    this.request<{ id: string }>('POST', `/feeds/${id}/trips`, trip)
  lines = (id: string) => this.request<AdminLine[]>('GET', `/feeds/${id}/lines`)
  line = (id: string, routeId: string) => this.request<AdminLineDetail>('GET', `/feeds/${id}/lines/${encodeURIComponent(routeId)}`)
  addLine = (id: string, line: { shortName: string; longName: string; type: number; stopIds: string[]; minutes: number; bothDirections: boolean; ring: boolean; carriesCars: boolean; approximate: boolean; schedules: NewSchedule[] }) =>
    this.request<{ id: string }>('POST', `/feeds/${id}/lines`, line)
  changeSchedule = (id: string, routeId: string, change: { templateTripId: string; serviceId?: string; newService?: NewSchedule; bands?: TimeBand[] }) =>
    this.request<void>('PUT', `/feeds/${id}/lines/${encodeURIComponent(routeId)}/schedule`, change)
  changeLineStops = (id: string, routeId: string, change: { templateTripId: string; stopIds: string[]; minutes: number }) =>
    this.request<void>('PUT', `/feeds/${id}/lines/${encodeURIComponent(routeId)}/stops`, change)
  setApproximate = (id: string, routeId: string, approximate: boolean) => this.request<void>('PUT', `/feeds/${id}/lines/${encodeURIComponent(routeId)}/approximate`, { approximate })
  setCarriesCars = (id: string, routeId: string, carriesCars: boolean) => this.request<void>('PUT', `/feeds/${id}/lines/${encodeURIComponent(routeId)}/cars`, { carriesCars })
  removeLine = (id: string, routeId: string) => this.request<void>('DELETE', `/feeds/${id}/lines/${encodeURIComponent(routeId)}`)
  startFeed = (id: string) => this.request<void>('POST', `/feeds/${id}/start`)
  previewRepair = (id: string, kind: RepairKind) => this.request<RepairImpact>('GET', `/feeds/${id}/repairs/preview?kind=${kind}`)
  saveRepairs = (id: string, change: { removeBrokenTrips?: boolean; fixStopTimes?: boolean }) => this.request<void>('PUT', `/feeds/${id}/repairs`, change)
  saveRealtime = (id: string, url: string | null) => this.request<{ reachable: boolean; realtime: boolean }>('PUT', `/feeds/${id}/realtime`, { url })
  serviceAlerts = (id: string, signal?: AbortSignal) => this.request<AdminRealtimeState>('GET', `/feeds/${id}/service-alerts`, undefined, signal)
  vehicles = (id: string, signal: AbortSignal) => this.request<AdminFleetSnapshot>('GET', `/feeds/${id}/vehicles`, undefined, signal)
  vehicleSource = (id: string, signal?: AbortSignal) =>
    this.request<SavedVehicleSource | { configured: false }>('GET', `/feeds/${id}/vehicle-source`, undefined, signal)
  testVehicleSource = (id: string, draft: VehicleSourceDraft, signal?: AbortSignal) =>
    this.request<VehicleSourceReport>('POST', `/feeds/${id}/vehicle-source/test`, draft, signal)
  saveVehicleSource = (id: string, draft: VehicleSourceDraft) =>
    this.request<SavedVehicleSource>('PUT', `/feeds/${id}/vehicle-source`, draft)
  deleteVehicleSource = (id: string, revision: string) =>
    this.request<void>('DELETE', `/feeds/${id}/vehicle-source`, undefined, undefined, { 'If-Match': `"${revision}"` })
  addServiceAlert = (id: string, alert: NewServiceAlert) => this.request<{ id: string }>('POST', `/feeds/${id}/service-alerts`, alert)
  removeServiceAlert = (id: string, alertId: string) => this.request<void>('DELETE', `/feeds/${id}/service-alerts/${alertId}`)
  createVehicleKey = (id: string) => this.request<{ key: string }>('POST', `/feeds/${id}/vehicle-key`)
  check = (id: string) => this.request<AdminFeed>('POST', `/feeds/${id}/check`)
  dropCorrections = (id: string) => this.request<AdminFeed>('DELETE', `/feeds/${id}/corrections`)
  publishPreview = () => this.request<PublishImpactPreview>('GET', '/publish/preview')
  publish = () => this.request<PublishResult>('POST', '/publish')
  publishRequests = () => this.request<PublishRequestRow[]>('GET', '/publish-requests')
  requestPublish = (note: string) => this.request<PublishRequestRow>('POST', '/publish-requests', { note })
  approvePublishRequest = (id: string) => this.request<PublishResult>('POST', `/publish-requests/${id}/approve`)
  rejectPublishRequest = (id: string, note: string) => this.request<void>('POST', `/publish-requests/${id}/reject`, { note })
  rollback = () => this.request<PublishResult>('POST', '/rollback')
  license = () => this.request<LicenseStatus>('GET', '/license')
  installLicense = (token: string) => this.request<LicenseStatus>('POST', '/license', { token })
  updates = () => this.request<UpdateStatus>('GET', '/updates')
  planUpdate = (version: string, when: 'now' | 'tonight') => this.request<UpdateStatus>('POST', '/updates', { version, when })
  cancelUpdate = () => this.request<UpdateStatus>('DELETE', '/updates')
}
