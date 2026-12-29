// Dashboard visual widgets: activity chart, DNS map, top-domain lists, and the
// per-domain detail modal. Charts are hand-built SVG (no chart dependency).
import { useEffect, useState } from 'react'
import type { Bucket, Device, DomainStats, MapDomain, TopDomain } from '../types'
import { api, errorMessage } from '../api'
import { cn } from '../lib'
import { compactNumber, formatDateTime, formatHour, formatNumber, relativeTime } from '../format'
import { ActionBadge, Button, Card, Modal, Skeleton } from './ui'
import { Icon, type IconName } from './Icon'

// ── Small pieces ────────────────────────────────────────────────────────────

export function TypeChip({ type }: { type: string }) {
  return (
    <span className="inline-flex items-center rounded-xs border border-border bg-surface px-1.5 py-0.5 text-[10px] font-semibold leading-none text-muted-foreground">
      {type}
    </span>
  )
}

export function Sparkline({ data, tone = 'primary' }: { data: number[]; tone?: 'primary' | 'neutral' }) {
  const vals = data && data.length > 0 ? data : new Array(24).fill(0)
  const max = Math.max(1, ...vals)
  const W = 72
  const H = 20
  const bw = W / vals.length
  const fill = tone === 'primary' ? 'var(--primary)' : 'var(--foreground)'
  return (
    <svg width={W} height={H} viewBox={`0 0 ${W} ${H}`} aria-hidden="true" className="shrink-0">
      {vals.map((v, i) => {
        const h = v > 0 ? Math.max(2, (v / max) * (H - 2)) : 1
        return (
          <rect
            key={i}
            x={i * bw + 0.5}
            y={H - h}
            width={Math.max(1, bw - 1)}
            height={h}
            fill={v > 0 ? fill : 'var(--border)'}
            opacity={v > 0 ? 0.85 : 0.7}
          />
        )
      })}
    </svg>
  )
}

// ── Activity chart ──────────────────────────────────────────────────────────

function niceMax(v: number): number {
  if (v <= 4) return 4
  const pow = Math.pow(10, Math.floor(Math.log10(v)))
  const n = v / pow
  const step = n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10
  return step * pow
}

export function ActivityChart({ buckets, hours }: { buckets: Bucket[]; hours: number }) {
  const [hover, setHover] = useState<number | null>(null)

  if (buckets.length === 0) {
    return <Skeleton className="h-[230px] w-full" />
  }

  const n = buckets.length
  const W = 760
  const H = 230
  const left = 42
  const right = 10
  const top = 16
  const bottom = 28
  const plotW = W - left - right
  const plotH = H - top - bottom
  const maxVal = Math.max(1, ...buckets.map((b) => b.total))
  const yMax = niceMax(maxVal)
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((t) => Math.round(yMax * t))
  const colW = plotW / n
  const barW = Math.max(2, colW * 0.62)
  const y = (v: number) => top + plotH - (v / yMax) * plotH
  const totalQueries = buckets.reduce((a, b) => a + b.total, 0)
  const bucketSec = Math.max(1, Math.floor((hours * 3600) / n))
  const hovered = hover !== null ? buckets[hover] : undefined

  return (
    <div className="relative">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="h-[230px] w-full"
        role="img"
        aria-label={`Activity chart: ${totalQueries} queries over the last ${hours} hours`}
        onMouseLeave={() => setHover(null)}
      >
        {ticks.map((t, i) => (
          <g key={i}>
            <line
              x1={left}
              x2={W - right}
              y1={y(t)}
              y2={y(t)}
              stroke="var(--grid-line)"
              strokeWidth="1"
              strokeDasharray={i === 0 ? undefined : '3 3'}
            />
            <text
              x={left - 8}
              y={y(t) + 3.5}
              textAnchor="end"
              fontSize="10"
              fill="var(--muted-foreground)"
            >
              {t >= 10000 ? compactNumber(t) : formatNumber(t)}
            </text>
          </g>
        ))}

        {buckets.map((b, i) => {
          const x = left + i * colW + (colW - barW) / 2
          const base = top + plotH
          const totalH = b.total > 0 ? Math.max(1, base - y(b.total)) : 0
          const blockedH = b.blocked > 0 ? Math.max(1, base - y(b.blocked)) : 0
          return (
            <g key={b.ts}>
              {totalH > 0 && (
                <rect
                  x={x}
                  y={base - totalH}
                  width={barW}
                  height={totalH}
                  rx="1"
                  fill="color-mix(in oklab, var(--foreground) 13%, transparent)"
                />
              )}
              {blockedH > 0 && (
                <rect x={x} y={base - blockedH} width={barW} height={blockedH} rx="1" fill="var(--primary)" />
              )}
              <rect
                x={left + i * colW}
                y={top}
                width={colW}
                height={plotH}
                fill="transparent"
                onMouseEnter={() => setHover(i)}
                onTouchStart={() => setHover(i)}
              />
            </g>
          )
        })}

        {buckets.map((b, i) =>
          i % 4 === 0 ? (
            <text
              key={b.ts}
              x={left + i * colW + colW / 2}
              y={H - 8}
              textAnchor="middle"
              fontSize="10"
              fill="var(--muted-foreground)"
            >
              {formatHour(b.ts)}
            </text>
          ) : null,
        )}
      </svg>

      {hovered && hover !== null && (
        <div
          className="pointer-events-none absolute top-0 z-10 w-44 -translate-x-1/2 rounded-xs border border-border bg-card px-2.5 py-2 text-[11px] shadow-lg"
          style={{
            left: `${Math.min(88, Math.max(12, ((left + (hover + 0.5) * colW) / W) * 100))}%`,
          }}
        >
          <p className="font-bold">
            {formatHour(hovered.ts - bucketSec / 2)} – {formatHour(hovered.ts + bucketSec / 2)}
          </p>
          <p className="mt-1 flex justify-between gap-3 text-muted-foreground">
            <span>Total</span>
            <span className="font-semibold tabular-nums text-foreground">
              {formatNumber(hovered.total)}
            </span>
          </p>
          <p className="flex justify-between gap-3 text-muted-foreground">
            <span>Blocked</span>
            <span className="font-semibold tabular-nums text-primary">
              {formatNumber(hovered.blocked)}
            </span>
          </p>
        </div>
      )}

      {totalQueries === 0 && (
        <div className="pointer-events-none absolute inset-x-0 top-[42%] flex justify-center">
          <p className="rounded-xs border border-border bg-card/95 px-3 py-1.5 text-[11.5px] text-muted-foreground">
            No DNS queries in this window yet.
          </p>
        </div>
      )}
    </div>
  )
}

