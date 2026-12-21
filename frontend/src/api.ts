export interface Building {
  campus_id: string
  campus_name: string
  building_id: string
  building_name: string
}

export interface Block {
  weekday: number
  code: string
  sections: number[]
  start_time: string
  end_time: string
}

export interface Catalog {
  coverage_start: string
  coverage_end: string
  buildings: Building[]
  blocks: Block[]
}

export interface Room {
  upstream_room_id: string
  room_name: string
  building_id: string
  building_name: string
  campus_name: string
}

export interface RoomPage {
  items: Room[]
  page: number
  page_size: number
  total: number
}

export interface DayBlock {
  code: string
  sections: number[]
  start_time: string
  end_time: string
  state: string
}

export interface RoomDay {
  building_id: string
  campus_name: string
  building_name: string
  upstream_room_id: string
  room_name: string
  date: string
  blocks: DayBlock[]
}

export interface DetailRecord {
  course?: string
  raw_weeks?: string
  time_flag?: string
}

export interface RoomDetails {
  building_id: string
  campus_name: string
  building_name: string
  upstream_room_id: string
  room_name: string
  date: string
  block: string
  state: string
  detail_status: string
  records: DetailRecord[]
}

export interface ContextData {
  has_data: boolean
  synced_at?: string
  details_complete?: boolean
  is_stale?: boolean
}

export interface AppContext {
  snapshot_id: string
  synced_at: string
  details_complete: boolean
  is_stale: boolean
}

export interface ScreenBlock {
  code: string
  sections: number[]
  start_time: string
  end_time: string
}

export interface ScreenSelectionData {
  snapshot_id: string
  term: string
  synced_at: string
  coverage_start: string
  coverage_end: string
  details_complete: boolean
  date: string
  weekday: number
  block: ScreenBlock
  campus_id?: string
  campus_name?: string
}

export interface ScreenTotals {
  snapshot_rooms: number
  rooms_in_scope: number
  free: number
  occupied: number
  composite: number
  unknown: number
  missing: number
  details_unavailable: number
}

export interface ScreenBuilding {
  building_id: string
  campus_id: string
  campus_name: string
  building_name: string
  rooms_in_scope: number
  free: number
  occupied: number
  composite: number
  unknown: number
  missing: number
  details_unavailable: number
}

export interface ScreenHeatmapCell {
  date: string
  weekday: number
  block: ScreenBlock
  rooms_in_scope: number
  free: number
  occupied: number
  composite: number
  unknown: number
  missing: number
  occupancy_rate: number | null
}

export interface ScreenRunSummary {
  run_id: string
  state: string
  phase: string
  matrices_total: number
  matrices_done: number
  details_total: number
  details_done: number
  started_at: string
  updated_at: string
}

export interface ScreenQueryBuilding {
  building_id: string
  campus_id: string
  campus_name: string
  building_name: string
  query_count: number
}

export interface ScreenQueryTimeRange {
  start_block: string
  end_block: string
  start_time: string
  end_time: string
  query_count: number
}

export interface ScreenQueryInsights {
  window_days: number
  total_searches: number
  top_buildings: ScreenQueryBuilding[]
  top_time_ranges: ScreenQueryTimeRange[]
}

export interface ScreenSummary {
  selection: ScreenSelectionData
  totals: ScreenTotals
  buildings: ScreenBuilding[]
  heatmap: ScreenHeatmapCell[]
  run_summary: ScreenRunSummary | null
  query_insights: ScreenQueryInsights
}

export interface ScreenFilters {
  snapshot_id: string
  date: string
  block: string
  campus_id?: string
}

export interface AdminSession {
  expires_at: string
  csrf_token: string
}

export interface AdminSnapshot {
  id: string
  term: string
  coverage_start: string
  coverage_end: string
  published_at: string
  details_complete: boolean
}

export interface AdminRun {
  id: string
  trigger: string
  state: string
  phase: string
  started_at: string
  finished_at: string | null
  matrices_total: number
  matrices_done: number
  details_total: number
  details_done: number
  details_failed: number
  error_code: string | null
}

export interface AdminOverview {
  snapshot: AdminSnapshot | null
  latest_run: AdminRun | null
  sync_enabled: boolean
  next_sync_at?: string
}

export interface AdminRunPage {
  items: AdminRun[]
  page: number
  page_size: number
  total: number
}

export interface AdminRunDetail extends AdminRun {
  term: string | null
  buildings: string[]
  allow_partial: boolean
  cancel_requested: boolean
}

export interface AdminRunError {
  id: number
  phase: string
  campus_id: string | null
  building_id: string | null
  week: number | null
  observation_id: number | null
  code: string
  created_at: string
}

export interface AdminRunErrorPage {
  items: AdminRunError[]
  page: number
  page_size: number
  total: number
}

export interface ConfigIssue {
  field: string
  message: string
}

export type ConfigSource = 'default' | 'env' | 'webui'

export interface RuntimeConfigSettings {
  ocr_base_url: string
  sync_buildings: string[]
  sync_enabled: boolean
  sync_cron: string
  upstream_interval: string
}

export interface RuntimeConfigView {
  settings: RuntimeConfigSettings
  sources: Record<keyof RuntimeConfigSettings, ConfigSource>
  issues: ConfigIssue[]
  valid: boolean
  credentials_configured: boolean
}

