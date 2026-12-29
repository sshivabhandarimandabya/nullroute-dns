// Lower half of the landing page: setup tabs, FAQ accordion, about cards, CTA.
import { useState } from 'react'
import type { PublicConfig } from '../types'
import { cn } from '../lib'
import { Badge, Button, Card, CopyButton } from './ui'
import { Icon, type IconName } from './Icon'

// ── Setup guide ─────────────────────────────────────────────────────────────

interface Step {
  text: string
  code?: string
}

interface PlatformGuide {
  id: string
  label: string
  icon: IconName
  steps: Step[]
  note?: string
}

function buildGuides(config: PublicConfig | null): {
  guides: PlatformGuide[]
  dohUrl: string
  dotHost: string
  dotEnabled: boolean
  dohBase: string
} {
  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  const dohBase = config?.doh_url_base ?? `${origin}/dns-query`
  const dohUrl = `${dohBase}/<profile-id>`
  const installSh = config?.install_sh_url ?? `${origin}/install.sh`
  const installPs1 = config?.install_ps1_url ?? `${origin}/install.ps1`
  const dotEnabled = config?.dot_enabled ?? false
  const dotSuffix = config?.dot_hostname_suffix ?? 'dns.nullroute.example'
  const dotHost = `<profile-id>.${dotSuffix}`
  const curlCmd = `curl -sSfL ${installSh} | sh -s -- <profile-id> <account-key>`
  const psCmd = `& ([scriptblock]::Create((irm ${installPs1}))) -ProfileId <profile-id> -AccountToken <account-key>`

  const guides: PlatformGuide[] = [
    {
      id: 'ios',
      label: 'iOS / iPadOS',
      icon: 'apple',
      steps: [
        { text: 'Create an account, then open Connect Device in your dashboard.' },
        {
          text: 'Download the Apple configuration profile for this device profile and open the .mobileconfig file.',
        },
        {
          text: 'Install it under Settings → General → VPN & Device Management and enter your passcode.',
        },
        {
          text: 'Turn on the installed DNS settings. Every app on this device now resolves through NullRoute DNS over HTTPS.',
        },
      ],
      note: 'Requires iOS or iPadOS 14 or later. Each profile is tied to one device profile.',
    },
    {
      id: 'android',
      label: 'Android',
      icon: 'android',
      steps: dotEnabled
        ? [
            { text: 'Open Settings → Network & internet → Private DNS.' },
            {
              text: 'Choose “Private DNS provider hostname” and enter your device’s DoT hostname:',
              code: dotHost,
            },
            { text: 'Save. Android sends DNS-over-TLS queries for every app on the device.' },
            { text: 'Watch Recent Queries in your dashboard to confirm queries are arriving.' },
          ]
        : [
            {
              text: 'Android’s built-in Private DNS speaks DNS-over-TLS, and DoT is not enabled on this server.',
            },
            {
              text: 'For browsers, use the Chrome or Firefox tab and paste the DoH URL shown here. It covers everything that browser loads.',
            },
            {
              text: 'To filter every app, install a DNS-over-HTTPS client and enter the DoH URL shown here.',
            },
            { text: 'Watch Recent Queries in your dashboard to confirm queries are arriving.' },
          ],
      note: dotEnabled
        ? 'Private DNS uses DNS-over-TLS. Browsers can still use the DoH URL directly.'
        : 'The server operator can enable DoT on the DNS hostname; browsers and DoH client apps work today.',
    },
    {
      id: 'chrome',
      label: 'Chrome',
      icon: 'chrome',
      steps: [
        { text: 'Open Chrome → Settings → Privacy and security → Security.' },
        { text: 'Turn on “Use secure DNS”.' },
        { text: 'Choose “With…” and select “Custom”, then paste the DoH URL shown here.' },
        { text: 'This browser only. Other browsers and apps keep their current DNS.' },
      ],
      note: 'Works in desktop Chrome and ChromeOS.',
    },
    {
      id: 'firefox',
      label: 'Firefox',
      icon: 'flame',
      steps: [
        { text: 'Open Firefox → Settings → Privacy & Security.' },
        { text: 'Find “DNS over HTTPS” and choose “Max Protection”.' },
        { text: 'Select “Custom” and paste the DoH URL shown here.' },
        { text: 'This browser only. Other browsers and apps keep their current DNS.' },
      ],
      note: 'Firefox sends DoH directly for every request made in this browser.',
    },
    {
      id: 'macos',
      label: 'macOS',
      icon: 'laptop',
      steps: [
        { text: 'Open Terminal.' },
        {
          text: 'Install the open-source client. It runs a local proxy on 127.0.0.1 and points system DNS at it:',
          code: curlCmd,
        },
        {
          text: 'Enter your administrator password if prompted. The client applies list and rule changes in real time and flushes the local cache when they change.',
        },
        { text: 'Confirm the service is active and DNS is filtered:', code: 'nullroutedns status' },
      ],
      note: 'Prefer no client? Use Connect Device → Apple profile in the dashboard to install a DoH configuration profile instead.',
    },
    {
      id: 'linux',
      label: 'Linux',
      icon: 'terminal',
      steps: [
        { text: 'Open a terminal.' },
        { text: 'Run the installer (amd64, arm64, and armv7 are supported):', code: curlCmd },
        {
          text: 'The client installs a service, points system DNS at the local proxy, and verifies it answers.',
        },
        {
          text: 'Check status or remove it later:',
          code: 'nullroutedns status   # or: sudo nullroutedns uninstall',
        },
      ],
      note: 'The client also builds for FreeBSD from source.',
    },
    {
      id: 'windows',
      label: 'Windows',
      icon: 'windows',
      steps: [
        { text: 'Open PowerShell as Administrator.' },
        { text: 'Install the client and its Windows service:', code: psCmd },
        {
          text: 'The installer points system DNS at the local proxy. Confirm the service is active:',
          code: '& "$env:ProgramFiles\\NullRouteDNS\\nullroutedns.exe" status',
        },
        { text: 'Windows 10 or later is required.' },
      ],
      note: 'The client covers every app on the PC, not just the browser.',
    },
    {
      id: 'router',
      label: 'Router',
      icon: 'router',
      steps: [
        {
          text: 'Open your router’s admin page and look for DNS-over-HTTPS or DNS-over-TLS settings. Not every router supports them.',
        },
        { text: 'If your router accepts a full DoH URL per client, enter the DoH URL shown here.' },
        dotEnabled
          ? { text: 'Or set the DoT hostname to the hostname shown here.', code: dotHost }
          : { text: 'DoT is not enabled on this server, so use DoH if your router supports it.' },
        { text: 'Save and apply. Every device on this network is now filtered.' },
      ],
      note: 'If your router only speaks plain DNS, run the client on an always-on device on your network instead.',
    },
  ]
  return { guides, dohUrl, dotHost, dotEnabled, dohBase }
}