// ── DNS map ─────────────────────────────────────────────────────────────────

export function DnsMapCard({
  domains,
  onSelect,
}: {
  domains: MapDomain[] | null
  onSelect: (domain: string) => void
}) {
  const top = (domains ?? []).slice(0, 24)
  const max = Math.max(1, ...top.map((d) => d.count))
  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
        <div>
          <h3 className="flex items-center gap-2 text-[12.5px] font-bold">
            <Icon name="globe" size={15} className="text-primary" />
            DNS Map
          </h3>
          <p className="mt-0.5 text-[10.5px] text-muted-foreground">
            Top domains across your account · click any domain to inspect
          </p>
        </div>
        <div className="flex items-center gap-3 text-[10px] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className="h-2 w-2 rounded-xs bg-destructive/60" />
            Blocked
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className="h-2 w-2 rounded-xs border border-border bg-surface" />
            Allowed
          </span>
        </div>
      </div>
      <div className="p-4">
        {domains === null ? (
          <div className="flex flex-wrap gap-2">
            {[72, 96, 60, 84, 110, 68, 90, 56].map((w, i) => (
              <Skeleton key={i} className="h-7" style={{ width: w }} />
            ))}
          </div>
        ) : top.length === 0 ? (
          <p className="py-3 text-center text-[11.5px] text-muted-foreground">
            No domains yet. Domains will appear here as your devices send queries.
          </p>
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            {top.map((d) => {
              const size = 11 + Math.round(Math.sqrt(d.count / max) * 3)
              const cls =
                d.action === 'blocked'
                  ? 'border-[color-mix(in_oklab,var(--destructive)_30%,transparent)] bg-destructive/10 text-destructive hover:bg-destructive/15'
                  : d.action === 'mixed'
                    ? 'border-[color-mix(in_oklab,var(--warning)_35%,transparent)] bg-warning/10 text-[var(--warning)] hover:bg-warning/15'
                    : 'border-border bg-surface text-foreground hover:bg-muted'
              return (
                <button
                  key={d.domain}
                  type="button"
                  onClick={() => onSelect(d.domain)}
                  title={`${d.domain}: ${d.count} ${d.count === 1 ? 'query' : 'queries'} (${d.action})`}
                  style={{ fontSize: `${size}px` }}
                  className={cn(
                    'inline-flex max-w-full items-center gap-1.5 rounded-xs border px-2 py-1 font-semibold leading-snug transition-colors',
                    cls,
                  )}
                >
                  <span className="max-w-[200px] truncate">{d.domain}</span>
                  <span className="shrink-0 text-[10px] font-bold tabular-nums opacity-70">{d.count}</span>
                </button>
              )
            })}
          </div>
        )}
      </div>
    </Card>
  )
}

