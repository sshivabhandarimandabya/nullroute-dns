// Public landing page. Structure mirrors the original service's landing
// (hero, live network stats, how-it-works flow, query preview, presets,
// comparison, setup tabs, FAQ, about, final call to action) with original
// NullRoute copy and branding.
import { useEffect, useState } from 'react'
import type { ListsResponse, PolicyResponse, Preset, Proof, PublicConfig } from '../types'
import { api } from '../api'
import { cn } from '../lib'
import { formatNumber, relativeDay } from '../format'
import { Link } from '../nav'
import { ActionBadge, Badge, Button, Card, DomainAvatar, LiveDot, Skeleton } from './ui'
import { Icon, type IconName } from './Icon'
import { SiteFooter, SiteNav } from './SiteChrome'
import { AboutSection, FaqSection, FinalCta, SetupSection } from './LandingLower'

export interface LandingProps {
  config: PublicConfig | null
  policy: PolicyResponse | null
  lists: ListsResponse | null
  creating: boolean
  onGetStarted: () => void
  onLogin: () => void
}

const SAMPLE_QUERIES = [
  { domain: 'ad.doubleclick.net', types: 'A', action: 'blocked', source: 'OISD Big', latency: 0.8, seen: 'now' },
  { domain: 'www.wikipedia.org', types: 'A', action: 'allowed', source: '—', latency: 3.5, seen: 'now' },
  { domain: 'tracking.facebook.com', types: 'A', action: 'blocked', source: 'HaGeZi TIF Mini', latency: 0.5, seen: '2s ago' },
  { domain: 'docs.python.org', types: 'A', action: 'allowed', source: '—', latency: 4.1, seen: '3s ago' },
  { domain: 'ads.twitter.com', types: 'HTTPS', action: 'blocked', source: 'OISD Big', latency: 0.6, seen: '5s ago' },
  { domain: 'www.notion.so', types: 'A', action: 'allowed', source: '—', latency: 3.2, seen: '8s ago' },
  { domain: 'pixel.adsafeprotected.com', types: 'A', action: 'blocked', source: 'HaGeZi TIF Mini', latency: 0.4, seen: '12s ago' },
]

const PLATFORMS: { label: string; icon: IconName }[] = [
  { label: 'Apple', icon: 'apple' },
  { label: 'Android', icon: 'android' },
  { label: 'Chrome', icon: 'chrome' },
  { label: 'Firefox', icon: 'flame' },
  { label: 'Windows', icon: 'windows' },
  { label: 'Linux', icon: 'terminal' },
  { label: 'Router', icon: 'router' },
]

const FALLBACK_PRESETS: Preset[] = [
  {
    id: 'standard',
    label: 'Standard',
    description: 'Balanced protection for daily browsing.',
    list_ids: ['oisd-big', 'hagezi-tif'],
  },
  {
    id: 'family',
    label: 'Family',
    description: 'Safer defaults for shared devices.',
    list_ids: [
      'oisd-big',
      'hagezi-tif',
      'oisd-small',
      'firebog-adguard',
      'firebog-easyprivacy',
      'firebog-prigent-ads',
      'firebog-prigent-malware',
      'anti-ad',
    ],
  },
  {
    id: 'strict',
    label: 'Strict',
    description: 'Maximum filtering. More sites may break.',
    list_ids: [],
  },
]

const PRESET_ICONS: Record<string, IconName> = {
  standard: 'shield',
  family: 'house',
  strict: 'zap',
}

const COMPARE_ROWS: { feature: string; ours: boolean; ext: boolean; self: boolean }[] = [
  { feature: 'Blocks ads in all apps', ours: true, ext: false, self: true },
  { feature: 'Works on any device or browser', ours: true, ext: false, self: true },
  { feature: 'Cosmetic filtering (hide elements)', ours: false, ext: true, self: false },
  { feature: 'Per-element / per-page rules', ours: false, ext: true, self: false },
  { feature: 'No hardware or server needed', ours: true, ext: true, self: false },
  { feature: 'Custom block / allow rules', ours: true, ext: true, self: true },
  { feature: 'Works outside your home network', ours: true, ext: true, self: false },
  { feature: 'Per-device profiles', ours: true, ext: false, self: false },
  { feature: 'Content filtering (adult, gambling)', ours: true, ext: false, self: true },
  { feature: 'No signup needed', ours: true, ext: true, self: true },
]