function CodeBlock({ code }: { code: string }) {
  return (
    <div className="relative mt-2 overflow-hidden rounded-xs border border-border bg-surface">
      <pre className="scrollbar-thin overflow-x-auto px-3 py-2.5 pr-11 text-[11.5px] leading-relaxed text-foreground">
        <code>{code}</code>
      </pre>
      <div className="absolute right-1.5 top-1.5">
        <CopyButton text={code} iconOnly ariaLabel="Copy command" />
      </div>
    </div>
  )
}

export function SetupSection({
  config,
  creating,
  onGetStarted,
}: {
  config: PublicConfig | null
  creating: boolean
  onGetStarted: () => void
}) {
  const { guides, dohUrl, dotHost, dotEnabled } = buildGuides(config)
  const [active, setActive] = useState('ios')
  const guide = guides.find((g) => g.id === active) ?? guides[0]

  return (
    <section id="setup" className="scroll-mt-20 border-t border-border bg-surface/30">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="max-w-2xl">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">Setup</p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            Four minutes, any device
          </h2>
          <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
            Generate an account key, then point your device&apos;s DNS at NullRoute DNS. No app
            store, no profile to trust, no hardware.
          </p>
        </div>

        <div
          role="tablist"
          aria-label="Choose your platform"
          className="no-scrollbar mt-7 flex gap-1.5 overflow-x-auto pb-1"
        >
          {guides.map((g) => (
            <button
              key={g.id}
              type="button"
              role="tab"
              id={`setup-tab-${g.id}`}
              aria-selected={active === g.id}
              aria-controls={`setup-panel-${g.id}`}
              onClick={() => setActive(g.id)}
              className={cn(
                'inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xs border px-3 text-[12px] font-semibold transition-colors',
                active === g.id
                  ? 'border-primary bg-primary text-primary-foreground'
                  : 'border-border bg-card text-muted-foreground hover:bg-surface hover:text-foreground',
              )}
            >
              <Icon name={g.icon} size={14} />
              {g.label}
            </button>
          ))}
        </div>

        <Card
          role="tabpanel"
          id={`setup-panel-${guide.id}`}
          aria-labelledby={`setup-tab-${guide.id}`}
          className="mt-3 p-5 sm:p-6"
        >
          <div className="grid gap-7 lg:grid-cols-[1.15fr_0.85fr]">
            <div>
              <h3 className="flex items-center gap-2 text-sm font-bold">
                <Icon name={guide.icon} size={16} className="text-primary" />
                {guide.label}
              </h3>
              <ol className="mt-4 space-y-4">
                {guide.steps.map((step, i) => (
                  <li key={i} className="flex gap-3">
                    <span
                      aria-hidden="true"
                      className="mt-0.5 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-xs border border-border bg-surface text-[10px] font-bold text-muted-foreground"
                    >
                      {i + 1}
                    </span>
                    <div className="min-w-0 flex-1 text-[12.5px] leading-relaxed text-foreground/90">
                      {step.text}
                      {step.code && <CodeBlock code={step.code} />}
                    </div>
                  </li>
                ))}
              </ol>
              {guide.note && (
                <p className="mt-4 flex items-start gap-2 rounded-xs border border-border bg-surface px-3 py-2.5 text-[11.5px] leading-relaxed text-muted-foreground">
                  <Icon name="info" size={14} className="mt-0.5 shrink-0 text-primary" />
                  {guide.note}
                </p>
              )}
            </div>

            <aside className="h-fit rounded-xs border border-border bg-surface p-4">
              <h3 className="text-[11px] font-bold uppercase tracking-widest text-muted-foreground">
                Connection details
              </h3>
              <div className="mt-3 space-y-3">
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11px] font-semibold text-muted-foreground">
                      DNS-over-HTTPS URL
                    </span>
                    <CopyButton text={dohUrl} iconOnly ariaLabel="Copy DoH URL template" />
                  </div>
                  <code className="mt-1.5 block break-all rounded-xs border border-border bg-card px-2.5 py-2 text-[11.5px] leading-relaxed">
                    {dohUrl}
                  </code>
                </div>
                {dotEnabled ? (
                  <div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11px] font-semibold text-muted-foreground">
                        DNS-over-TLS hostname
                      </span>
                      <CopyButton text={dotHost} iconOnly ariaLabel="Copy DoT hostname template" />
                    </div>
                    <code className="mt-1.5 block break-all rounded-xs border border-border bg-card px-2.5 py-2 text-[11.5px] leading-relaxed">
                      {dotHost}
                    </code>
                  </div>
                ) : (
                  <p className="flex items-start gap-2 text-[11px] leading-relaxed text-muted-foreground">
                    <Icon name="info" size={13} className="mt-0.5 shrink-0" />
                    DNS-over-TLS is not enabled on this server. Use the DoH URL above.
                  </p>
                )}
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  Replace <code className="text-foreground">&lt;profile-id&gt;</code> with the
                  profile ID shown in your dashboard. The client installer also needs your account
                  key.
                </p>
              </div>
            </aside>
          </div>
        </Card>

        <div className="mt-8 flex flex-col items-center gap-2 text-center">
          <Button size="lg" onClick={onGetStarted} loading={creating}>
            Get Started
            <Icon name="arrow-right" size={15} />
          </Button>
          <p className="text-[11px] text-muted-foreground">
            Free. No email, no card. Three device profiles included.
          </p>
        </div>
      </div>
    </section>
  )
}

