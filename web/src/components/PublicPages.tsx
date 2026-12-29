// Standalone public pages: /filters, /privacy, /terms. They render both for
// signed-out visitors and for signed-in users (with a way back to the app).
import { useEffect, useState, type ReactNode } from 'react'
import type { ListsResponse, PublicConfig } from '../types'
import { api, errorMessage } from '../api'
import { cn } from '../lib'
import { categoryLabel, CATEGORY_ORDER, formatNumber, relativeDay } from '../format'
import { Link } from '../nav'
import { Badge, Button, Card, Skeleton } from './ui'
import { Icon } from './Icon'
import { SiteFooter, SiteNav } from './SiteChrome'

export interface PublicPageProps {
  path: 'filters' | 'privacy' | 'terms'
  config: PublicConfig | null
  lists: ListsResponse | null
  inApp: boolean
  onBack: () => void
  onLogin: () => void
  onGetStarted: () => void
  creating: boolean
}

function PageHeader({ eyebrow, title, intro }: { eyebrow: string; title: string; intro: ReactNode }) {
  return (
    <div className="max-w-2xl">
      <p className="text-[11px] font-bold uppercase tracking-widest text-primary">{eyebrow}</p>
      <h1 className="mt-2 text-3xl font-extrabold tracking-tight sm:text-4xl">{title}</h1>
      <div className="mt-3 text-sm leading-relaxed text-muted-foreground">{intro}</div>
    </div>
  )
}

function Prose({ children }: { children: ReactNode }) {
  return (
    <div className="mt-8 max-w-3xl space-y-7 text-[13px] leading-relaxed [&_h2]:text-base [&_h2]:font-bold [&_h2]:tracking-tight [&_p]:mt-2 [&_p]:text-muted-foreground [&_ul]:mt-2 [&_ul]:list-disc [&_ul]:space-y-1.5 [&_ul]:pl-5 [&_ul]:text-muted-foreground [&_li]:leading-relaxed [&_strong]:font-semibold [&_strong]:text-foreground">
      {children}
    </div>
  )
}

// ── /filters ────────────────────────────────────────────────────────────────