// ── Hero ────────────────────────────────────────────────────────────────────

function Hero({
  creating,
  onGetStarted,
  onLogin,
}: {
  creating: boolean
  onGetStarted: () => void
  onLogin: () => void
}) {
  return (
    <section className="relative overflow-hidden border-b border-border">
      <div aria-hidden="true" className="bg-grid mask-fade-top pointer-events-none absolute inset-0 opacity-80" />
      <div className="relative mx-auto max-w-6xl px-4 pb-14 pt-16 text-center sm:px-6 sm:pb-20 sm:pt-24">
        <ul className="flex flex-wrap items-center justify-center gap-x-2 gap-y-1.5 text-[10px] font-semibold uppercase tracking-widest text-muted-foreground">
          {['No ads', 'Open source client', 'Family safe', 'Your control'].map((item, i) => (
            <li key={item} className="flex items-center gap-2">
              {i > 0 && <span aria-hidden="true" className="text-border">/</span>}
              <span className="inline-flex items-center gap-1.5">
                <span aria-hidden="true" className="h-1 w-1 rounded-full bg-primary" />
                {item}
              </span>
            </li>
          ))}
        </ul>

        <h1 className="mx-auto mt-6 max-w-4xl text-4xl font-extrabold leading-[1.08] tracking-tight sm:text-6xl">
          Block ads at the
          <br />
          <span className="text-primary">DNS level.</span>
        </h1>
        <p className="mx-auto mt-5 max-w-2xl text-sm leading-relaxed text-muted-foreground sm:text-[15px]">
          NullRoute DNS blocks ads, trackers, and malware before they reach you — on every device
          you own. Encrypted, fast, and private by design. No email required. Free.
        </p>

        <div className="mt-8 flex flex-col items-center justify-center gap-2 sm:flex-row">
          <Button size="lg" onClick={onGetStarted} loading={creating} className="w-full sm:w-auto">
            Get Started
            <Icon name="arrow-right" size={15} />
          </Button>
          <Button size="lg" variant="ghost" onClick={onLogin} className="w-full sm:w-auto">
            Already have a key?
            <Icon name="arrow-right" size={15} />
          </Button>
        </div>

        <ul className="mt-9 flex flex-wrap items-center justify-center gap-2" aria-label="Supported platforms">
          {PLATFORMS.map((p) => (
            <li
              key={p.label}
              className="inline-flex items-center gap-1.5 rounded-xs border border-border bg-card/80 px-2.5 py-1.5 text-[11px] font-medium text-muted-foreground"
            >
              <Icon name={p.icon} size={13} />
              {p.label}
            </li>
          ))}
        </ul>

        <p className="mt-7 text-[11px] text-muted-foreground">
          An independent project. Not affiliated with any browser extension or content blocker.
        </p>
      </div>
    </section>
  )
}

// ── Live network stats ──────────────────────────────────────────────────────

