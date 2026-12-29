// Same-origin API client. Every request uses relative URLs and the HttpOnly
// session cookie; no tokens are ever kept in JavaScript beyond the display key.
import type {
  AuthResponse,
  CreateAccountResponse,
  Device,
  DeviceConfigPatch,
  DomainStats,
  ListsResponse,
  Mindmap,
  PolicyResponse,
  Proof,
  PublicConfig,
  QueryPage,
  Stats,
} from './types'

export class ApiError extends Error {
  status: number
  code?: string

  constructor(message: string, status: number, code?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message
  if (e instanceof Error && e.message) return e.message
  return 'Something went wrong. Please try again.'
}

let authErrorHandler: (() => void) | null = null

/** App registers a handler so any 401/403 on an authenticated endpoint clears the session. */
export function setAuthErrorHandler(fn: (() => void) | null): void {
  authErrorHandler = fn
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      cache: 'no-store',
      headers:
        body !== undefined
          ? { 'Content-Type': 'application/json', Accept: 'application/json' }
          : { Accept: 'application/json' },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new ApiError('Network error. Check your connection and try again.', 0)
  }

  if (res.status === 204) return undefined as T

  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }

  if (!res.ok) {
    let message = `Request failed (${res.status})`
    let code: string | undefined
    if (data && typeof data === 'object') {
      const d = data as Record<string, unknown>
      if (typeof d.error === 'string' && d.error) message = d.error
      if (typeof d.code === 'string') code = d.code
    }
    const sessionError =
      res.status === 401 || (res.status === 403 && message !== 'Cross-origin request rejected')
    if (sessionError && authErrorHandler) authErrorHandler()
    throw new ApiError(message, res.status, code)
  }

  return data as T
}

const enc = encodeURIComponent

export interface QueryParams {
  limit: number
  cursor?: string
  search?: string
  action?: string
}

function queriesPath(aid: string, params: QueryParams): string {
  const q = new URLSearchParams()
  q.set('limit', String(params.limit))
  q.set('window', '24h')
  if (params.cursor) q.set('cursor', params.cursor)
  if (params.search) q.set('search', params.search)
  if (params.action) q.set('action', params.action)
  return `/api/account/${enc(aid)}/queries?${q.toString()}`
}

export const api = {
  config: () => request<PublicConfig>('GET', '/api/config'),
  lists: () => request<ListsResponse>('GET', '/api/lists'),
  policy: () => request<PolicyResponse>('GET', '/api/policy'),
  proof: () => request<Proof>('GET', '/api/public/proof'),

  createAccount: () => request<CreateAccountResponse>('POST', '/api/account', {}),
  auth: (token: string) => request<AuthResponse>('POST', '/api/auth', { token }),
  logout: () => request<void>('POST', '/api/logout', {}),

  devices: (aid: string) => request<Device[]>('GET', `/api/account/${enc(aid)}/devices`),
  createDevice: (aid: string, payload: { name: string; icon: string }) =>
    request<Device>('POST', `/api/account/${enc(aid)}/devices`, payload),
  patchDevice: (aid: string, did: string, payload: { name?: string; icon?: string }) =>
    request<Device>('PATCH', `/api/account/${enc(aid)}/device/${enc(did)}`, payload),
  deleteDevice: (aid: string, did: string) =>
    request<void>('DELETE', `/api/account/${enc(aid)}/device/${enc(did)}`),
  putDevice: (aid: string, did: string, patch: DeviceConfigPatch) =>
    request<Device>('PUT', `/api/account/${enc(aid)}/device/${enc(did)}`, patch),
  deleteAccount: (aid: string) => request<void>('DELETE', `/api/account/${enc(aid)}`),

  deleteDeviceQueries: (aid: string, did: string) =>
    request<{ deleted_queries: number }>(
      'DELETE',
      `/api/account/${enc(aid)}/device/${enc(did)}/queries`,
    ),
  deleteAccountQueries: (aid: string, deviceId?: string) =>
    request<{ deleted_queries: number }>(
      'DELETE',
      `/api/account/${enc(aid)}/queries${deviceId ? `?device=${enc(deviceId)}` : ''}`,
    ),

  stats: (aid: string) => request<Stats>('GET', `/api/account/${enc(aid)}/stats?window=24h`),
  queries: (aid: string, params: QueryParams) =>
    request<QueryPage>('GET', queriesPath(aid, params)),
  mindmap: (aid: string) => request<Mindmap>('GET', `/api/account/${enc(aid)}/mindmap`),
  domainStats: (aid: string, did: string, domain: string) =>
    request<DomainStats>(
      'GET',
      `/api/account/${enc(aid)}/device/${enc(did)}/domain/${enc(domain)}/stats?window=24h`,
    ),
}

export function appleProfileUrl(aid: string, did: string): string {
  return `/api/account/${enc(aid)}/device/${enc(did)}/apple-profile`
}
