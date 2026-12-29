// Formatting helpers and small domain/rule utilities shared by the UI.

export function formatNumber(n: number): string {
  if (!Number.isFinite(n)) return '0'
  return new Intl.NumberFormat('en-US').format(Math.round(n))
}

export function compactNumber(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0'
  if (n >= 1e9) return `${trimZero(n / 1e9)}B`
  if (n >= 1e6) return `${trimZero(n / 1e6)}M`
  if (n >= 1e3) return `${trimZero(n / 1e3)}K`
  return String(Math.round(n))
}

function trimZero(v: number): string {
  return v >= 100 ? String(Math.round(v)) : v.toFixed(1).replace(/\.0$/, '')
}

/** Relative "seen" label from a unix-seconds timestamp. */
export function relativeTime(tsSeconds: number, nowMs: number): string {
  if (!tsSeconds) return '—'
  const diff = Math.max(0, Math.floor(nowMs / 1000) - tsSeconds)
  if (diff < 2) return 'now'
  if (diff < 60) return `${diff}s ago`
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`
  return `${Math.floor(diff / 86400)}d ago`
}

export function formatDateTime(tsSeconds: number): string {
  if (!tsSeconds) return '—'
  return new Date(tsSeconds * 1000).toLocaleString([], {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function formatHour(tsSeconds: number): string {
  return new Date(tsSeconds * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

/** "today", "yesterday", "3 days ago" from an RFC3339 / ISO timestamp. */
export function relativeDay(iso: string): string {
  const t = Date.parse(iso)
  if (!Number.isFinite(t)) return 'recently'
  const days = Math.floor((Date.now() - t) / 86_400_000)
  if (days <= 0) return 'today'
  if (days === 1) return 'yesterday'
  return `${days} days ago`
}

export function percent(part: number, total: number): number {
  if (!total) return 0
  return Math.round((part / total) * 1000) / 10
}

export const DEVICE_ICONS = [
  'desktop',
  'laptop',
  'phone',
  'tablet',
  'tv',
  'console',
  'home',
  'kids',
  'browser',
  'router',
  'secure',
  'other',
] as const

export const ICON_LABELS: Record<string, string> = {
  desktop: 'Desktop',
  laptop: 'Laptop',
  phone: 'Phone',
  tablet: 'Tablet',
  tv: 'TV',
  console: 'Console',
  home: 'Home',
  kids: 'Kids',
  browser: 'Browser',
  router: 'Router',
  secure: 'Secure',
  other: 'Other',
}

export const CATEGORY_LABELS: Record<string, string> = {
  ads: 'Ads & Trackers',
  privacy: 'Privacy',
  malware: 'Malware & Phishing',
  adult: 'Adult content',
  gambling: 'Gambling',
  social: 'Social apps',
  fakenews: 'Fake news',
  annoyance: 'Annoyance',
  cryptomining: 'Crypto mining',
  other: 'Other',
}

export const CATEGORY_ORDER = [
  'ads',
  'privacy',
  'malware',
  'adult',
  'gambling',
  'social',
  'fakenews',
  'annoyance',
  'cryptomining',
  'other',
]

export const MODULE_ORDER = ['adult-content', 'gambling', 'social-apps']

export function categoryLabel(cat: string): string {
  return CATEGORY_LABELS[cat] ?? cat
}

/**
 * Normalize a user-typed domain for a site exception. Accepts URLs, wildcards
 * ("*.example.com"), and mixed case; returns null when it cannot be a domain.
 */
export function normalizeDomainInput(input: string): string | null {
  let d = input.trim().toLowerCase()
  d = d.replace(/^[a-z][a-z0-9+.-]*:\/\//, '')
  d = d.split(/[/?#]/)[0] ?? ''
  d = d.replace(/^(\*\.|\.)+/, '').replace(/\.+$/, '')
  if (!d || d.length > 253 || !d.includes('.')) return null
  const labels = d.split('.')
  if (labels.some((l) => !/^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/.test(l))) return null
  const tld = labels[labels.length - 1] ?? ''
  if (!/[a-z]/.test(tld)) return null
  return d
}

const ALLOW_RULE_RE = /^@@\|\|([a-z0-9._-]+)\^$/i

/** List the domains that have `@@||domain^` allow rules. */
export function allowDomainsFromRules(rules: string): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const raw of rules.split(/\r?\n/)) {
    const m = ALLOW_RULE_RE.exec(raw.trim())
    if (m) {
      const d = m[1].toLowerCase()
      if (!seen.has(d)) {
        seen.add(d)
        out.push(d)
      }
    }
  }
  return out
}

/** Remove every allow rule for one domain, leaving all other lines untouched. */
export function removeAllowRule(rules: string, domain: string): string {
  const target = domain.toLowerCase()
  return rules
    .split(/\r?\n/)
    .filter((line) => {
      const m = ALLOW_RULE_RE.exec(line.trim())
      return !(m && m[1].toLowerCase() === target)
    })
    .join('\n')
}

/** Count effective custom rules (non-empty lines that are not comments). */
export function countRules(rules: string): number {
  return rules
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => l !== '' && !l.startsWith('#') && !l.startsWith('!')).length
}

export function actionTone(action: string): 'destructive' | 'success' | 'warning' | 'neutral' {
  switch (action) {
    case 'blocked':
      return 'destructive'
    case 'allowed':
      return 'success'
    case 'mixed':
      return 'warning'
    default:
      return 'neutral'
  }
}

export function actionLabel(action: string): string {
  switch (action) {
    case 'blocked':
      return 'Blocked'
    case 'allowed':
      return 'Allowed'
    case 'mixed':
      return 'Mixed'
    default:
      return 'No data'
  }
}