function ProofCard({ retentionHours }: { retentionHours: number }) {
  const [proof, setProof] = useState<Proof | null>(null)
  const [failed, setFailed] = useState(false)
  const [tick, setTick] = useState(0)

  useEffect(() => {
    let alive = true
    const load = async () => {
      try {
        const p = await api.proof()
        if (!alive) return
        setProof(p)
        setFailed(false)
      } catch {
        if (alive) setFailed(true)
      }
    }
    void load()
    const id = window.setInterval(load, 30_000)
    return () => {
      alive = false
      window.clearInterval(id)
    }
  }, [])

  useEffect(() => {
    const id = window.setInterval(() => setTick((t) => (t + 1) % SAMPLE_QUERIES.length), 2400)
    return () => window.clearInterval(id)
  }, [])

  const blocked = proof?.blocked_queries ?? 0
  const blockedLabel = proof ? proof.blocked_queries_label : null
  const healthy = proof?.service_healthy ?? true

  return (
    <section aria-label="Network statistics" className="mx-auto -mt-8 max-w-6xl px-4 sm:px-6">
      <Card className="relative overflow-hidden shadow-sm">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3 sm:px-5">
          <div className="flex items-center gap-2.5">
            <h2 className="text-[13px] font-bold">Network stats</h2>
            <Badge tone="success">
              <LiveDot />
              Live
            </Badge>
          </div>
          <p className="text-[10.5px] text-muted-foreground">
            Aggregated, anonymous counters · refreshed every 30s
          </p>
        </div>

        <div className="grid divide-y divide-border md:grid-cols-3 md:divide-x md:divide-y-0">
          <div className="px-4 py-5 sm:px-6">
            <p className="text-[10.5px] font-bold uppercase tracking-widest text-muted-foreground">
              Blocked
            </p>
            {blockedLabel ? (
              <>
                <p className="mt-1.5 text-3xl font-extrabold tracking-tight tabular-nums sm:text-4xl">
                  {blockedLabel}
                </p>
                <p className="mt-1 text-[12px] tabular-nums text-muted-foreground">
                  {formatNumber(blocked)} queries
                </p>
              </>
            ) : (
              <>
                <Skeleton className="mt-2 h-9 w-32" />
                <Skeleton className="mt-2 h-3.5 w-24" />
              </>
            )}
            <p className="mt-1.5 text-[10.5px] uppercase tracking-wider text-muted-foreground">
              {proof?.window_days ?? 90}d window
            </p>
          </div>

          <div className="px-4 py-5 sm:px-6">
            <p className="text-[10.5px] font-bold uppercase tracking-widest text-muted-foreground">
              Accounts
            </p>
            {proof ? (
              <p className="mt-1.5 text-3xl font-extrabold tracking-tight tabular-nums sm:text-4xl">
                {formatNumber(proof.total_accounts)}
              </p>
            ) : (
              <Skeleton className="mt-2 h-9 w-28" />
            )}
            <p className="mt-1.5 text-[10.5px] uppercase tracking-wider text-muted-foreground">
              On network
            </p>
          </div>

          <div className="px-4 py-5 sm:px-6">
            <p className="text-[10.5px] font-bold uppercase tracking-widest text-muted-foreground">
              Status
            </p>
            <p className="mt-1.5 flex items-center gap-2 text-3xl font-extrabold tracking-tight sm:text-4xl">
              {proof ? (
                <>
                  <span
                    aria-hidden="true"
                    className={cn(
                      'h-2.5 w-2.5 rounded-full',
                      healthy ? 'bg-[var(--success)]' : 'bg-[var(--warning)]',
                    )}
                  />
                  {healthy ? 'Healthy' : 'Degraded'}
                </>
              ) : (
                <Skeleton className="h-9 w-32" />
              )}
            </p>
            <p className="mt-1.5 text-[10.5px] uppercase tracking-wider text-muted-foreground">
              {failed && !proof
                ? 'Stats temporarily unavailable'
                : healthy
                  ? 'Active · No active incidents'
                  : 'Investigating · Some queries may fail'}
            </p>
          </div>
        </div>

        <div className="border-t border-border">
          <div className="flex items-center justify-between gap-2 px-4 pb-1 pt-3 sm:px-5">
            <p className="text-[10.5px] font-bold uppercase tracking-widest text-muted-foreground">
              Recent activity
            </p>
            <Badge tone="neutral">Sample</Badge>
          </div>
          <ul className="sample-ticker px-2 pb-2 sm:px-3">
            {SAMPLE_QUERIES.slice(0, 5).map((q, i) => (
              <li
                key={q.domain}
                data-active={tick === i}
                className="flex items-center gap-3 rounded-xs px-2 py-1.5"
              >
                <DomainAvatar domain={q.domain} action={q.action} className="h-6 w-6 text-[10px]" />
                <code className="min-w-0 flex-1 truncate text-[12px]">{q.domain}</code>
                <span className="hidden w-24 shrink-0 truncate text-[10.5px] text-muted-foreground sm:block">
                  {q.source}
                </span>
                <ActionBadge action={q.action} />
                <span className="w-12 shrink-0 text-right text-[10.5px] tabular-nums text-muted-foreground">
                  {q.latency.toFixed(1)}ms
                </span>
              </li>
            ))}
          </ul>
          <p className="border-t border-border px-4 py-2.5 text-[10.5px] leading-relaxed text-muted-foreground sm:px-5">
            Illustrative sample rows. Query history on your account stays private for the last{' '}
            {retentionHours} hours.
          </p>
        </div>
      </Card>
    </section>
  )
}