function FiltersView({
  lists,
  loading,
  error,
  onRetry,
}: {
  lists: ListsResponse | null
  loading: boolean
  error: string | null
  onRetry: () => void
}) {
  const grouped = new Map<string, NonNullable<ListsResponse>['lists']>()
  for (const l of lists?.lists ?? []) {
    const key = l.category || 'other'
    const arr = grouped.get(key) ?? []
    arr.push(l)
    grouped.set(key, arr)
  }
  const knownOrder = CATEGORY_ORDER.filter((c) => grouped.has(c))
  const extraCats = Array.from(grouped.keys()).filter((c) => !CATEGORY_ORDER.includes(c)).sort()
  const orderedCats = [...knownOrder, ...extraCats]

  return (
    <>
      <PageHeader
        eyebrow="Filter catalog"
        title="Filter lists"
        intro={
          <>
            Community-maintained lists power NullRoute DNS. They are fetched, normalized, and
            deduplicated daily, then applied per device profile — you choose which ones are active
            in the dashboard.
          </>
        }
      />

      {lists && (
        <div className="mt-6 flex flex-wrap items-center gap-2 text-[11.5px]">
          <Badge tone="primary">{lists.lists.length} lists</Badge>
          <Badge tone="neutral">{formatNumber(lists.total_domains)} list entries</Badge>
          <Badge tone={lists.stale ? 'warning' : 'success'}>
            {lists.stale ? 'Update overdue' : `Refreshed ${relativeDay(lists.updated_at)}`}
          </Badge>
        </div>
      )}

      {error && !lists && (
        <Card className="mt-8 flex flex-col items-start gap-3 p-5">
          <p className="flex items-start gap-2 text-[12.5px] text-destructive">
            <Icon name="alert" size={15} className="mt-0.5 shrink-0" />
            {error}
          </p>
          <Button size="sm" variant="secondary" onClick={onRetry}>
            <Icon name="refresh" size={13} />
            Try again
          </Button>
        </Card>
      )}

      {loading && !lists && (
        <div className="mt-8 space-y-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-24 w-full" />
          ))}
        </div>
      )}

      {lists && lists.lists.length === 0 && (
        <Card className="mt-8 p-5 text-[12.5px] text-muted-foreground">
          No filter lists are available yet. The operator needs to build the list catalog.
        </Card>
      )}

      <div className="mt-9 space-y-10">
        {orderedCats.map((cat) => (
          <section key={cat} aria-labelledby={`cat-${cat}`}>
            <div className="flex items-baseline justify-between gap-3 border-b border-border pb-2">
              <h2 id={`cat-${cat}`} className="text-sm font-bold">
                {categoryLabel(cat)}
              </h2>
              <span className="text-[10.5px] uppercase tracking-wider text-muted-foreground">
                {grouped.get(cat)!.length} list{grouped.get(cat)!.length === 1 ? '' : 's'}
              </span>
            </div>
            <div className="mt-4 grid gap-4 md:grid-cols-2">
              {grouped.get(cat)!.map((l) => (
                <Card key={l.id} className="flex flex-col p-4">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <h3 className="text-[13px] font-bold">{l.name}</h3>
                    <div className="flex flex-wrap gap-1.5">
                      {l.default && <Badge tone="primary">Default</Badge>}
                      {l.audience === 'advanced' && <Badge tone="warning">Advanced</Badge>}
                    </div>
                  </div>
                  <p className="mt-2 text-[12px] leading-relaxed text-muted-foreground">
                    {l.description}
                  </p>
                  {l.warning && (
                    <p className="mt-2.5 flex items-start gap-2 rounded-xs border border-[color-mix(in_oklab,var(--warning)_32%,var(--border))] bg-warning/10 px-2.5 py-2 text-[11px] leading-relaxed text-[var(--warning)]">
                      <Icon name="alert" size={13} className="mt-0.5 shrink-0" />
                      {l.warning}
                    </p>
                  )}
                  <div className="mt-auto flex flex-wrap items-center justify-between gap-2 pt-4 text-[11px] text-muted-foreground">
                    <span className="inline-flex items-center gap-1.5 tabular-nums">
                      <Icon name="database" size={12} />
                      {formatNumber(l.domains)} domains
                      <span aria-hidden="true">·</span>
                      <span className="capitalize">{l.source_type}</span>
                    </span>
                    <a
                      href={l.project_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 font-semibold text-foreground underline decoration-border underline-offset-4 transition-colors hover:text-primary"
                    >
                      Project
                      <Icon name="external" size={11} />
                    </a>
                  </div>
                  {l.license && (
                    <p className="mt-2 text-[10.5px] leading-relaxed text-muted-foreground">{l.license}</p>
                  )}
                </Card>
              ))}
            </div>
          </section>
        ))}
      </div>
    </>
  )
}

// ── /privacy ────────────────────────────────────────────────────────────────

