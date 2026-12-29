// Signed-in dashboard: overview metrics, activity chart, DNS map, top lists,
// live recent queries, account card, protection panel, and all modals.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type {
  Device,
  DeviceConfigPatch,
  ListsResponse,
  MapDomain,
  PolicyResponse,
  PublicConfig,
  QueryEntry,
  SessionInfo,
  Stats,
} from '../types'
import { api, appleProfileUrl, errorMessage } from '../api'
import { cn, setStoredProfile, storedProfileId, writeLS, LS } from '../lib'
import { formatNumber, relativeTime } from '../format'
import { Link } from '../nav'
import { useToast } from '../toast'
import {
  ActionBadge,
  Badge,
  Button,
  Card,
  CopyButton,
  DomainAvatar,
  LiveDot,
  Logo,
  Modal,
  Skeleton,
  ThemeToggle,
  buttonClass,
} from './ui'
import { DeviceIcon, Icon, type IconName } from './Icon'
import { ProtectionPanel, type UpdateResult } from './ProtectionPanel'
import { ActivityChart, DnsMapCard, DomainDetailModal, TopListsSection, TypeChip } from './DashboardWidgets'
import { DeviceManagerModal, SetupModal } from './DeviceModals'
import { SettingsModal } from './SettingsModal'

export interface DashboardProps {
  session: SessionInfo
  config: PublicConfig | null
  policy: PolicyResponse | null
  lists: ListsResponse | null
  onLogout: () => void
  onAccountDeleted: () => void
}

interface DomainGroup {
  domain: string
  entries: QueryEntry[]
  latest: QueryEntry
  blocked: number
  allowed: number
  types: string[]
}

function entryKey(q: QueryEntry): string {
  return q.event_id || `id:${q.id}`
}

// ── Query row ───────────────────────────────────────────────────────────────

function QueryRow({
  entry,
  nowMs,
  onSelect,
}: {
  entry: QueryEntry
  nowMs: number
  onSelect: (domain: string) => void
}) {
  return (
    <button
      type="button"
      onClick={() => onSelect(entry.domain)}
      title="Show domain details"
      className="flex w-full items-center gap-3 px-3 py-2.5 text-left transition-colors hover:bg-surface/60 sm:px-4"
    >
      <DomainAvatar domain={entry.domain} action={entry.action} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-[12.5px] font-semibold">{entry.domain}</p>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[10.5px] text-muted-foreground sm:hidden">
          <TypeChip type={entry.query_type} />
          <ActionBadge action={entry.action} />
          <span className="tabular-nums">{entry.latency_ms.toFixed(1)}ms</span>
          <span>{relativeTime(entry.timestamp, nowMs)}</span>
        </div>
        <p className="mt-0.5 hidden truncate text-[10.5px] text-muted-foreground sm:block lg:hidden">
          {entry.matched_list || '—'}
        </p>
      </div>
      <div className="hidden shrink-0 sm:block">
        <TypeChip type={entry.query_type} />
      </div>
      <ActionBadge action={entry.action} className="hidden sm:inline-flex" />
      <span className="hidden w-28 shrink-0 truncate text-[10.5px] text-muted-foreground lg:block">
        {entry.matched_list || '—'}
      </span>
      <span className="hidden w-14 shrink-0 text-right text-[11px] tabular-nums text-muted-foreground md:block">
        {entry.latency_ms.toFixed(1)}ms
      </span>
      <span className="w-14 shrink-0 text-right text-[10.5px] tabular-nums text-muted-foreground">
        {relativeTime(entry.timestamp, nowMs)}
      </span>
    </button>
  )
}

function MetricCard({
  label,
  value,
  hint,
  icon,
  accent,
}: {
  label: string
  value: string
  hint: string
  icon: IconName
  accent?: string
}) {
  return (
    <Card className="p-4">
      <div className="flex items-start justify-between gap-2">
        <p className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">{label}</p>
        <Icon name={icon} size={15} className="text-muted-foreground" />
      </div>
      <p className={cn('mt-2 text-2xl font-extrabold leading-none tracking-tight tabular-nums sm:text-[28px]', accent)}>
        {value}
      </p>
      <p className="mt-2 text-[11px] leading-snug text-muted-foreground">{hint}</p>
    </Card>
  )
}

// ── Dashboard ───────────────────────────────────────────────────────────────

