// Small shared helpers: class names, localStorage session persistence, account
// key formatting, clipboard, and file downloads.

export type ClassValue = string | number | false | null | undefined

export function cn(...parts: ClassValue[]): string {
  return parts.filter(Boolean).join(' ')
}

export const LS = {
  account: 'nullroute_account',
  profile: 'nullroute_profile',
  primary: 'nullroute_primary_device',
  token: 'nullroute_display_token',
  setupSeen: 'nullroute_setup_seen',
  deviceCount: 'nullroute_device_count',
  theme: 'nullroute-theme',
} as const

export const SS_PENDING = 'nullroute_pending_create'

export interface PendingCreate {
  account_id: string
  device_id: string
  profile_id: string
  token: string
  created_at: number
}

export function readLS(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

export function writeLS(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    /* storage may be unavailable (private mode); the app still works in memory */
  }
}

export function removeLS(key: string): void {
  try {
    window.localStorage.removeItem(key)
  } catch {
    /* ignore */
  }
}

export function readPending(): PendingCreate | null {
  try {
    const raw = window.sessionStorage.getItem(SS_PENDING)
    if (!raw) return null
    const p = JSON.parse(raw) as Partial<PendingCreate>
    if (p && typeof p.account_id === 'string' && typeof p.device_id === 'string' && typeof p.token === 'string') {
      return {
        account_id: p.account_id,
        device_id: p.device_id,
        profile_id: typeof p.profile_id === 'string' ? p.profile_id : p.device_id,
        token: p.token,
        created_at: typeof p.created_at === 'number' ? p.created_at : 0,
      }
    }
  } catch {
    /* corrupt or unavailable storage */
  }
  return null
}

export function savePending(p: PendingCreate): void {
  try {
    window.sessionStorage.setItem(SS_PENDING, JSON.stringify(p))
  } catch {
    /* ignore */
  }
}

export function clearPending(): void {
  try {
    window.sessionStorage.removeItem(SS_PENDING)
  } catch {
    /* ignore */
  }
}

/** Canonical key: 16 digits for legacy numeric keys, otherwise four lowercase words joined by "-". */
export function normalizeRawKey(input: string): string {
  const t = input.trim().toLowerCase()
  if (/^[0-9\s-]+$/.test(t)) {
    const digits = t.replace(/\D/g, '')
    if (digits.length === 16) return digits
  }
  const parts = t
    .split(/[\s\-–—_,]+/)
    .map((p) => p.replace(/[^a-z0-9]/g, ''))
    .filter(Boolean)
  return parts.join('-')
}

/** Display form: words joined with " - ", or 16 digits grouped 4-4-4-4. */
export function formatDisplayToken(input: string): string {
  const norm = normalizeRawKey(input)
  if (/^\d{16}$/.test(norm)) return norm.match(/.{4}/g)!.join(' - ')
  const parts = norm.split('-')
  if (parts.length === 4) return parts.join(' - ')
  return input.trim()
}

/** Rebuild a key accepted by the API / CLI from its display form. */
export function cliKeyFromDisplay(display: string): string {
  return normalizeRawKey(display)
}

/**
 * Turn the four login/confirm boxes into a canonical key, or null when any box
 * is empty or contains characters that cannot appear in a key.
 */
export function keyCandidateFromWords(words: string[]): string | null {
  const parts = words.map((w) => w.trim().toLowerCase())
  if (parts.length !== 4) return null
  if (parts.some((p) => !/^[a-z0-9]+$/.test(p))) return null
  if (parts.every((p) => /^\d{4}$/.test(p))) return parts.join('')
  return parts.join('-')
}

export function saveSession(accountId: string, profileId: string, primaryId: string, rawToken: string): void {
  writeLS(LS.account, accountId)
  writeLS(LS.profile, profileId)
  writeLS(LS.primary, primaryId || profileId)
  writeLS(LS.token, formatDisplayToken(rawToken))
}

export function clearSession(): void {
  removeLS(LS.account)
  removeLS(LS.profile)
  removeLS(LS.primary)
  removeLS(LS.token)
  removeLS(LS.setupSeen)
  removeLS(LS.deviceCount)
}

export function storedAccountId(): string | null {
  return readLS(LS.account)
}

export function storedProfileId(): string | null {
  return readLS(LS.profile)
}

export function setStoredProfile(id: string): void {
  writeLS(LS.profile, id)
}

export function storedToken(): string {
  return readLS(LS.token) ?? ''
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    /* fall back below */
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.top = '-1000px'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export function downloadFile(filename: string, content: string, mime = 'text/plain;charset=utf-8'): void {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1500)
}