function PrivacyView({ config }: { config: PublicConfig | null }) {
  const retention = config?.query_retention_hours ?? 24
  const deviceLimit = config?.device_limit ?? 3
  return (
    <>
      <PageHeader
        eyebrow="Privacy"
        title="Privacy policy"
        intro={
          <p>
            Plain language, no dark patterns. Last updated December 2026. This page describes what
            this NullRoute DNS deployment stores, why, and how to delete it.
          </p>
        }
      />
      <Prose>
        <section>
          <h2>What we never collect</h2>
          <ul>
            <li>No email address, phone number, or real name. Accounts are anonymous.</li>
            <li>No passwords. Your four-word account key is the only credential.</li>
            <li>No third-party analytics, advertising pixels, trackers, or session recording.</li>
            <li>No third-party fonts, scripts, or images: the interface loads everything from this server.</li>
            <li>No selling, renting, or sharing of data with data brokers.</li>
          </ul>
        </section>
        <section>
          <h2>What the service stores</h2>
          <ul>
            <li>
              <strong>Account record:</strong> an account ID, a keyed hash (HMAC-SHA256) of your
              account key, and timestamps for creation, last sign-in, and last activity. The raw key
              is never stored and cannot be recovered from the hash.
            </li>
            <li>
              <strong>Session:</strong> an opaque session token kept in an HttpOnly, SameSite=Lax
              cookie, stored server-side only as a SHA-256 hash with an expiry (30 days by default).
            </li>
            <li>
              <strong>Device profiles (up to {deviceLimit}):</strong> name, icon, enabled filter
              lists, custom allow/block rules, DNS provider choice, and protection modules.
            </li>
            <li>
              <strong>DNS query history:</strong> for the last {retention} hours, each query stores
              the queried domain, record type, verdict (allowed/blocked), matched list, response
              latency, response code, and timestamp. History is visible only to your account and is
              deleted automatically after the retention window.
            </li>
            <li>
              <strong>Aggregate counters:</strong> a daily total of queries and blocked queries is
              kept for up to 100 days to show anonymous network statistics on the home page. These
              counters contain no domain names, account IDs, device IDs, or IP addresses.
            </li>
            <li>
              <strong>Operational logs:</strong> short-lived request logs for the API (method, path
              with domain names redacted, status, timing) used for troubleshooting and rate
              limiting. DNS query logs are never written to the access log.
            </li>
          </ul>
        </section>
        <section>
          <h2>How queries are resolved</h2>
          <p>
            Allowed queries are forwarded to an upstream recursive resolver. Each device profile
            can choose a DNS provider pool (privacy, security, performance, or filtering); the
            operator of this deployment defines those pools. When a provider has no dedicated
            pool or its pool does not answer, queries fall back to the default upstream pool. If
            you self-host, you choose every resolver; for the strongest privacy, point the pools
            at your own recursive resolver so no third party sees query names. EDNS Client
            Subnet is stripped before forwarding. Encrypted DNS (DNS-over-HTTPS, and DNS-over-TLS
            where enabled) protects the connection between your device and this service.
          </p>
        </section>
        <section>
          <h2>Cookies</h2>
          <p>
            This site sets one cookie: the HttpOnly session cookie used to keep you signed in. It is
            not used for advertising or analytics. Your theme preference is kept in your browser&apos;s
            local storage and never sent to the server. After you sign in, the account key you
            entered is also kept in this browser&apos;s local storage so the dashboard can show setup
            commands and reveal the key in Settings; clear site data when you sign out of a shared
            device.
          </p>
        </section>
        <section>
          <h2>Retention and deletion</h2>
          <ul>
            <li>Query history expires automatically after {retention} hours.</li>
            <li>You can clear one device&apos;s history or all account history at any time in Settings → Danger Zone.</li>
            <li>
              Deleting your account removes the account record, its devices, sessions, settings,
              and query logs immediately. Anonymous daily counters remain because they cannot be
              linked back to you.
            </li>
            <li>
              Accounts that are created but never used (never signed in, no queries, no settings
              changed) are removed after 30 days. Active accounts do not expire.
            </li>
          </ul>
        </section>
        <section>
          <h2>Security</h2>
          <p>
            Account keys are hashed with a server-held secret, session cookies are HttpOnly and
            Secure over HTTPS, sign-in and account creation are rate limited, and the service
            answers with strict browser security headers. No system is perfectly secure; use a
            unique account key and keep it private.
          </p>
        </section>
        <section>
          <h2>Open source client</h2>
          <p>
            The desktop client is open source and runs on your machine. It keeps its configuration
            and account token in owner-only files (mode 0600), talks only to the server you
            configure, and falls back to plain DNS when the encrypted connection is unavailable
            unless you disable that fallback.
          </p>
        </section>
        <section>
          <h2>Contact</h2>
          <p>
            This is a self-hosted or independently operated deployment. For privacy requests, contact
            the operator of this site. If you run your own deployment, replace this paragraph with
            your contact details.
          </p>
        </section>
      </Prose>
    </>
  )
}

// ── /terms ──────────────────────────────────────────────────────────────────