// ── FAQ ─────────────────────────────────────────────────────────────────────

function faqItems(config: PublicConfig | null): { q: string; a: string }[] {
  const dotEnabled = config?.dot_enabled ?? false
  const suffix = config?.dot_hostname_suffix ?? 'dns.nullroute.example'
  const retention = config?.query_retention_hours ?? 24
  const deviceLimit = config?.device_limit ?? 3
  return [
    {
      q: 'What is DNS-level ad blocking?',
      a: 'Every app asks DNS where a domain lives before it connects. NullRoute DNS answers that question for your devices and refuses to answer when the domain belongs to an ad, tracker, or malware list.',
    },
    {
      q: 'Do I need to install anything?',
      a: 'No for phones, browsers, and routers: point them at the encrypted DNS endpoint. For macOS, Linux, and Windows you can optionally install the open-source client, which runs a local proxy on 127.0.0.1 and forwards every query over DNS-over-HTTPS.',
    },
    {
      q: 'Which devices are supported?',
      a: 'iOS and iPadOS (configuration profile), Android (browser DoH, a DoH client app, or Private DNS when DoT is enabled), Chrome and Firefox, macOS, Linux, Windows 10 or later, and routers that support encrypted DNS. The client also builds for FreeBSD from source.',
    },
    {
      q: 'Do you support Android Private DNS?',
      a: dotEnabled
        ? `Yes. Android Private DNS uses DNS-over-TLS, so enter your profile hostname (profile-id.${suffix}) as the Private DNS provider hostname.`
        : `Android Private DNS uses DNS-over-TLS, not DoH, and DoT is not enabled on this server. On Android, use the DoH URL in Chrome or Firefox, or a DNS-over-HTTPS client app, to cover every app.`,
    },
    {
      q: 'Does DNS blocking slow down my internet?',
      a: 'No. Filtering happens during the DNS lookup, before a connection is made. Answers are cached by your device and by the open-source client, so most lookups add no measurable delay.',
    },
    {
      q: 'Can I use one account on multiple devices?',
      a: `Yes. Every account includes up to ${deviceLimit} device profiles. Each profile has its own filter lists, custom rules, and query history, and you can switch between them in the dashboard.`,
    },
    {
      q: 'Can I use NullRoute DNS with a VPN?',
      a: 'Usually yes. Encrypted DNS (DoH or DoT) runs alongside most VPN apps. If your VPN forces its own DNS servers, set a custom DoH/DoT resolver in the VPN or use the open-source client so your device is filtered before traffic reaches the VPN.',
    },
    {
      q: 'Can I block ads on my whole network with a router?',
      a: 'Yes, if your router supports DNS-over-HTTPS or DNS-over-TLS. Enter your profile’s DoH URL or DoT hostname in the router’s encrypted DNS settings and every device on the network is covered.',
    },
    {
      q: 'How is this different from a browser extension?',
      a: 'A browser extension only sees traffic inside that browser. DNS blocking covers every app and device, but it works on whole domains and cannot hide individual page elements. Use both together for the best coverage.',
    },
    {
      q: 'What can DNS blocking not block?',
      a: 'Ads served from the same domain as the content (some social feeds and search ads), cosmetic elements such as page banners, and rules that depend on a URL path. DNS blocking decides per domain, not per element.',
    },
    {
      q: 'Which filter lists are included?',
      a: 'Two curated lists are enabled by default, with more than a dozen more from OISD, HaGeZi, StevenBlack, Firebog, Anti-AD, and EasyList available per device. Lists are community-maintained and refreshed daily.',
    },
    {
      q: 'Can I use NullRoute DNS to block adult content for my kids?',
      a: 'Yes. Turn on the Adult content extra protection, or choose the Family preset for safer defaults. Social apps and Gambling can be toggled per device as well.',
    },
    {
      q: 'What if a site breaks?',
      a: 'Add the domain to Site Exceptions in the dashboard (or write an allow rule such as @@||example.com^). The most specific rule wins, and allow rules override filter lists for that domain and its subdomains.',
    },
    {
      q: 'Do you use passwords or email accounts?',
      a: 'No. When you create an account we generate a four-word account key. It is the only credential. The server stores a keyed hash of the key, never the key itself.',
    },
    {
      q: 'How strong is the account key?',
      a: 'Each key is four words drawn from a 2,048-word list, roughly 44 bits of entropy, and sign-in attempts are rate limited. Treat it like a password: anyone who has it can control your devices and view your recent queries.',
    },
    {
      q: `Is browsing data stored?`,
      a: `Query history (domain, type, verdict, matched list, latency, time) is kept for the last ${retention} hours so you can inspect and manage it, then deleted automatically. It is visible only to your account. Daily aggregate counts with no domains or identifiers power the public network stats.`,
    },
    {
      q: 'Can I back up my settings?',
      a: 'Yes. Open Settings → Backup in the dashboard to export a device configuration as JSON and import it into any device profile later. Backups never include your account key or query history.',
    },
    {
      q: 'Can I delete my DNS history or my whole account?',
      a: 'Yes. Settings → Danger Zone clears one device’s history or all history for the account instantly. Deleting your account removes its devices, sessions, settings, and logs. Aggregate daily counts contain no account identifiers.',
    },
    {
      q: 'Do unused accounts expire?',
      a: 'Accounts that were created but never used (never signed in, no queries, no settings changed) are removed after 30 days. Active accounts never expire.',
    },
    {
      q: 'What happens if NullRoute DNS is down?',
      a: 'The open-source client falls back to plain DNS so your device stays online, with filtering bypassed until the encrypted connection returns. Set NULLROUTE_NO_PLAINTEXT_FALLBACK=1 in the service environment to disable that fallback.',
    },
    {
      q: 'What if I lose my account key?',
      a: 'There is no email recovery, because no email address is collected. Without the key you cannot sign in to that account; create a new account instead. Save the downloadable key file somewhere safe.',
    },
  ]
}