// ── Top blocked / most visited ──────────────────────────────────────────────

function TopList({
  title,
  icon,
  items,
  empty,
  loading,
  onSelect,
}: {
  title: string
  icon: IconName
  items: TopDomain[]
  empty: string
  loading: boolean
  onSelect: (domain: string) => void
}) {
  return (
    <Card className="p-4">
      <div className="flex items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 text-[12.5px] font-bold">
          <Icon name={icon} size={15} className="text-primary" />
          {title}
        </h3>
        <span className="text-[9.5px] font-bold uppercase tracking-widest text-muted-foreground">
          last 24h
        </span>
      </div>
      {loading ? (
        <div className="mt-3 space-y-2">
          <Skeleton className="h-6 w-full" />
          <Skeleton className="h-6 w-full" />
          <Skeleton className="h-6 w-full" />
        </div>
      ) : items.length === 0 ? (
        <p className="mt-3 text-[11.5px] leading-relaxed text-muted-foreground">{empty}</p>
      ) : (
        <ul className="mt-2 divide-y divide-border">
          {items.map((t, i) => (
            <li key={t.domain}>
              <button
                type="button"
                onClick={() => onSelect(t.domain)}
                className="-mx-1 flex w-[calc(100%+0.5rem)] items-center gap-2.5 rounded-xs px-1 py-2 text-left transition-colors hover:bg-surface/70"
              >
                <span className="w-3 shrink-0 text-[10px] font-bold tabular-nums text-muted-foreground">
                  {i + 1}
                </span>
                <span className="min-w-0 flex-1 truncate text-[12px] font-medium">{t.domain}</span>
                <Sparkline data={t.hourly} />
                <span className="w-8 shrink-0 text-right text-[11px] font-semibold tabular-nums">
                  {t.count}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

export function TopListsSection({
  topBlocked,
  topAllowed,
  loading,
  onSelect,
}: {
  topBlocked: TopDomain[]
  topAllowed: TopDomain[]
  loading: boolean
  onSelect: (domain: string) => void
}) {
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <TopList
        title="Top Blocked"
        icon="shield"
        items={topBlocked}
        loading={loading}
        empty="Nothing blocked yet. Blocked domains will be ranked here."
        onSelect={onSelect}
      />
      <TopList
        title="Most Visited"
        icon="activity"
        items={topAllowed}
        loading={loading}
        empty="No allowed lookups yet. Domains your devices visit will be ranked here."
        onSelect={onSelect}
      />
    </div>
  )
}

// ── Domain detail modal ─────────────────────────────────────────────────────

function StatBox({ label, value, accent }: { label: string; value: string; accent?: string }) {
  return (
    <div className="rounded-xs border border-border bg-surface/50 px-3 py-2.5">
      <p className="text-[9.5px] font-bold uppercase tracking-widest text-muted-foreground">{label}</p>
      <p className={cn('mt-1 text-lg font-extrabold tabular-nums leading-none', accent)}>{value}</p>
    </div>
  )
}

function DetailRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5 border-b border-border py-2.5 last:border-0 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <dt className="shrink-0 text-[10.5px] font-bold uppercase tracking-wider text-muted-foreground">
        {label}
      </dt>
      <dd className="flex min-w-0 flex-wrap items-center gap-1.5 text-[12px] sm:justify-end">
        {children}
      </dd>
    </div>
  )
}

function ChipCount({ name, count }: { name: string; count: number }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-xs border border-border bg-card px-1.5 py-0.5 text-[11px]">
      <span className="max-w-[220px] truncate">{name}</span>
      <span className="font-bold tabular-nums text-muted-foreground">{count}</span>
    </span>
  )
}

export function DomainDetailModal({
  open,
  onClose,
  accountId,
  deviceId,
  deviceName,
  devices,
  domain,
}: {
  open: boolean
  onClose: () => void
  accountId: string
  deviceId: string
  deviceName: string
  devices: Device[]
  domain: string | null
}) {
  const [data, setData] = useState<DomainStats | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!open || !domain) return
    let alive = true
    setLoading(true)
    setError(null)
    setData(null)
    api
      .domainStats(accountId, deviceId, domain)
      .then((res) => {
        if (alive) setData(res)
      })
      .catch((e) => {
        if (alive) setError(errorMessage(e))
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [open, domain, accountId, deviceId, attempt])

  const deviceNameById = (id: string) => devices.find((d) => d.id === id)?.name ?? id

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={
        <span className="flex flex-wrap items-center gap-2">
          <span className="break-all">{domain ?? 'Domain'}</span>
          {data && !loading && <ActionBadge action={data.action} />}
        </span>
      }
      description={
        <>
          Domain activity for <span className="font-semibold text-foreground">{deviceName}</span> ·
          last 24 hours
        </>
      }
      size="md"
      footer={
        <Button variant="secondary" size="sm" onClick={onClose}>
          Close
        </Button>
      }
    >
      {loading && (
        <div className="space-y-3">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {[0, 1, 2, 3].map((i) => (
              <Skeleton key={i} className="h-16 w-full" />
            ))}
          </div>
          <Skeleton className="h-40 w-full" />
        </div>
      )}

      {!loading && error && (
        <div className="rounded-xs border border-[color-mix(in_oklab,var(--destructive)_35%,var(--border))] bg-destructive/5 p-3.5">
          <p className="flex items-start gap-2 text-[12px] text-destructive">
            <Icon name="alert" size={14} className="mt-0.5 shrink-0" />
            {error}
          </p>
          <Button size="sm" variant="secondary" className="mt-3" onClick={() => setAttempt((a) => a + 1)}>
            <Icon name="refresh" size={13} />
            Try again
          </Button>
        </div>
      )}

      {!loading && data && data.action === 'none' && (
        <div className="py-4 text-center">
          <span className="mx-auto inline-flex h-10 w-10 items-center justify-center rounded-xs border border-border bg-surface text-muted-foreground">
            <Icon name="search" size={18} />
          </span>
          <p className="mt-3 text-[12.5px] font-semibold">No queries in the last 24 hours</p>
          <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">
            This device profile has no stored lookups for this domain. History older than 24 hours is
            removed automatically.
          </p>
        </div>
      )}

      {!loading && data && data.action !== 'none' && (
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            <StatBox label="Queries" value={formatNumber(data.total_queries)} />
            <StatBox label="Blocked" value={formatNumber(data.blocked_count)} accent="text-primary" />
            <StatBox label="Allowed" value={formatNumber(data.allowed_count)} />
            <StatBox label="Block rate" value={`${data.block_rate}%`} />
          </div>

          <dl className="rounded-xs border border-border bg-surface/40 px-3">
            <DetailRow label="Query types">
              {Object.keys(data.query_types).length === 0 ? (
                <span className="text-muted-foreground">—</span>
              ) : (
                Object.entries(data.query_types)
                  .sort((a, b) => b[1] - a[1])
                  .map(([name, count]) => <ChipCount key={name} name={name} count={count} />)
              )}
            </DetailRow>
            <DetailRow label="Outcome sources">
              {Object.keys(data.sources).length === 0 ? (
                <span className="text-muted-foreground">—</span>
              ) : (
                Object.entries(data.sources)
                  .sort((a, b) => b[1] - a[1])
                  .map(([name, count]) => <ChipCount key={name} name={name} count={count} />)
              )}
            </DetailRow>
            <DetailRow label="Average latency">
              <span className="tabular-nums">{data.latency_avg_ms.toFixed(2)} ms</span>
            </DetailRow>
            <DetailRow label="First seen">
              <span>{formatDateTime(data.first_seen)}</span>
              <span className="text-[10.5px] text-muted-foreground">
                ({relativeTime(data.first_seen, Date.now())})
              </span>
            </DetailRow>
            <DetailRow label="Last seen">
              <span>{formatDateTime(data.last_seen)}</span>
              <span className="text-[10.5px] text-muted-foreground">
                ({relativeTime(data.last_seen, Date.now())})
              </span>
            </DetailRow>
            <DetailRow label="Devices">
              {data.devices.length === 0 ? (
                <span className="text-muted-foreground">—</span>
              ) : (
                data.devices.map((d) => (
                  <ChipCount key={d.device_id} name={deviceNameById(d.device_id)} count={d.count} />
                ))
              )}
            </DetailRow>
          </dl>
        </div>
      )}
    </Modal>
  )
}