// ── How it works ────────────────────────────────────────────────────────────

function HowSection() {
  return (
    <section id="how" className="scroll-mt-20">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="max-w-2xl">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">How it works</p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            Blocked before the connection is ever made
          </h2>
          <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
            Every app on your device asks DNS for an address before it connects. NullRoute DNS
            answers that question, and refuses to answer for ads, trackers, and malware.
          </p>
        </div>

        <Card className="relative mt-8 overflow-hidden">
          <div aria-hidden="true" className="bg-dots pointer-events-none absolute inset-0 opacity-40" />
          <div className="relative grid gap-6 p-5 sm:p-6 lg:grid-cols-[1fr_auto_1.15fr_auto_1fr] lg:items-center lg:gap-3">
            {/* 1. Device */}
            <div className="rounded-xs border border-border bg-card p-4">
              <div className="flex items-center gap-2 text-[11px] font-bold uppercase tracking-widest text-muted-foreground">
                <Icon name="phone" size={14} className="text-primary" />
                Your device
              </div>
              <ul className="mt-3 space-y-2">
                {[
                  { icon: 'phone' as IconName, label: 'iPhone', sub: 'asks for github.com' },
                  { icon: 'tv' as IconName, label: 'Smart TV', sub: 'asks for ads.example' },
                  { icon: 'laptop' as IconName, label: 'Laptop', sub: 'asks for fonts.example' },
                ].map((d) => (
                  <li
                    key={d.label}
                    className="flex items-center gap-2.5 rounded-xs border border-border bg-surface px-2.5 py-2"
                  >
                    <Icon name={d.icon} size={15} className="text-muted-foreground" />
                    <div className="min-w-0 flex-1">
                      <p className="text-[12px] font-semibold">{d.label}</p>
                      <p className="truncate text-[10.5px] text-muted-foreground">{d.sub}</p>
                    </div>
                  </li>
                ))}
              </ul>
            </div>

            <FlowArrow label="DNS query" />

            {/* 2. Resolver */}
            <div className="rounded-xs border border-primary/35 bg-primary/5 p-4">
              <div className="flex items-center gap-2 text-[11px] font-bold uppercase tracking-widest text-primary">
                <Icon name="shield-check" size={14} />
                NullRoute DNS
              </div>
              <p className="mt-3 text-[12.5px] font-semibold">Filters + custom rules</p>
              <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">
                Every lookup is checked against your enabled lists and rules, delivered over
                encrypted DNS.
              </p>
              <div className="mt-3 flex flex-wrap gap-1.5">
                {['OISD Big', 'HaGeZi TIF Mini', 'Custom rules'].map((chip) => (
                  <span
                    key={chip}
                    className="rounded-xs border border-primary/25 bg-card px-1.5 py-0.5 text-[10px] font-semibold text-primary"
                  >
                    {chip}
                  </span>
                ))}
              </div>
              <div className="mt-3 flex flex-wrap gap-1.5 text-[10px] text-muted-foreground">
                <span className="inline-flex items-center gap-1 rounded-xs border border-border bg-card px-1.5 py-0.5">
                  <Icon name="lock" size={10} /> Encrypted DoH
                </span>
                <span className="inline-flex items-center gap-1 rounded-xs border border-border bg-card px-1.5 py-0.5">
                  <Icon name="clock" size={10} /> Cached locally
                </span>
              </div>
            </div>

            <FlowArrow label="Verdict" />

            {/* 3. Outcomes */}
            <div className="space-y-2.5">
              <div className="rounded-xs border border-[color-mix(in_oklab,var(--success)_35%,var(--border))] bg-card p-3.5">
                <div className="flex items-center gap-2">
                  <span className="inline-flex h-6 w-6 items-center justify-center rounded-xs bg-success/10 text-success">
                    <Icon name="check" size={13} />
                  </span>
                  <code className="min-w-0 flex-1 truncate text-[12.5px] font-semibold">github.com</code>
                  <Badge tone="success">allowed</Badge>
                </div>
                <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
                  Real address returned. The connection opens normally.
                </p>
              </div>
              <div className="rounded-xs border border-[color-mix(in_oklab,var(--destructive)_35%,var(--border))] bg-card p-3.5">
                <div className="flex items-center gap-2">
                  <span className="inline-flex h-6 w-6 items-center justify-center rounded-xs bg-destructive/10 text-destructive">
                    <Icon name="x" size={13} />
                  </span>
                  <code className="min-w-0 flex-1 truncate text-[12.5px] font-semibold">
                    ad.doubleclick.net
                  </code>
                  <Badge tone="destructive">blocked</Badge>
                </div>
                <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
                  Answered with 0.0.0.0 (or no record). The connection is never made.
                </p>
              </div>
            </div>
          </div>
        </Card>
      </div>
    </section>
  )
}