export type Selection = {
  snapshot_id: string
  date: string
  start_block: string
  end_block: string
  q: string
  page: number
  page_size: number
} & ({ building_id: string } | { campus_id: string })

export interface DaySelection {
  snapshot_id: string
  date: string
  building_id: string
  upstream_room_id: string
}

export interface DetailSelection extends DaySelection {
  block: string
}

export class APIError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly retryAfter?: number,
    readonly issues: ConfigIssue[] = [],
  ) {
    super(message)
  }
}

async function request<T>(path: string, init: RequestInit = {}) {
  const response = await fetch(`/api/v1/${path}`, { credentials: 'same-origin', ...init })
  const body = await response.json().catch(() => null)
  if (!response.ok) {
    let retryAfter: number | undefined
    const retryHeader = response.headers.get('Retry-After')?.trim()
    if (retryHeader && /^\d+$/.test(retryHeader)) {
      const seconds = Number(retryHeader)
      if (seconds > 0) retryAfter = seconds
    }
    const issues = Array.isArray(body?.error?.issues) ? body.error.issues as ConfigIssue[] : []
    throw new APIError(
      response.status,
      body?.error?.code ?? '',
      body?.error?.message ?? '服务暂时不可用。',
      retryAfter,
      issues,
    )
  }
  if (!body?.data) throw new Error('服务响应无法读取。')
  return body as { data: T; meta: { snapshot_id?: string } }
}

async function get<T>(path: string, signal: AbortSignal) {
  return request<T>(path, { signal })
}

export async function readContext(signal: AbortSignal) {
  const response = await get<ContextData>('context', signal)
  if (!response.data.has_data) return null
  if (!response.meta.snapshot_id) throw new Error('当前数据缺少快照编号。')
  return {
    snapshot_id: response.meta.snapshot_id,
    synced_at: response.data.synced_at ?? '',
    details_complete: response.data.details_complete ?? true,
    is_stale: response.data.is_stale ?? false,
  } satisfies AppContext
}

export async function readCatalog(snapshot: string, signal: AbortSignal) {
  const response = await get<Catalog>(`catalog?${new URLSearchParams({ snapshot_id: snapshot })}`, signal)
  return response.data
}

export async function readRooms(selection: Selection, signal: AbortSignal) {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(selection)) params.set(key, String(value))
  const response = await get<RoomPage>(`rooms/available?${params}`, signal)
  return response.data
}

export async function readRoomDay(selection: DaySelection, signal: AbortSignal) {
  const response = await get<RoomDay>(`rooms/day?${new URLSearchParams({ ...selection })}`, signal)
  return response.data
}

export async function readRoomDetails(selection: DetailSelection, signal: AbortSignal) {
  const response = await get<RoomDetails>(`rooms/details?${new URLSearchParams({ ...selection })}`, signal)
  return response.data
}

export async function readScreen(filters: ScreenFilters, signal: AbortSignal) {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(filters)) {
    if (value) params.set(key, value)
  }
  const response = await get<ScreenSummary>(`screen?${params}`, signal)
  return response.data
}

export async function adminLogin(username: string, password: string) {
  const response = await request<AdminSession>('admin/session', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password }),
  })
  return response.data
}

export async function adminSession(signal: AbortSignal) {
  const response = await request<AdminSession>('admin/session', { signal })
  return response.data
}

export async function adminLogout(csrfToken: string) {
  await request<{ logged_out: boolean }>('admin/session', {
    method: 'DELETE',
    headers: { 'X-CSRF-Token': csrfToken },
  })
}

export async function adminOverview(signal: AbortSignal) {
  const response = await request<AdminOverview>('admin/overview', { signal })
  return response.data
}

export async function adminRuns(page: number, pageSize: number, signal: AbortSignal) {
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
  const response = await get<AdminRunPage>(`admin/runs?${query}`, signal)
  return response.data
}

export async function adminRun(id: string, signal: AbortSignal) {
  const response = await get<AdminRunDetail>(`admin/runs/${encodeURIComponent(id)}`, signal)
  return response.data
}

export async function adminRunErrors(id: string, page: number, pageSize: number, signal: AbortSignal) {
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
  const response = await get<AdminRunErrorPage>(`admin/runs/${encodeURIComponent(id)}/errors?${query}`, signal)
  return response.data
}

export async function adminStartRun(csrfToken: string) {
  const response = await request<{ run_id: string }>('admin/runs', {
    method: 'POST',
    headers: { 'X-CSRF-Token': csrfToken },
  })
  return response.data
}

export async function adminCancelRun(id: string, csrfToken: string) {
  const response = await request<{ run_id: string; state: string; cancel_requested: boolean }>(
    `admin/runs/${encodeURIComponent(id)}/cancel`,
    { method: 'POST', headers: { 'X-CSRF-Token': csrfToken } },
  )
  return response.data
}

export async function adminConfig(signal: AbortSignal) {
  const response = await get<RuntimeConfigView>('admin/config', signal)
  return response.data
}

export async function adminUpdateConfig(
  patch: Partial<RuntimeConfigSettings>,
  csrfToken: string,
) {
  const response = await request<RuntimeConfigView>('admin/config', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken },
    body: JSON.stringify(patch),
  })
  return response.data
}
