// Shared API types. These mirror the JSON written by server/internal/api and
// server/internal/store; keep them in sync with the Go structs.

export interface PublicConfig {
  brand: string
  public_url: string
  doh_url_base: string
  dot_hostname_suffix: string
  dot_enabled: boolean
  release_repo: string
  device_limit: number
  custom_rules_limit: number
  query_retention_hours: number
  client_version: string
  install_sh_url: string
  install_ps1_url: string
  doh_hosts: string[]
}

export interface ListMeta {
  id: string
  name: string
  description: string
  category: string
  audience: string
  source_type: string
  project_url: string
  license?: string
  warning?: string
  default?: boolean
  file: string
  domains: number
  sha256?: string
}

export interface ListsResponse {
  lists: ListMeta[]
  updated_at: string
  total_domains: number
  stale: boolean
}

export interface Preset {
  id: string
  label: string
  description: string
  list_ids: string[]
}

export interface ModuleDef {
  id: string
  label: string
  description: string
  list_ids: string[]
}

export type DNSProviderPool = 'default' | 'dedicated' | 'fallback'

export interface DNSProvider {
  id: string
  label: string
  description: string
  pool: DNSProviderPool
  /** Active resolver labels; present only in signed-in sessions. */
  resolvers?: string[]
}

export interface PolicyResponse {
  presets: Preset[]
  modules: ModuleDef[]
  dns_providers: DNSProvider[]
  custom_rules_limit: number
  device_limit: number
  query_retention_hours: number
}

export interface Proof {
  blocked_queries: number
  blocked_queries_label: string
  window_days: number
  total_accounts: number
  service_healthy: boolean
  analytics_delayed: boolean
  generated_at: number
}

export type DeviceIconId =
  | 'desktop'
  | 'laptop'
  | 'phone'
  | 'tablet'
  | 'tv'
  | 'console'
  | 'home'
  | 'kids'
  | 'browser'
  | 'router'
  | 'secure'
  | 'other'

export interface Device {
  id: string
  profile_id: string
  account_id: string
  name: string
  icon: DeviceIconId | string
  created_at: number
  lists: string[]
  custom_rules: string
  dns_provider: string
  preset_id: string
  rules_version: number
  rules_updated_at: number
  policy_modules: Record<string, boolean>
}

export interface DeviceConfigPatch {
  lists?: string[]
  custom_rules?: string
  dns_provider?: string
  preset_id?: string
  policy_modules?: Record<string, boolean>
}

export interface CreateAccountResponse {
  account_id: string
  device_id: string
  profile_id: string
  token: string
  created_at: number
}

export interface AuthResponse {
  account_id: string
  primary_id: string
  profile_id: string
  devices: Device[]
}

export interface QueryEntry {
  id: number
  event_id: string
  profile_id: string
  device_id: string
  domain: string
  query_type: string
  action: 'blocked' | 'allowed' | string
  matched_list: string
  latency_ms: number
  rcode: number
  timestamp: number
  ts_ns: number
}

export interface QueryPage {
  entries: QueryEntry[]
  next_cursor: string
}

export interface Bucket {
  ts: number
  total: number
  blocked: number
}

export interface TopDomain {
  domain: string
  count: number
  hourly: number[]
}

export interface Stats {
  window: string
  window_hours: number
  total_queries: number
  blocked_count: number
  allowed_count: number
  block_rate: number
  block_sources: Record<string, number>
  query_types: Record<string, number>
  queries_over_time: Bucket[]
  top_blocked: TopDomain[]
  top_allowed: TopDomain[]
}

export interface DeviceCount {
  device_id: string
  count: number
}

export interface DomainStats {
  domain: string
  window_hours: number
  total_queries: number
  blocked_count: number
  allowed_count: number
  block_rate: number
  action: 'blocked' | 'allowed' | 'mixed' | 'none' | string
  query_types: Record<string, number>
  sources: Record<string, number>
  latency_avg_ms: number
  first_seen: number
  last_seen: number
  devices: DeviceCount[]
}

export interface MapDomain {
  domain: string
  count: number
  blocked_count: number
  action: 'blocked' | 'allowed' | 'mixed' | string
}

export interface Mindmap {
  window_hours: number
  domains: MapDomain[]
  generated_at: number
}

export type SessionInfo = {
  accountId: string
  token: string
}