function FlowArrow({ label }: { label: string }) {
  return (
    <div className="flex items-center justify-center gap-2 text-[10px] font-semibold uppercase tracking-widest text-muted-foreground lg:flex-col lg:gap-1">
      <Icon name="arrow-right" size={16} className="rotate-90 text-primary lg:rotate-0" />
      <span>{label}</span>
    </div>
  )
}

// ── Recent queries preview ──────────────────────────────────────────────────

function QueriesPreview({
  retentionHours,
  creating,
  onGetStarted,
}: {
  retentionHours: number
  creating: boolean
  onGetStarted: () => void
}) {
  return (
    <section id="queries" className="scroll-mt-20 border-t border-border bg-surface/30">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="max-w-2xl">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">Visibility</p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            See what your devices are asking for
          </h2>
          <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
            Domain, verdict, which list matched, and how long it took. Only you can see it.
          </p>
        </div>

        <Card className="mt-8 overflow-hidden">
          <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-3 sm:px-5">
            <div className="flex items-center gap-2.5">
              <h3 className="text-[13px] font-bold">Recent Queries</h3>
              <Badge tone="success">
                <LiveDot />
                Live
              </Badge>
            </div>
            <Badge tone="neutral">Sample</Badge>
          </div>
          <div className="scrollbar-thin overflow-x-auto">
            <table className="w-full min-w-[680px] text-left text-[12px]">
              <thead>
                <tr className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
                  <th scope="col" className="px-4 py-2.5 font-bold sm:px-5">Domain</th>
                  <th scope="col" className="px-3 py-2.5 font-bold">Types</th>
                  <th scope="col" className="px-3 py-2.5 font-bold">Action</th>
                  <th scope="col" className="px-3 py-2.5 font-bold">Source</th>
                  <th scope="col" className="px-3 py-2.5 text-right font-bold">Avg Latency</th>
                  <th scope="col" className="px-4 py-2.5 text-right font-bold sm:px-5">Seen</th>
                </tr>
              </thead>
              <tbody>
                {SAMPLE_QUERIES.map((q) => (
                  <tr key={q.domain} className="border-t border-border">
                    <td className="px-4 py-2.5 sm:px-5">
                      <div className="flex items-center gap-2.5">
                        <DomainAvatar domain={q.domain} action={q.action} className="h-6 w-6 text-[10px]" />
                        <code className="text-[12px] font-semibold">{q.domain}</code>
                      </div>
                    </td>
                    <td className="px-3 py-2.5">
                      <span className="rounded-xs border border-border bg-surface px-1.5 py-0.5 text-[10px] text-muted-foreground">
                        {q.types}
                      </span>
                    </td>
                    <td className="px-3 py-2.5">
                      <ActionBadge action={q.action} />
                    </td>
                    <td className="px-3 py-2.5 text-[11px] text-muted-foreground">{q.source}</td>
                    <td className="px-3 py-2.5 text-right tabular-nums text-muted-foreground">
                      {q.latency.toFixed(1)}ms
                    </td>
                    <td className="px-4 py-2.5 text-right text-[11px] text-muted-foreground sm:px-5">{q.seen}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="flex flex-col gap-3 border-t border-border bg-surface/60 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between sm:px-5">
            <p className="flex items-start gap-2 text-[11.5px] leading-relaxed text-muted-foreground">
              <Icon name="lock" size={14} className="mt-0.5 shrink-0 text-primary" />
              Only you can see it. View and search the last {retentionHours} hours, or clear your
              history whenever you like.
            </p>
            <Button size="sm" variant="secondary" onClick={onGetStarted} loading={creating} className="shrink-0">
              Get Started
            </Button>
          </div>
        </Card>
      </div>
    </section>
  )
}

// ── Presets ─────────────────────────────────────────────────────────────────

function PresetsSection({
  policy,
  lists,
  creating,
  onGetStarted,
}: {
  policy: PolicyResponse | null
  lists: ListsResponse | null
  creating: boolean
  onGetStarted: () => void
}) {
  const presets = policy && policy.presets.length > 0 ? policy.presets : FALLBACK_PRESETS
  const nameById = new Map<string, string>()
  for (const l of lists?.lists ?? []) nameById.set(l.id, l.name)

  return (
    <section id="presets" className="scroll-mt-20 border-t border-border">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="max-w-2xl">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">Controls</p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            Pick a mode. Or take the lists apart.
          </h2>
          <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
            Three presets cover most people. If you want to go further, every list stays open to
            you, and you can add your own allow and block rules.
          </p>
        </div>

        <div className="mt-8 grid gap-4 md:grid-cols-3">
          {presets.map((p) => {
            const isStrictAll = p.id === 'strict' && p.list_ids.length === 0
            const names = p.list_ids.map((id) => nameById.get(id) ?? id)
            const shown = names.slice(0, 4)
            const restCount = names.length - shown.length
            return (
              <Card key={p.id} className="flex flex-col p-5">
                <div className="flex items-center gap-2.5">
                  <span className="inline-flex h-8 w-8 items-center justify-center rounded-xs border border-border bg-surface text-primary">
                    <Icon name={PRESET_ICONS[p.id] ?? 'shield'} size={16} />
                  </span>
                  <h3 className="text-sm font-bold">{p.label}</h3>
                </div>
                <p className="mt-3 text-[12.5px] leading-relaxed text-muted-foreground">
                  {p.description}
                </p>
                <div className="mt-4 flex flex-wrap gap-1.5">
                  {isStrictAll ? (
                    <span className="rounded-xs border border-border bg-surface px-1.5 py-0.5 text-[10.5px] text-muted-foreground">
                      Every list in the catalog
                    </span>
                  ) : (
                    shown.map((name) => (
                      <span
                        key={name}
                        className="rounded-xs border border-border bg-surface px-1.5 py-0.5 text-[10.5px] text-muted-foreground"
                      >
                        {name}
                      </span>
                    ))
                  )}
                  {restCount > 0 && (
                    <span className="rounded-xs border border-border px-1.5 py-0.5 text-[10.5px] text-muted-foreground">
                      +{restCount} more
                    </span>
                  )}
                </div>
                <div className="mt-auto pt-5 text-[11px] text-muted-foreground">
                  {isStrictAll
                    ? 'Enables every available filter list.'
                    : `${p.list_ids.length} list${p.list_ids.length === 1 ? '' : 's'} enabled`}
                </div>
              </Card>
            )
          })}
        </div>

        <div className="mt-5 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <p className="text-[12px] text-muted-foreground">
            {lists ? (
              <>
                {lists.lists.length} curated lists · {formatNumber(lists.total_domains)} list entries
                · refreshed {relativeDay(lists.updated_at)}
                {lists.stale ? ' · update overdue' : ''}
              </>
            ) : (
              <Skeleton className="h-4 w-72" />
            )}
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <Link
              to="/filters"
              className="inline-flex h-8 items-center gap-1.5 rounded-xs border border-border bg-card px-3 text-[12px] font-semibold transition-colors hover:bg-surface"
            >
              Browse the filter catalog
              <Icon name="arrow-right" size={13} />
            </Link>
            <Button size="sm" variant="ghost" onClick={onGetStarted} loading={creating}>
              Get Started
              <Icon name="arrow-right" size={13} />
            </Button>
          </div>
        </div>
      </div>
    </section>
  )
}

// ── Comparison table ────────────────────────────────────────────────────────

function CompareCell({ value, highlight = false }: { value: boolean; highlight?: boolean }) {
  return (
    <td className={cn('px-3 py-2.5 text-center', highlight && 'bg-primary/5')}>
      {value ? (
        <Icon name="check" size={15} className="mx-auto text-[var(--success)]" />
      ) : (
        <Icon name="x" size={15} className="mx-auto text-muted-foreground/70" />
      )}
      <span className="sr-only">{value ? 'Yes' : 'No'}</span>
    </td>
  )
}

function CompareSection() {
  return (
    <section id="compare" className="scroll-mt-20 border-t border-border bg-surface/30">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="max-w-2xl">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">Compare</p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            DNS blocking vs browser extensions
          </h2>
          <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
            They solve different halves of the problem. Here is where each one wins.
          </p>
        </div>

        <Card className="mt-8 overflow-hidden">
          <div className="scrollbar-thin overflow-x-auto">
            <table className="w-full min-w-[600px] text-left text-[12px]">
              <thead>
                <tr className="border-b border-border">
                  <th scope="col" className="px-4 py-3 text-[10px] font-bold uppercase tracking-widest text-muted-foreground sm:px-5">
                    Feature
                  </th>
                  <th scope="col" className="bg-primary/5 px-3 py-3 text-center text-[11px] font-bold">
                    NullRoute DNS
                  </th>
                  <th scope="col" className="px-3 py-3 text-center text-[11px] font-semibold text-muted-foreground">
                    Browser Ext.
                  </th>
                  <th scope="col" className="px-3 py-3 text-center text-[11px] font-semibold text-muted-foreground">
                    Home Server
                  </th>
                </tr>
              </thead>
              <tbody>
                {COMPARE_ROWS.map((row) => (
                  <tr key={row.feature} className="border-t border-border">
                    <th scope="row" className="px-4 py-2.5 text-left text-[12px] font-medium sm:px-5">
                      {row.feature}
                    </th>
                    <CompareCell value={row.ours} highlight />
                    <CompareCell value={row.ext} />
                    <CompareCell value={row.self} />
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>

        <p className="mt-4 max-w-3xl text-[12px] leading-relaxed text-muted-foreground">
          Browser extensions offer the most precise blocking inside a desktop browser. DNS blocking
          covers your whole device and every app, but cannot match per-element precision. They work
          best together.
        </p>
      </div>
    </section>
  )
}

// ── Page ────────────────────────────────────────────────────────────────────

export function Landing({ config, policy, lists, creating, onGetStarted, onLogin }: LandingProps) {
  const retention = config?.query_retention_hours ?? 24
  const repo = config?.release_repo
  return (
    <div className="flex min-h-dvh flex-col bg-background">
      <SiteNav creating={creating} onGetStarted={onGetStarted} onLogin={onLogin} />
      <main className="flex-1">
        <Hero creating={creating} onGetStarted={onGetStarted} onLogin={onLogin} />
        <ProofCard retentionHours={retention} />
        <div className="mt-4" />
        <HowSection />
        <QueriesPreview retentionHours={retention} creating={creating} onGetStarted={onGetStarted} />
        <PresetsSection policy={policy} lists={lists} creating={creating} onGetStarted={onGetStarted} />
        <CompareSection />
        <SetupSection config={config} creating={creating} onGetStarted={onGetStarted} />
        <FaqSection config={config} />
        <AboutSection releaseRepo={repo} retentionHours={retention} />
        <FinalCta creating={creating} onGetStarted={onGetStarted} onLogin={onLogin} />
      </main>
      <SiteFooter releaseRepo={repo} onLogin={onLogin} onGetStarted={onGetStarted} />
    </div>
  )
}