export function FaqSection({ config }: { config: PublicConfig | null }) {
  const items = faqItems(config)
  const [open, setOpen] = useState<number | null>(0)
  return (
    <section id="faq" className="scroll-mt-20 border-t border-border">
      <div className="mx-auto max-w-3xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="text-center">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">FAQ</p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            Questions, answered
          </h2>
        </div>
        <div className="mt-8 divide-y divide-border rounded-xs border border-border bg-card">
          {items.map((item, i) => {
            const isOpen = open === i
            return (
              <div key={item.q}>
                <h3>
                  <button
                    type="button"
                    id={`faq-button-${i}`}
                    aria-expanded={isOpen}
                    aria-controls={`faq-panel-${i}`}
                    onClick={() => setOpen(isOpen ? null : i)}
                    className="flex w-full items-center justify-between gap-4 px-4 py-3.5 text-left text-[13px] font-semibold transition-colors hover:bg-surface sm:px-5"
                  >
                    <span>{item.q}</span>
                    <Icon
                      name="chevron-down"
                      size={16}
                      className={cn(
                        'shrink-0 text-muted-foreground transition-transform duration-200',
                        isOpen && 'rotate-180',
                      )}
                    />
                  </button>
                </h3>
                {isOpen && (
                  <div
                    id={`faq-panel-${i}`}
                    role="region"
                    aria-labelledby={`faq-button-${i}`}
                    className="animate-fade-up px-4 pb-4 text-[12.5px] leading-relaxed text-muted-foreground sm:px-5"
                  >
                    {item.a}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      </div>
    </section>
  )
}

// ── About + final CTA ───────────────────────────────────────────────────────

export function AboutSection({ releaseRepo, retentionHours = 24 }: { releaseRepo?: string; retentionHours?: number }) {
  const repo = releaseRepo && releaseRepo.trim() ? releaseRepo.trim() : 'your-org/nullroutedns'
  const cards: { icon: IconName; title: string; body: string }[] = [
    {
      icon: 'sparkles',
      title: 'Why this exists',
      body: 'Browser extensions cover desktop browsers. Phones, smart TVs, consoles, and work machines usually cannot install them. DNS-level filtering uses open, community-maintained lists and applies them to every device, without extra hardware or a subscription.',
    },
    {
      icon: 'shield',
      title: 'What this is not',
      body: 'NullRoute DNS is not affiliated with, endorsed by, or connected to any browser extension, content blocker, or filter-list project. Lists belong to their maintainers. The open-source client is available under the MIT license for anyone to audit.',
    },
    {
      icon: 'zap',
      title: 'What free means here',
      body: 'Free means three device profiles, custom allow and block rules, and the last 24 hours of query history at no cost. There are no ads, no upsells, no analytics scripts, and no data brokers.',
    },
    {
      icon: 'lock',
      title: 'Privacy by architecture',
      body: `Query history lives in the service database for ${retentionHours} hours and is visible only to your account. The server stores a keyed hash of your account key. No third-party scripts, fonts, or trackers load in this interface; the only cookie is an HttpOnly session cookie.`,
    },
  ]
  return (
    <section id="about" className="scroll-mt-20 border-t border-border bg-surface/30">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="max-w-2xl">
          <p className="text-[11px] font-bold uppercase tracking-widest text-primary">
            An independent project
          </p>
          <h2 className="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">
            Built to be private, simple, and yours
          </h2>
        </div>
        <div className="mt-8 grid gap-4 sm:grid-cols-2">
          {cards.map((c) => (
            <Card key={c.title} className="p-5">
              <div className="flex h-8 w-8 items-center justify-center rounded-xs border border-border bg-surface text-primary">
                <Icon name={c.icon} size={16} />
              </div>
              <h3 className="mt-3 text-sm font-bold">{c.title}</h3>
              <p className="mt-2 text-[12.5px] leading-relaxed text-muted-foreground">{c.body}</p>
            </Card>
          ))}
        </div>
        <div className="mt-6 flex flex-wrap items-center gap-3 rounded-xs border border-border bg-card px-4 py-3.5 text-[12px] text-muted-foreground">
          <Icon name="code" size={15} className="text-primary" />
          <span>
            Open-source client and server. Read the code, self-host it, or run it on your own
            domain.
          </span>
          <a
            href={`https://github.com/${repo}`}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 font-semibold text-foreground underline decoration-border underline-offset-4 transition-colors hover:text-primary"
          >
            View on GitHub
            <Icon name="external" size={12} />
          </a>
        </div>
      </div>
    </section>
  )
}

export function FinalCta({
  creating,
  onGetStarted,
  onLogin,
}: {
  creating: boolean
  onGetStarted: () => void
  onLogin: () => void
}) {
  return (
    <section className="border-t border-border">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <div className="relative overflow-hidden rounded-xs border border-border bg-card px-6 py-12 text-center sm:px-10 sm:py-16">
          <div aria-hidden="true" className="bg-grid mask-fade-center pointer-events-none absolute inset-0 opacity-70" />
          <div className="relative">
            <Badge tone="primary" className="mb-4">
              Free forever
            </Badge>
            <h2 className="text-2xl font-extrabold tracking-tight sm:text-4xl">
              Ready to block ads everywhere?
            </h2>
            <p className="mx-auto mt-3 max-w-xl text-sm leading-relaxed text-muted-foreground">
              One key. Every device you own. No email, no card, no query limits.
            </p>
            <div className="mt-7 flex flex-col items-center justify-center gap-2 sm:flex-row">
              <Button size="lg" onClick={onGetStarted} loading={creating}>
                Get Started
                <Icon name="arrow-right" size={15} />
              </Button>
              <Button size="lg" variant="ghost" onClick={onLogin}>
                Already have a key?
                <Icon name="arrow-right" size={15} />
              </Button>
            </div>
          </div>
        </div>
      </div>
    </section>
  )
}