export function Dashboard({
  session,
  config,
  policy,
  lists,
  onLogout,
  onAccountDeleted,
}: DashboardProps) {
  const { accountId, token } = session
  const toast = useToast()

  const [devices, setDevices] = useState<Device[] | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [activeId, setActiveId] = useState<string>(() => storedProfileId() ?? '')
  const [saving, setSaving] = useState(false)

  const [stats, setStats] = useState<Stats | null>(null)
  const [statsLoading, setStatsLoading] = useState(true)
  const [mindmap, setMindmap] = useState<MapDomain[] | null>(null)

  const [queries, setQueries] = useState<QueryEntry[]>([])
  const [queriesLoading, setQueriesLoading] = useState(true)
  const [queriesError, setQueriesError] = useState<string | null>(null)
  const [nextCursor, setNextCursor] = useState('')
  const [loadingMore, setLoadingMore] = useState(false)
  const [live, setLive] = useState(false)

  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [actionFilter, setActionFilter] = useState<'' | 'blocked' | 'allowed'>('')
  const [grouped, setGrouped] = useState(false)
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(new Set())

  const [nowMs, setNowMs] = useState(() => Date.now())
  const [detailDomain, setDetailDomain] = useState<string | null>(null)
  const [windowClicked, setWindowClicked] = useState<string | null>(null)

  const [deviceModalOpen, setDeviceModalOpen] = useState(false)
  const [setupOpen, setSetupOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [mobileBlockingOpen, setMobileBlockingOpen] = useState(false)

  const querySeq = useRef(0)
  const refreshTimer = useRef<number | null>(null)

  const dohBase = config?.doh_url_base ?? `${window.location.origin}/dns-query`
  const dotEnabled = config?.dot_enabled ?? false
  const retention = config?.query_retention_hours ?? 24
  const deviceLimit = config?.device_limit ?? 3

  const activeDevice = useMemo(
    () => devices?.find((d) => d.id === activeId) ?? devices?.[0] ?? null,
    [devices, activeId],
  )

  // ── Load devices ──────────────────────────────────────────────────────────
  const loadDevices = useCallback(async () => {
    setLoadError(null)
    try {
      const list = await api.devices(accountId)
      const safe = Array.isArray(list) ? list : []
      setDevices(safe)
      writeLS(LS.deviceCount, String(safe.length))
      setActiveId((prev) => {
        if (safe.some((d) => d.id === prev)) return prev
        const stored = storedProfileId()
        if (stored && safe.some((d) => d.id === stored)) return stored
        return safe[0]?.id ?? ''
      })
    } catch (e) {
      setLoadError(errorMessage(e))
    }
  }, [accountId])

  useEffect(() => {
    void loadDevices()
  }, [loadDevices])

  useEffect(() => {
    if (activeDevice?.id) setStoredProfile(activeDevice.id)
  }, [activeDevice?.id])

  // ── Data fetchers ─────────────────────────────────────────────────────────
  const fetchStats = useCallback(async () => {
    try {
      const s = await api.stats(accountId)
      setStats(s)
    } catch {
      /* keep the previous numbers; session errors are handled globally */
    } finally {
      setStatsLoading(false)
    }
  }, [accountId])

  const fetchMindmap = useCallback(async () => {
    try {
      const m = await api.mindmap(accountId)
      setMindmap(Array.isArray(m.domains) ? m.domains : [])
    } catch {
      setMindmap((prev) => prev ?? [])
    }
  }, [accountId])

  const fetchFirstPage = useCallback(async () => {
    const seq = ++querySeq.current
    setQueriesLoading(true)
    setQueriesError(null)
    try {
      const page = await api.queries(accountId, {
        limit: 50,
        search: search || undefined,
        action: actionFilter || undefined,
      })
      if (seq !== querySeq.current) return
      setQueries(Array.isArray(page.entries) ? page.entries : [])
      setNextCursor(page.next_cursor ?? '')
      setExpandedGroups(new Set())
    } catch (e) {
      if (seq === querySeq.current) setQueriesError(errorMessage(e))
    } finally {
      if (seq === querySeq.current) setQueriesLoading(false)
    }
  }, [accountId, search, actionFilter])

  const refreshAll = useCallback(() => {
    void fetchStats()
    void fetchMindmap()
    void fetchFirstPage()
  }, [fetchStats, fetchMindmap, fetchFirstPage])

  // Debounced search box.
  useEffect(() => {
    const t = window.setTimeout(() => setSearch(searchInput.trim()), 250)
    return () => window.clearTimeout(t)
  }, [searchInput])

  // Relative "seen" timestamps refresh every 5 seconds.
  useEffect(() => {
    const id = window.setInterval(() => setNowMs(Date.now()), 5000)
    return () => window.clearInterval(id)
  }, [])

  // Initial load + reload whenever the active device changes (its policy may
  // have changed in another tab or via the setup flow).
  useEffect(() => {
    setStatsLoading(true)
    void fetchStats()
    void fetchMindmap()
  }, [accountId, activeId, fetchStats, fetchMindmap])

  useEffect(() => {
    void fetchFirstPage()
    // activeId is intentional: switching the active device refreshes the view.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fetchFirstPage, activeId])

  // Live query stream (SSE). EventSource reconnects automatically; while it is
  // disconnected we fall back to polling every 10 seconds.
  useEffect(() => {
    if (!accountId) return
    let closed = false
    const es = new EventSource(`/api/account/${encodeURIComponent(accountId)}/stream`)
    es.onopen = () => {
      if (!closed) setLive(true)
    }
    es.onmessage = (ev) => {
      if (closed) return
      setLive(true)
      let entry: QueryEntry
      try {
        entry = JSON.parse(ev.data) as QueryEntry
      } catch {
        return
      }
      if (!entry || typeof entry.domain !== 'string' || typeof entry.action !== 'string') return
      const needle = search.toLowerCase()
      if (needle && !entry.domain.toLowerCase().includes(needle)) return
      if (actionFilter && entry.action !== actionFilter) return
      setQueries((prev) => {
        const key = entryKey(entry)
        if (prev.some((q) => entryKey(q) === key)) return prev
        return [entry, ...prev].slice(0, 300)
      })
      if (refreshTimer.current) window.clearTimeout(refreshTimer.current)
      refreshTimer.current = window.setTimeout(() => {
        refreshTimer.current = null
        void fetchStats()
        void fetchMindmap()
      }, 1200)
    }
    es.onerror = () => {
      if (!closed) setLive(false)
    }
    return () => {
      closed = true
      es.close()
      if (refreshTimer.current) {
        window.clearTimeout(refreshTimer.current)
        refreshTimer.current = null
      }
    }
  }, [accountId, search, actionFilter, fetchStats, fetchMindmap])

  // Polling fallback when SSE is not connected.
  useEffect(() => {
    if (live) return
    const id = window.setInterval(() => {
      void fetchStats()
      void fetchMindmap()
      void fetchFirstPage()
    }, 10_000)
    return () => window.clearInterval(id)
  }, [live, fetchStats, fetchMindmap, fetchFirstPage])

  // ── Actions ───────────────────────────────────────────────────────────────
  const updateDevice = useCallback(
    async (patch: DeviceConfigPatch, opts?: { silent?: boolean }): Promise<UpdateResult> => {
      if (!activeDevice) return { ok: false, error: 'No active device.' }
      setSaving(true)
      try {
        const updated = await api.putDevice(accountId, activeDevice.id, patch)
        setDevices((prev) => (prev ? prev.map((d) => (d.id === updated.id ? updated : d)) : prev))
        if (!opts?.silent) toast('Changes saved.', 'success')
        return { ok: true }
      } catch (e) {
        const message = errorMessage(e)
        toast(message, 'error')
        return { ok: false, error: message }
      } finally {
        setSaving(false)
      }
    },
    [accountId, activeDevice, toast],
  )

  async function loadMore() {
    if (loadingMore || !nextCursor) return
    setLoadingMore(true)
    try {
      const page = await api.queries(accountId, {
        limit: 50,
        cursor: nextCursor,
        search: search || undefined,
        action: actionFilter || undefined,
      })
      setQueries((prev) => {
        const seen = new Set(prev.map(entryKey))
        const add = (page.entries ?? []).filter((q) => !seen.has(entryKey(q)))
        return [...prev, ...add].slice(0, 300)
      })
      setNextCursor(page.next_cursor ?? '')
    } catch (e) {
      toast(errorMessage(e), 'error')
    } finally {
      setLoadingMore(false)
    }
  }

  function handleDevicesChange(next: Device[]) {
    setDevices(next)
    writeLS(LS.deviceCount, String(next.length))
  }

  function handleSelectDevice(id: string) {
    setActiveId(id)
    setStoredProfile(id)
    setDeviceModalOpen(false)
    const name = devices?.find((d) => d.id === id)?.name
    if (name) toast(`Switched to ${name}.`, 'info')
  }

  function handleDeviceUpdated(d: Device) {
    setDevices((prev) => (prev ? prev.map((x) => (x.id === d.id ? d : x)) : prev))
  }

  function toggleGroup(domain: string) {
    setExpandedGroups((prev) => {
      const next = new Set(prev)
      if (next.has(domain)) next.delete(domain)
      else next.add(domain)
      return next
    })
  }

  const groups = useMemo<DomainGroup[] | null>(() => {
    if (!grouped) return null
    const map = new Map<string, DomainGroup>()
    for (const q of queries) {
      let g = map.get(q.domain)
      if (!g) {
        g = { domain: q.domain, entries: [], latest: q, blocked: 0, allowed: 0, types: [] }
        map.set(q.domain, g)
      }
      g.entries.push(q)
      if (!g.types.includes(q.query_type)) g.types.push(q.query_type)
      if (q.action === 'blocked') g.blocked++
      else g.allowed++
    }
    return Array.from(map.values())
  }, [queries, grouped])

  const totalQueries = stats?.total_queries ?? 0
  const blockedCount = stats?.blocked_count ?? 0
  const allowedCount = stats?.allowed_count ?? 0
  const blockRate = stats?.block_rate ?? 0
  const statsWaiting = statsLoading && !stats
  const filtersActive = search !== '' || actionFilter !== ''

  // ── Render ────────────────────────────────────────────────────────────────
  return (
    <div className="min-h-dvh bg-background">
      <header className="sticky top-0 z-30 border-b border-border bg-background/85 backdrop-blur-md">
        <div className="mx-auto flex h-14 max-w-[1400px] items-center justify-between gap-3 px-4 sm:px-6">
          <Link to="/" className="rounded-xs transition-opacity hover:opacity-85" aria-label="NullRoute DNS dashboard">
            <Logo size="sm" />
          </Link>
          <div className="flex items-center gap-1 sm:gap-1.5">
            <span className="mr-1 hidden items-center gap-1.5 rounded-xs border border-border bg-card px-2 py-1 text-[10px] text-muted-foreground lg:inline-flex">
              <Icon name="shield-check" size={12} className="text-[var(--success)]" />
              Private by default · no analytics
            </span>
            <ThemeToggle />
            <Button variant="ghost" size="sm" className="hidden sm:inline-flex" onClick={() => setSettingsOpen(true)}>
              <Icon name="settings" size={15} />
              Settings
            </Button>
            <Button
              variant="ghost"
              size="icon"
              className="hidden sm:inline-flex"
              onClick={onLogout}
              aria-label="Sign out"
              title="Sign out"
            >
              <Icon name="log-out" size={16} />
            </Button>
          </div>
        </div>
      </header>

      {loadError ? (
        <main className="mx-auto flex max-w-md flex-col items-center px-4 py-24 text-center">
          <span className="inline-flex h-11 w-11 items-center justify-center rounded-xs border border-border bg-surface text-destructive">
            <Icon name="alert" size={20} />
          </span>
          <h1 className="mt-4 text-lg font-bold">Could not load your devices</h1>
          <p className="mt-2 text-[12.5px] leading-relaxed text-muted-foreground">{loadError}</p>
          <div className="mt-5 flex flex-wrap justify-center gap-2">
            <Button size="sm" onClick={() => void loadDevices()}>
              <Icon name="refresh" size={13} />
              Try again
            </Button>
            <Button size="sm" variant="secondary" onClick={onLogout}>
              Sign out
            </Button>
          </div>
        </main>
      ) : !devices || !activeDevice ? (
        <div className="mx-auto max-w-[1400px] px-4 py-6 sm:px-6" aria-busy="true" aria-label="Loading dashboard">
          <Skeleton className="h-8 w-40" />
          <Skeleton className="mt-2 h-4 w-64" />
          <div className="mt-5 grid grid-cols-2 gap-3 xl:grid-cols-4">
            {[0, 1, 2, 3].map((i) => (
              <Skeleton key={i} className="h-[104px] w-full" />
            ))}
          </div>
          <div className="mt-5 grid gap-6 lg:grid-cols-[minmax(0,1fr)_390px]">
            <div className="space-y-5">
              <Skeleton className="h-[300px] w-full" />
              <Skeleton className="h-[220px] w-full" />
              <Skeleton className="h-[360px] w-full" />
            </div>
            <div className="hidden space-y-4 lg:block">
              <Skeleton className="h-[230px] w-full" />
              <Skeleton className="h-[420px] w-full" />
            </div>
          </div>
        </div>
      ) : (
        <>
          <div className="mx-auto max-w-[1400px] px-4 pb-24 pt-6 sm:px-6 lg:pb-10">
            <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_390px]">
              {/* ── Main column ── */}
              <main className="min-w-0 space-y-5">
                <div className="flex flex-wrap items-end justify-between gap-3">
                  <div>
                    <h1 className="text-2xl font-extrabold tracking-tight">Overview</h1>
                    <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[11.5px] text-muted-foreground">
                      <span className="inline-flex items-center gap-1.5 rounded-xs border border-border bg-card px-2 py-0.5 text-[11px] font-semibold text-foreground">
                        <DeviceIcon icon={activeDevice.icon} size={13} className="text-primary" />
                        {activeDevice.name}
                      </span>
                      <span>Account-wide activity across all devices · last {stats?.window_hours ?? 24} hours</span>
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <div
                      role="group"
                      aria-label="History window"
                      className="inline-flex items-center rounded-xs border border-border bg-card p-0.5"
                    >
                      <button
                        type="button"
                        aria-pressed="true"
                        className="h-7 rounded-xs bg-primary px-2.5 text-[11px] font-bold text-primary-foreground"
                      >
                        24h
                      </button>
                      {['48h', '72h'].map((w) => (
                        <button
                          key={w}
                          type="button"
                          onClick={() => setWindowClicked(w)}
                          title="More history — not yet available"
                          className="inline-flex h-7 items-center gap-1 rounded-xs px-2 text-[11px] font-semibold text-muted-foreground transition-colors hover:bg-surface hover:text-foreground"
                        >
                          {w}
                          <span className="rounded-xs border border-border px-1 text-[8px] font-bold uppercase leading-4 tracking-wide">
                            Not yet
                          </span>
                        </button>
                      ))}
                    </div>
                    <Button variant="secondary" size="icon" onClick={refreshAll} aria-label="Refresh dashboard" title="Refresh">
                      <Icon name="refresh" size={15} />
                    </Button>
                  </div>
                </div>

                {/* Metrics */}
                <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
                  {statsWaiting || !stats ? (
                    statsWaiting ? (
                      [0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-[106px] w-full" />)
                    ) : (
                      <>
                        <MetricCard label="Total Queries" value="—" hint="Statistics unavailable" icon="activity" />
                        <MetricCard label="Blocked" value="—" hint="Statistics unavailable" icon="shield" />
                        <MetricCard label="Allowed" value="—" hint="Statistics unavailable" icon="check-circle" />
                        <MetricCard label="Block Rate" value="—" hint="Statistics unavailable" icon="filter" />
                      </>
                    )
                  ) : (
                    <>
                      <MetricCard
                        label="Total Queries"
                        value={formatNumber(totalQueries)}
                        hint={`Last ${stats.window_hours} hours · ${Object.keys(stats.query_types).length} record type${Object.keys(stats.query_types).length === 1 ? '' : 's'}`}
                        icon="activity"
                      />
                      <MetricCard
                        label="Blocked"
                        value={formatNumber(blockedCount)}
                        hint={`${blockRate}% of all queries`}
                        icon="shield"
                        accent="text-primary"
                      />
                      <MetricCard
                        label="Allowed"
                        value={formatNumber(allowedCount)}
                        hint="Passed through to upstream DNS"
                        icon="check-circle"
                      />
                      <MetricCard
                        label="Block Rate"
                        value={`${blockRate}%`}
                        hint={`${formatNumber(blockedCount)} blocked of ${formatNumber(totalQueries)}`}
                        icon="filter"
                      />
                    </>
                  )}
                </div>

                {/* Activity */}
                <Card>
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
                    <div>
                      <h3 className="flex items-center gap-2 text-[12.5px] font-bold">
                        <Icon name="bar-chart" size={15} className="text-primary" />
                        Activity
                      </h3>
                      <p className="mt-0.5 text-[10.5px] text-muted-foreground">
                        Queries in 24 hourly buckets · hover a bar for details
                      </p>
                    </div>
                    <div className="flex items-center gap-3 text-[10px] text-muted-foreground">
                      <span className="inline-flex items-center gap-1.5">
                        <span aria-hidden="true" className="h-2 w-2 rounded-xs bg-[color-mix(in_oklab,var(--foreground)_18%,transparent)]" />
                        Total
                      </span>
                      <span className="inline-flex items-center gap-1.5">
                        <span aria-hidden="true" className="h-2 w-2 rounded-xs bg-primary" />
                        Blocked
                      </span>
                    </div>
                  </div>
                  <div className="px-3 pb-3 pt-3 sm:px-4">
                    {statsWaiting ? (
                      <Skeleton className="h-[230px] w-full" />
                    ) : stats ? (
                      <ActivityChart buckets={stats.queries_over_time ?? []} hours={stats.window_hours || 24} />
                    ) : (
                      <div className="flex h-[230px] items-center justify-center text-[12px] text-muted-foreground">
                        Could not load activity right now. Use refresh to try again.
                      </div>
                    )}
                  </div>
                </Card>

                <DnsMapCard domains={mindmap} onSelect={setDetailDomain} />

                <TopListsSection
                  topBlocked={stats?.top_blocked ?? []}
                  topAllowed={stats?.top_allowed ?? []}
                  loading={statsWaiting}
                  onSelect={setDetailDomain}
                />

                {/* Recent queries */}
                <Card>
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
                    <div className="flex items-center gap-2.5">
                      <h3 className="text-[12.5px] font-bold">Recent Queries</h3>
                      {live ? (
                        <Badge tone="success">
                          <LiveDot />
                          Live
                        </Badge>
                      ) : (
                        <Badge tone="neutral">Polling</Badge>
                      )}
                    </div>
                    <span className="text-[10.5px] text-muted-foreground">
                      {queries.length > 0 ? `${queries.length}${nextCursor ? '+' : ''} shown` : ''}
                    </span>
                  </div>

                  <div className="flex flex-col gap-2 border-b border-border bg-surface/40 px-4 py-3 sm:flex-row sm:items-center">
                    <div className="relative min-w-0 flex-1">
                      <Icon
                        name="search"
                        size={14}
                        className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-muted-foreground"
                      />
                      <input
                        type="search"
                        value={searchInput}
                        onChange={(e) => setSearchInput(e.target.value)}
                        placeholder="Search domains…"
                        aria-label="Search queries"
                        className="h-9 w-full rounded-xs border border-border bg-card pl-8 pr-8 text-[12px] placeholder:text-muted-foreground/60 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/25"
                      />
                      {searchInput && (
                        <button
                          type="button"
                          onClick={() => setSearchInput('')}
                          aria-label="Clear search"
                          className="absolute right-2 top-1/2 -translate-y-1/2 rounded-xs p-1 text-muted-foreground transition-colors hover:bg-surface hover:text-foreground"
                        >
                          <Icon name="x" size={12} />
                        </button>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      <label htmlFor="action-filter" className="sr-only">
                        Filter by action
                      </label>
                      <select
                        id="action-filter"
                        value={actionFilter}
                        onChange={(e) => setActionFilter(e.target.value as '' | 'blocked' | 'allowed')}
                        className="h-9 rounded-xs border border-border bg-card px-2 text-[12px] focus:border-primary focus:outline-none"
                      >
                        <option value="">All actions</option>
                        <option value="blocked">Blocked</option>
                        <option value="allowed">Allowed</option>
                      </select>
                      <Button
                        variant={grouped ? 'primary' : 'secondary'}
                        size="sm"
                        aria-pressed={grouped}
                        onClick={() => setGrouped((v) => !v)}
                        className="h-9"
                      >
                        <Icon name="layers" size={14} />
                        Group by domain
                      </Button>
                    </div>
                  </div>

                  {queriesError && (
                    <div
                      role="alert"
                      className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-destructive/5 px-4 py-2.5 text-[11.5px] text-destructive"
                    >
                      <span className="flex items-start gap-1.5">
                        <Icon name="alert" size={13} className="mt-0.5 shrink-0" />
                        {queriesError}
                      </span>
                      <Button size="sm" variant="secondary" onClick={() => void fetchFirstPage()}>
                        Retry
                      </Button>
                    </div>
                  )}

                  {queriesLoading && queries.length === 0 ? (
                    <div className="divide-y divide-border" aria-busy="true" aria-label="Loading queries">
                      {[0, 1, 2, 3, 4].map((i) => (
                        <div key={i} className="flex items-center gap-3 px-4 py-3">
                          <Skeleton className="h-8 w-8" />
                          <div className="flex-1 space-y-1.5">
                            <Skeleton className="h-3 w-48" />
                            <Skeleton className="h-2.5 w-24" />
                          </div>
                          <Skeleton className="h-5 w-14" />
                        </div>
                      ))}
                    </div>
                  ) : queries.length === 0 ? (
                    <div className="px-4 py-10 text-center">
                      <span className="mx-auto inline-flex h-10 w-10 items-center justify-center rounded-xs border border-border bg-surface text-muted-foreground">
                        <Icon name={filtersActive ? 'search' : 'activity'} size={18} />
                      </span>
                      <p className="mt-3 text-[12.5px] font-semibold">
                        {filtersActive ? 'No queries match your filters' : 'No queries yet'}
                      </p>
                      <p className="mx-auto mt-1 max-w-sm text-[11.5px] leading-relaxed text-muted-foreground">
                        {filtersActive
                          ? 'Try a different domain or clear the action filter.'
                          : 'Connect a device using its DoH URL, then make a request on it. New lookups appear here within a second.'}
                      </p>
                      {filtersActive ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          className="mt-3"
                          onClick={() => {
                            setSearchInput('')
                            setSearch('')
                            setActionFilter('')
                          }}
                        >
                          Clear filters
                        </Button>
                      ) : (
                        <Button size="sm" variant="secondary" className="mt-3" onClick={() => setSetupOpen(true)}>
                          <Icon name="link" size={13} />
                          Connect Device
                        </Button>
                      )}
                    </div>
                  ) : grouped && groups ? (
                    <ul className="divide-y divide-border">
                      {groups.map((g) => {
                        const open = expandedGroups.has(g.domain)
                        const mixed = g.blocked > 0 && g.allowed > 0
                        const action = mixed ? 'mixed' : g.blocked > 0 ? 'blocked' : 'allowed'
                        return (
                          <li key={g.domain}>
                            <div className="flex items-center gap-1 px-2 transition-colors hover:bg-surface/50 sm:px-3">
                              <button
                                type="button"
                                onClick={() => toggleGroup(g.domain)}
                                aria-expanded={open}
                                aria-label={`${open ? 'Collapse' : 'Expand'} queries for ${g.domain}`}
                                className="flex min-w-0 flex-1 items-center gap-2.5 py-2.5 text-left sm:gap-3"
                              >
                                <Icon
                                  name={open ? 'chevron-down' : 'chevron-right'}
                                  size={14}
                                  className="shrink-0 text-muted-foreground"
                                />
                                <DomainAvatar domain={g.domain} action={action} />
                                <div className="min-w-0 flex-1">
                                  <p className="truncate text-[12.5px] font-semibold">{g.domain}</p>
                                  <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[10.5px] text-muted-foreground">
                                    <span className="rounded-xs border border-border bg-surface px-1.5 py-0.5 text-[10px] font-semibold">
                                      {g.entries.length} {g.entries.length === 1 ? 'query' : 'queries'}
                                    </span>
                                    <span>{g.types.slice(0, 3).join(', ')}{g.types.length > 3 ? '…' : ''}</span>
                                    <span>·</span>
                                    <span>{relativeTime(g.latest.timestamp, nowMs)}</span>
                                  </div>
                                </div>
                                <ActionBadge action={action} />
                              </button>
                              <button
                                type="button"
                                onClick={() => setDetailDomain(g.domain)}
                                aria-label={`Inspect ${g.domain}`}
                                title="Domain details"
                                className="rounded-xs p-2 text-muted-foreground transition-colors hover:bg-surface hover:text-foreground"
                              >
                                <Icon name="info" size={15} />
                              </button>
                            </div>
                            {open && (
                              <ul className="border-t border-border bg-surface/40">
                                {g.entries.map((e) => (
                                  <li key={entryKey(e)} className="border-b border-border last:border-0">
                                    <button
                                      type="button"
                                      onClick={() => setDetailDomain(e.domain)}
                                      className="flex w-full flex-wrap items-center gap-x-2.5 gap-y-1 px-4 py-2 text-left text-[11px] transition-colors hover:bg-surface sm:px-9"
                                    >
                                      <TypeChip type={e.query_type} />
                                      <ActionBadge action={e.action} />
                                      <span className="min-w-0 flex-1 truncate text-muted-foreground">
                                        {e.matched_list || '—'}
                                      </span>
                                      <span className="tabular-nums text-muted-foreground">
                                        {e.latency_ms.toFixed(1)}ms
                                      </span>
                                      <span className="w-14 text-right tabular-nums text-muted-foreground">
                                        {relativeTime(e.timestamp, nowMs)}
                                      </span>
                                    </button>
                                  </li>
                                ))}
                              </ul>
                            )}
                          </li>
                        )
                      })}
                    </ul>
                  ) : (
                    <ul className="divide-y divide-border">
                      {queries.map((q) => (
                        <li key={entryKey(q)}>
                          <QueryRow entry={q} nowMs={nowMs} onSelect={setDetailDomain} />
                        </li>
                      ))}
                    </ul>
                  )}

                  {queries.length > 0 && (
                    <div className="flex flex-col items-center gap-2 border-t border-border px-4 py-3">
                      {nextCursor && (
                        <Button variant="secondary" size="sm" loading={loadingMore} onClick={() => void loadMore()}>
                          Load more
                        </Button>
                      )}
                      <p className="text-center text-[10.5px] leading-relaxed text-muted-foreground">
                        Showing queries from the last {retention} hours. Older activity is deleted
                        automatically.
                      </p>
                    </div>
                  )}
                </Card>
              </main>

              {/* ── Sidebar ── */}
              <aside className="hidden lg:block" aria-label="Account and protection">
                <div className="scrollbar-thin sticky top-20 flex max-h-[calc(100vh-6rem)] flex-col gap-4 overflow-y-auto pb-6 pr-1">
                  <Card className="shrink-0 p-4">
                    <div className="flex items-center justify-between gap-2">
                      <h2 className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
                        Account
                      </h2>
                      <Badge tone="neutral">
                        {devices.length}/{deviceLimit} devices
                      </Badge>
                    </div>
                    <button
                      type="button"
                      onClick={() => setDeviceModalOpen(true)}
                      className="mt-2.5 flex w-full items-center justify-between gap-2 rounded-xs border border-border bg-surface px-3 py-2.5 text-left transition-colors hover:border-primary/45"
                      aria-label={`Active device: ${activeDevice.name}. Manage devices`}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <DeviceIcon icon={activeDevice.icon} size={17} className="text-primary" />
                        <span className="truncate text-[12.5px] font-bold">{activeDevice.name}</span>
                      </span>
                      <Icon name="chevron-down" size={15} className="shrink-0 text-muted-foreground" />
                    </button>

                    <div className="mt-3 space-y-2.5">
                      <div>
                        <p className="text-[9.5px] font-bold uppercase tracking-widest text-muted-foreground">
                          DNS-over-HTTPS
                        </p>
                        <div className="mt-1 flex items-start gap-1.5">
                          <code className="min-w-0 flex-1 break-all rounded-xs border border-border bg-surface px-2 py-1.5 text-[11px] leading-relaxed">
                            {dohBase}/{activeDevice.id}
                          </code>
                          <CopyButton
                            text={`${dohBase}/${activeDevice.id}`}
                            iconOnly
                            ariaLabel="Copy DoH URL"
                          />
                        </div>
                      </div>
                      {dotEnabled ? (
                        <div>
                          <p className="text-[9.5px] font-bold uppercase tracking-widest text-muted-foreground">
                            DNS-over-TLS
                          </p>
                          <div className="mt-1 flex items-start gap-1.5">
                            <code className="min-w-0 flex-1 break-all rounded-xs border border-border bg-surface px-2 py-1.5 text-[11px] leading-relaxed">
                              {activeDevice.id}.{config?.dot_hostname_suffix ?? ''}
                            </code>
                            <CopyButton
                              text={`${activeDevice.id}.${config?.dot_hostname_suffix ?? ''}`}
                              iconOnly
                              ariaLabel="Copy DoT hostname"
                            />
                          </div>
                        </div>
                      ) : (
                        <p className="flex items-center justify-between gap-2 rounded-xs border border-dashed border-border px-2 py-1.5 text-[10.5px] text-muted-foreground">
                          <span className="text-[9.5px] font-bold uppercase tracking-widest">
                            DNS-over-TLS
                          </span>
                          <span>Not enabled on this server</span>
                        </p>
                      )}
                    </div>

                    <div className="mt-3 grid grid-cols-2 gap-2">
                      <Button size="sm" onClick={() => setSetupOpen(true)}>
                        <Icon name="link" size={14} />
                        Connect Device
                      </Button>
                      <a
                        href={appleProfileUrl(accountId, activeDevice.id)}
                        className={buttonClass('secondary', 'sm')}
                        title="Download an Apple configuration profile for this device"
                      >
                        <Icon name="download" size={14} />
                        Apple profile
                      </a>
                    </div>
                    <div className="mt-2 border-t border-border pt-2">
                      <Button
                        variant="ghost"
                        size="sm"
                        className="w-full justify-between"
                        onClick={() => setSettingsOpen(true)}
                      >
                        <span className="flex items-center gap-2">
                          <Icon name="settings" size={15} />
                          Settings
                        </span>
                        <Icon name="chevron-right" size={14} />
                      </Button>
                    </div>
                  </Card>

                  <ProtectionPanel
                    device={activeDevice}
                    policy={policy}
                    lists={lists}
                    busy={saving}
                    onUpdate={updateDevice}
                    className="shrink-0"
                  />
                </div>
              </aside>
            </div>
          </div>

          {/* Mobile bottom navigation */}
          <nav
            aria-label="Dashboard sections"
            className="fixed inset-x-0 bottom-0 z-30 border-t border-border bg-background/95 pb-[env(safe-area-inset-bottom)] backdrop-blur-md lg:hidden"
          >
            <div className="mx-auto grid max-w-md grid-cols-3">
              <button
                type="button"
                onClick={() => window.scrollTo({ top: 0, behavior: 'smooth' })}
                className="flex flex-col items-center gap-1 py-2.5 text-[10px] font-semibold text-primary"
              >
                <Icon name="home" size={18} />
                Dashboard
              </button>
              <button
                type="button"
                onClick={() => setMobileBlockingOpen(true)}
                className="flex flex-col items-center gap-1 py-2.5 text-[10px] font-semibold text-muted-foreground transition-colors hover:text-foreground"
              >
                <Icon name="shield" size={18} />
                Blocking
              </button>
              <button
                type="button"
                onClick={() => setSettingsOpen(true)}
                className="flex flex-col items-center gap-1 py-2.5 text-[10px] font-semibold text-muted-foreground transition-colors hover:text-foreground"
              >
                <Icon name="settings" size={18} />
                Settings
              </button>
            </div>
          </nav>

          {/* Mobile blocking sheet */}
          <Modal
            open={mobileBlockingOpen}
            onClose={() => setMobileBlockingOpen(false)}
            title="Blocking"
            description={`Presets, extra protections, exceptions, filter lists, and custom rules for ${activeDevice.name}.`}
            size="md"
          >
            <ProtectionPanel
              device={activeDevice}
              policy={policy}
              lists={lists}
              busy={saving}
              onUpdate={updateDevice}
              className="border-0 bg-transparent"
            />
          </Modal>

          {/* History window notice */}
          <Modal
            open={windowClicked !== null}
            onClose={() => setWindowClicked(null)}
            title="Longer history is not available yet"
            size="sm"
            footer={
              <Button variant="secondary" size="sm" onClick={() => setWindowClicked(null)} data-autofocus>
                Got it
              </Button>
            }
          >
            <p className="text-[12.5px] leading-relaxed text-muted-foreground">
              <span className="font-semibold text-foreground">{windowClicked} history</span> isn&apos;t
              available yet. Query history is kept for {retention} hours, and the dashboard shows the
              last 24 hours.
            </p>
          </Modal>

          <DeviceManagerModal
            open={deviceModalOpen}
            onClose={() => setDeviceModalOpen(false)}
            accountId={accountId}
            devices={devices}
            activeId={activeDevice.id}
            dohBase={dohBase}
            deviceLimit={deviceLimit}
            onSelect={handleSelectDevice}
            onDevicesChange={handleDevicesChange}
            onChanged={refreshAll}
          />

          <SetupModal
            open={setupOpen}
            onClose={() => setSetupOpen(false)}
            accountId={accountId}
            device={activeDevice}
            token={token}
            config={config}
            dohBase={dohBase}
            onRefreshQueries={refreshAll}
          />

          <SettingsModal
            open={settingsOpen}
            onClose={() => setSettingsOpen(false)}
            accountId={accountId}
            token={token}
            activeDevice={activeDevice}
            devices={devices}
            policy={policy}
            lists={lists}
            config={config}
            onDeviceUpdated={handleDeviceUpdated}
            onDataChanged={refreshAll}
            onAccountDeleted={onAccountDeleted}
            onLogout={onLogout}
          />

          <DomainDetailModal
            open={detailDomain !== null}
            onClose={() => setDetailDomain(null)}
            accountId={accountId}
            deviceId={activeDevice.id}
            deviceName={activeDevice.name}
            devices={devices}
            domain={detailDomain}
          />
        </>
      )}
    </div>
  )
}