function TermsView() {
  return (
    <>
      <PageHeader
        eyebrow="Legal"
        title="Terms of service"
        intro={
          <p>
            Use this service sensibly. Last updated December 2026. By creating an account or using
            this deployment you agree to the terms below.
          </p>
        }
      />
      <Prose>
        <section>
          <h2>Service description</h2>
          <p>
            NullRoute DNS provides DNS-level filtering using community-maintained filter lists and
            optional custom rules, delivered over encrypted DNS. The service is provided on an
            &ldquo;as is&rdquo; and &ldquo;as available&rdquo; basis, without warranties of any kind, express or
            implied, including availability, accuracy, or fitness for a particular purpose.
          </p>
        </section>
        <section>
          <h2>Acceptable use</h2>
          <ul>
            <li>Do not use the service to break the law or to infringe the rights of others.</li>
            <li>Do not attempt to disrupt, overload, probe, or bypass the rate limits of the service.</li>
            <li>Do not resell or redistribute access to your account key or profile IDs as a service.</li>
            <li>Do not attempt to access accounts, device profiles, or query history that are not yours.</li>
            <li>Keep your account key private; you are responsible for activity performed with it.</li>
          </ul>
          <p>
            Accounts used for abuse may be suspended or removed without notice.
          </p>
        </section>
        <section>
          <h2>Filter lists are third-party content</h2>
          <p>
            Filter lists are created and maintained by independent projects (such as OISD, HaGeZi,
            StevenBlack, Firebog, Anti-AD, and EasyList) under their own licenses. NullRoute DNS does
            not control their contents and is not affiliated with or endorsed by them. A blocked
            domain is a decision made by a list or by a rule you configured, not a statement by the
            service operator.
          </p>
        </section>
        <section>
          <h2>No recovery of account keys</h2>
          <p>
            No email address or password is collected. If you lose your account key, the account
            cannot be recovered. You may create a new account at any time. Unused accounts may be
            removed after 30 days as described in the privacy policy.
          </p>
        </section>
        <section>
          <h2>Availability and changes</h2>
          <p>
            Features, limits, filter lists, and these terms may change over time. The service may be
            unavailable during maintenance or outages. If the encrypted DNS endpoint is down, the
            open-source client falls back to plain DNS so your device stays online, with filtering
            temporarily bypassed.
          </p>
        </section>
        <section>
          <h2>Limitation of liability</h2>
          <p>
            To the fullest extent permitted by law, the operator of this service is not liable for
            any indirect, incidental, special, or consequential damages, or for lost profits, data,
            or goodwill, arising from your use of or inability to use the service. Nothing in these
            terms limits liability that cannot be limited by applicable law.
          </p>
        </section>
        <section>
          <h2>Open-source components</h2>
          <p>
            The client software is provided under the MIT license, and the interface is built with
            open-source libraries. Their licenses remain in effect. Community filter lists remain
            subject to the licenses of their respective projects.
          </p>
        </section>
      </Prose>
    </>
  )
}

// ── Page shell ──────────────────────────────────────────────────────────────

export function PublicPage({
  path,
  config,
  lists,
  inApp,
  onBack,
  onLogin,
  onGetStarted,
  creating,
}: PublicPageProps) {
  const [loaded, setLoaded] = useState<ListsResponse | null>(lists)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function loadLists() {
    setLoading(true)
    setError(null)
    try {
      const res = await api.lists()
      setLoaded(res)
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (lists) {
      setLoaded(lists)
      setLoading(false)
    }
  }, [lists])

  useEffect(() => {
    if (path === 'filters' && !lists) void loadLists()
    // Only when the page opens or the path changes; `lists` comes from the app cache.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path])

  useEffect(() => {
    window.scrollTo(0, 0)
  }, [path])

  return (
    <div className="flex min-h-dvh flex-col bg-background">
      <SiteNav
        inApp={inApp}
        creating={creating}
        onLogin={onLogin}
        onGetStarted={onGetStarted}
        onBackToApp={onBack}
      />
      <main className="flex-1">
        <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6 sm:py-14">
          <div className="mb-6">
            <Link
              to="/"
              className="inline-flex items-center gap-1.5 text-[12px] text-muted-foreground transition-colors hover:text-foreground"
            >
              <Icon name="arrow-left" size={13} />
              {inApp ? 'Back to dashboard' : 'Back to home'}
            </Link>
          </div>
          {path === 'filters' && (
            <FiltersView
              lists={loaded}
              loading={loading}
              error={error}
              onRetry={() => void loadLists()}
            />
          )}
          {path === 'privacy' && <PrivacyView config={config} />}
          {path === 'terms' && <TermsView />}
        </div>
      </main>
      <SiteFooter
        inApp={inApp}
        releaseRepo={config?.release_repo}
        onLogin={onLogin}
        onGetStarted={onGetStarted}
      />
    </div>
  )
}

// Small helper kept for consistent link styling in future pages.
export const publicLinkClass = cn('underline decoration-border underline-offset-4 hover:text-primary')
