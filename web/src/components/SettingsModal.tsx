// Settings modal: account overview, DNS provider, appearance, backup, danger.
import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { Device, DNSProvider, ListsResponse, PolicyResponse, PublicConfig } from '../types'
import { api, errorMessage } from '../api'
import { cn, downloadFile, formatDisplayToken } from '../lib'
import { formatDateTime, ICON_LABELS, MODULE_ORDER, relativeTime } from '../format'
import { useTheme, type ThemeMode } from '../theme'
import { useToast } from '../toast'
import { Badge, Button, ConfirmDialog, CopyButton, Modal, Skeleton } from './ui'
import { DeviceIcon, Icon, type IconName } from './Icon'

type SettingsTab = 'overview' | 'connection' | 'appearance' | 'backup' | 'danger'
type ConfirmKind = 'device-history' | 'all-history' | 'delete-account' | null

const TABS: { id: SettingsTab; label: string; icon: IconName }[] = [
  { id: 'overview', label: 'Overview', icon: 'user' },
  { id: 'connection', label: 'Connection', icon: 'globe' },
  { id: 'appearance', label: 'Appearance', icon: 'sun' },
  { id: 'backup', label: 'Backup', icon: 'database' },
  { id: 'danger', label: 'Danger zone', icon: 'alert' },
]

const THEME_OPTIONS: { id: ThemeMode; label: string; icon: IconName; hint: string }[] = [
  { id: 'light', label: 'Light', icon: 'sun', hint: 'Bright surfaces' },
  { id: 'dark', label: 'Dark', icon: 'moon', hint: 'Low-light surfaces' },
  { id: 'system', label: 'System', icon: 'desktop', hint: 'Match your OS' },
]

const BACKUP_FORMAT = 'nullroute-profile-backup'
const VALID_PRESETS = new Set(['standard', 'family', 'strict', 'custom'])

interface BackupDevice {
  name?: unknown
  icon?: unknown
  lists?: unknown
  custom_rules?: unknown
  dns_provider?: unknown
  preset_id?: unknown
  policy_modules?: unknown
}

interface BackupPreview {
  fileName: string
  device: BackupDevice
}

function parseBackup(text: string): { device: BackupDevice } | { error: string } {
  let raw: unknown
  try {
    raw = JSON.parse(text)
  } catch {
    return { error: 'That file is not valid JSON.' }
  }
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return { error: 'That file is not a NullRoute DNS backup.' }
  }
  const obj = raw as Record<string, unknown>
  if (obj.format !== BACKUP_FORMAT) {
    return { error: 'Unrecognized backup format. Expected a NullRoute DNS profile backup.' }
  }
  if (obj.version !== 1) {
    return { error: `Unsupported backup version: ${String(obj.version)}.` }
  }
  const d = obj.device
  if (!d || typeof d !== 'object' || Array.isArray(d)) {
    return { error: 'The backup does not contain device settings.' }
  }
  const dev = d as BackupDevice
  if (dev.lists !== undefined && (!Array.isArray(dev.lists) || dev.lists.some((x) => typeof x !== 'string'))) {
    return { error: 'The backup “lists” field is invalid.' }
  }
  if (dev.custom_rules !== undefined && typeof dev.custom_rules !== 'string') {
    return { error: 'The backup “custom_rules” field is invalid.' }
  }
  if (
    dev.policy_modules !== undefined &&
    (typeof dev.policy_modules !== 'object' || dev.policy_modules === null || Array.isArray(dev.policy_modules))
  ) {
    return { error: 'The backup “policy_modules” field is invalid.' }
  }
  return { device: dev }
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5 border-b border-border py-3 last:border-0 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
      <span className="shrink-0 text-[11px] font-bold uppercase tracking-wider text-muted-foreground">
        {label}
      </span>
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-[12.5px] sm:justify-end">
        {children}
      </div>
    </div>
  )
}

function SectionTitle({ children, hint }: { children: ReactNode; hint?: ReactNode }) {
  return (
    <div className="mb-2">
      <h3 className="text-[13px] font-bold">{children}</h3>
      {hint && <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">{hint}</p>}
    </div>
  )
}

// providerPoolBadge tells the user where a provider's allowed queries go right
// now: a dedicated pool, the default pool, or the default pool while a failed
// dedicated pool cools down.
function providerPoolBadge(p: DNSProvider): { label: string; tone: 'neutral' | 'success' | 'warning' } {
  if (p.pool === 'dedicated') return { label: 'Dedicated pool', tone: 'success' }
  if (p.pool === 'fallback') return { label: 'Temporarily using default pool', tone: 'warning' }
  if (p.id === 'automatic') return { label: 'Default pool', tone: 'neutral' }
  return { label: 'Using default pool', tone: 'neutral' }
}

export interface SettingsModalProps {
  open: boolean
  onClose: () => void
  accountId: string
  token: string
  activeDevice: Device
  devices: Device[]
  policy: PolicyResponse | null
  lists: ListsResponse | null
  config: PublicConfig | null
  onDeviceUpdated: (d: Device) => void
  onDataChanged: () => void
  onAccountDeleted: () => void
  onLogout: () => void
}

export function SettingsModal({
  open,
  onClose,
  accountId,
  token,
  activeDevice,
  devices,
  policy,
  lists,
  config,
  onDeviceUpdated,
  onDataChanged,
  onAccountDeleted,
  onLogout,
}: SettingsModalProps) {
  const toast = useToast()
  const { mode, setMode } = useTheme()

  const [tab, setTab] = useState<SettingsTab>('overview')
  const [showKey, setShowKey] = useState(false)

  const [provider, setProvider] = useState(activeDevice.dns_provider)
  const [savingProvider, setSavingProvider] = useState(false)
  // Pool state and active resolvers can change while the app stays open, so
  // refresh the policy config each time the dialog opens.
  const [liveProviders, setLiveProviders] = useState<DNSProvider[] | null>(null)

  const fileInputRef = useRef<HTMLInputElement>(null)
  const [backupPreview, setBackupPreview] = useState<BackupPreview | null>(null)
  const [backupError, setBackupError] = useState<string | null>(null)
  const [backupBusy, setBackupBusy] = useState(false)

  const [deleteInput, setDeleteInput] = useState('')
  const [confirm, setConfirm] = useState<ConfirmKind>(null)
  const [confirmBusy, setConfirmBusy] = useState(false)

  useEffect(() => {
    if (open) {
      setTab('overview')
      setShowKey(false)
      setDeleteInput('')
      setConfirm(null)
      setBackupPreview(null)
      setBackupError(null)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    let alive = true
    void api
      .policy()
      .then((p) => {
        if (alive) setLiveProviders(Array.isArray(p.dns_providers) ? p.dns_providers : null)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [open])

  useEffect(() => {
    setProvider(activeDevice.dns_provider)
  }, [activeDevice.id, activeDevice.dns_provider])

  useEffect(() => {
    setBackupPreview(null)
    setBackupError(null)
    setDeleteInput('')
  }, [activeDevice.id])

  const displayToken = token ? formatDisplayToken(token) : ''
  const masked = '•••• - •••• - •••• - ••••'
  const providers = liveProviders ?? policy?.dns_providers ?? []
  const deviceLimit = config?.device_limit ?? 3
  const retention = config?.query_retention_hours ?? 24
  const providerDirty = provider !== activeDevice.dns_provider

  async function saveProvider() {
    if (savingProvider || !providerDirty) return
    setSavingProvider(true)
    try {
      const updated = await api.putDevice(accountId, activeDevice.id, { dns_provider: provider })
      onDeviceUpdated(updated)
      toast('DNS provider saved.', 'success')
    } catch (e) {
      toast(errorMessage(e), 'error')
    } finally {
      setSavingProvider(false)
    }
  }

  // ── Backup ────────────────────────────────────────────────────────────────

  function exportBackup() {
    const payload = {
      format: BACKUP_FORMAT,
      version: 1,
      exported_at: new Date().toISOString(),
      device: {
        name: activeDevice.name,
        icon: activeDevice.icon,
        lists: activeDevice.lists,
        custom_rules: activeDevice.custom_rules,
        dns_provider: activeDevice.dns_provider,
        preset_id: activeDevice.preset_id,
        policy_modules: activeDevice.policy_modules,
      },
    }
    downloadFile('nullroute-profile-backup.json', JSON.stringify(payload, null, 2) + '\n', 'application/json')
    toast('Backup file exported.', 'success')
  }

  async function handleBackupFile(file: File | undefined) {
    if (!file) return
    setBackupError(null)
    setBackupPreview(null)
    if (file.size > 1_000_000) {
      setBackupError('That file is too large to be a profile backup.')
      return
    }
    try {
      const text = await file.text()
      const parsed = parseBackup(text)
      if ('error' in parsed) {
        setBackupError(parsed.error)
        return
      }
      setBackupPreview({ fileName: file.name, device: parsed.device })
    } catch {
      setBackupError('Could not read that file.')
    }
  }

  async function importBackup() {
    if (!backupPreview || backupBusy) return
    setBackupBusy(true)
    setBackupError(null)
    const d = backupPreview.device
    const knownLists = new Set((lists?.lists ?? []).map((l) => l.id))
    try {
      const rawLists = Array.isArray(d.lists) ? (d.lists as string[]) : activeDevice.lists
      const nextLists = rawLists.filter((id) => typeof id === 'string' && (knownLists.size === 0 || knownLists.has(id)))
      const rawModules =
        d.policy_modules && typeof d.policy_modules === 'object'
          ? (d.policy_modules as Record<string, unknown>)
          : {}
      const nextModules: Record<string, boolean> = {}
      for (const id of MODULE_ORDER) nextModules[id] = Boolean(rawModules[id])
      const nextPreset =
        typeof d.preset_id === 'string' && VALID_PRESETS.has(d.preset_id) ? d.preset_id : 'custom'
      const validProviders = new Set(providers.map((p) => p.id))
      const nextProvider =
        typeof d.dns_provider === 'string' && (validProviders.size === 0 || validProviders.has(d.dns_provider))
          ? d.dns_provider
          : activeDevice.dns_provider
      const nextRules = typeof d.custom_rules === 'string' ? d.custom_rules : activeDevice.custom_rules

      let updated = await api.putDevice(accountId, activeDevice.id, {
        lists: nextLists,
        custom_rules: nextRules,
        dns_provider: nextProvider,
        preset_id: nextPreset,
        policy_modules: nextModules,
      })

      const patch: { name?: string; icon?: string } = {}
      if (typeof d.name === 'string' && d.name.trim() && d.name.trim() !== activeDevice.name) {
        patch.name = d.name.trim().slice(0, 60)
      }
      if (typeof d.icon === 'string' && ICON_LABELS[d.icon] && d.icon !== activeDevice.icon) {
        patch.icon = d.icon
      }
      if (patch.name || patch.icon) {
        try {
          updated = await api.patchDevice(accountId, activeDevice.id, patch)
        } catch (e) {
          toast(`Settings imported, but the device name/icon could not be updated: ${errorMessage(e)}`, 'error')
        }
      }
      onDeviceUpdated(updated)
      setBackupPreview(null)
      if (fileInputRef.current) fileInputRef.current.value = ''
      toast(`Backup imported into “${updated.name}”.`, 'success')
      onDataChanged()
    } catch (e) {
      setBackupError(errorMessage(e))
      toast(errorMessage(e), 'error')
    } finally {
      setBackupBusy(false)
    }
  }

  // ── Danger zone ───────────────────────────────────────────────────────────

  async function runConfirm() {
    if (!confirm || confirmBusy) return
    setConfirmBusy(true)
    try {
      if (confirm === 'device-history') {
        const res = await api.deleteDeviceQueries(accountId, activeDevice.id)
        toast(`Cleared ${res.deleted_queries} queries from ${activeDevice.name}.`, 'success')
        onDataChanged()
        setConfirm(null)
      } else if (confirm === 'all-history') {
        const res = await api.deleteAccountQueries(accountId)
        toast(`Cleared ${res.deleted_queries} queries from all devices.`, 'success')
        onDataChanged()
        setConfirm(null)
      } else {
        await api.deleteAccount(accountId)
        setConfirm(null)
        setConfirmBusy(false)
        toast('Your account has been deleted.', 'success')
        onAccountDeleted()
        return
      }
    } catch (e) {
      toast(errorMessage(e), 'error')
      setConfirm(null)
    } finally {
      setConfirmBusy(false)
    }
  }

  const confirmTitle =
    confirm === 'device-history'
      ? `Clear history for “${activeDevice.name}”?`
      : confirm === 'all-history'
        ? 'Clear history for all devices?'
        : 'Delete your account permanently?'
  const confirmDescription =
    confirm === 'device-history'
      ? `All stored DNS queries for ${activeDevice.name} will be removed immediately. Filter lists, rules, and settings stay.`
      : confirm === 'all-history'
        ? 'All stored DNS queries for every device on this account will be removed immediately. Filter lists, rules, and settings stay.'
        : 'This removes your account, its device profiles, settings, sessions, and query history. It cannot be undone.'
  const confirmLabel =
    confirm === 'device-history'
      ? 'Clear device history'
      : confirm === 'all-history'
        ? 'Clear all history'
        : 'Delete account'

  return (
    <>
      <Modal
        open={open}
        onClose={() => {
          if (!confirm) onClose()
        }}
        title="Settings"
        description={
          <>
            Account, connection, and device options for{' '}
            <span className="font-semibold text-foreground">{activeDevice.name}</span>.
          </>
        }
        size="xl"
        bodyClassName="p-0"
      >
        <div className="grid sm:grid-cols-[180px_minmax(0,1fr)]">
          <nav
            aria-label="Settings sections"
            className="no-scrollbar flex gap-1 overflow-x-auto border-b border-border p-2 sm:flex-col sm:overflow-visible sm:border-b-0 sm:border-r"
          >
            {TABS.map((t) => (
              <button
                key={t.id}
                type="button"
                aria-current={tab === t.id ? 'page' : undefined}
                onClick={() => setTab(t.id)}
                className={cn(
                  'inline-flex shrink-0 items-center gap-2 whitespace-nowrap rounded-xs px-3 py-2 text-left text-[12px] font-semibold transition-colors',
                  tab === t.id
                    ? 'bg-primary/10 text-primary'
                    : 'text-muted-foreground hover:bg-surface hover:text-foreground',
                  t.id === 'danger' && tab !== 'danger' && 'sm:mt-2',
                )}
              >
                <Icon name={t.icon} size={14} />
                {t.label}
              </button>
            ))}
          </nav>

          <div className="min-w-0 p-4 sm:p-5">
            {/* Overview */}
            {tab === 'overview' && (
              <div>
                <SectionTitle hint="Your account key is the only way to sign in. NullRoute DNS stores only a keyed hash of it and cannot recover it for you.">
                  Account
                </SectionTitle>
                <div className="rounded-xs border border-border bg-surface/40 px-3.5">
                  <Row label="Account ID">
                    <code className="break-all text-[12px]">{accountId}</code>
                    <CopyButton text={accountId} iconOnly ariaLabel="Copy account ID" />
                  </Row>
                  <Row label="Account key">
                    {displayToken ? (
                      <>
                        <code className="break-all text-[12px] font-semibold">
                          {showKey ? displayToken : masked}
                        </code>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => setShowKey((v) => !v)}
                          aria-label={showKey ? 'Hide account key' : 'Show account key'}
                          title={showKey ? 'Hide account key' : 'Show account key'}
                        >
                          <Icon name={showKey ? 'eye-off' : 'eye'} size={14} />
                        </Button>
                        <CopyButton
                          text={displayToken}
                          iconOnly
                          ariaLabel="Copy account key"
                        />
                      </>
                    ) : (
                      <span className="italic text-muted-foreground">Not stored on this device</span>
                    )}
                  </Row>
                  <Row label="Devices">
                    <span className="tabular-nums">
                      {devices.length} of {deviceLimit} device profiles used
                    </span>
                  </Row>
                  <Row label="Active device">
                    <DeviceIcon icon={activeDevice.icon} size={14} className="text-primary" />
                    <span className="font-semibold">{activeDevice.name}</span>
                    <span className="text-muted-foreground">
                      · created {formatDateTime(activeDevice.created_at)}
                    </span>
                  </Row>
                  <Row label="Rules version">
                    <Badge tone="neutral">v{activeDevice.rules_version}</Badge>
                    <span className="text-[11px] text-muted-foreground">
                      updated {relativeTime(activeDevice.rules_updated_at, Date.now())}
                    </span>
                  </Row>
                  <Row label="Query retention">
                    <span>{retention} hours</span>
                  </Row>
                </div>
                <p className="mt-3 flex items-start gap-2 rounded-xs border border-[color-mix(in_oklab,var(--warning)_30%,var(--border))] bg-warning/10 px-3 py-2.5 text-[11.5px] leading-relaxed text-[var(--warning)]">
                  <Icon name="alert" size={14} className="mt-0.5 shrink-0" />
                  Save your account key somewhere safe. Anyone with it can control this account, and
                  there is no password reset or email recovery.
                </p>
              </div>
            )}

            {/* Connection */}
            {tab === 'connection' && (
              <div>
                <SectionTitle hint="Allowed queries from this device use the resolver pool of the selected provider. When a provider pool is not configured or does not answer, queries fall back to the default UPSTREAM_DNS pool. Security and filtering pools may block domains that your rules allow.">
                  DNS provider
                </SectionTitle>
                {providers.length === 0 ? (
                  <div className="space-y-2">
                    <Skeleton className="h-16 w-full" />
                    <Skeleton className="h-16 w-full" />
                  </div>
                ) : (
                  <div className="space-y-2" role="group" aria-label="DNS provider">
                    {providers.map((p) => {
                      const active = provider === p.id
                      const pool = providerPoolBadge(p)
                      return (
                        <button
                          key={p.id}
                          type="button"
                          aria-pressed={active}
                          disabled={savingProvider}
                          onClick={() => setProvider(p.id)}
                          className={cn(
                            'flex w-full items-start justify-between gap-3 rounded-xs border px-3 py-2.5 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-60',
                            active ? 'border-primary bg-primary/5' : 'border-border hover:bg-surface',
                          )}
                        >
                          <span className="min-w-0">
                            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                              <span className="text-[12.5px] font-bold">{p.label}</span>
                              <Badge tone={pool.tone}>{pool.label}</Badge>
                            </span>
                            <span className="mt-1 block text-[11px] leading-relaxed text-muted-foreground">
                              {p.description}
                            </span>
                            {p.resolvers && p.resolvers.length > 0 && (
                              <span className="mt-1 block break-words text-[10.5px] leading-relaxed text-muted-foreground">
                                Current resolvers:{' '}
                                <span className="font-mono">{p.resolvers.join(', ')}</span>
                              </span>
                            )}
                          </span>
                          <span
                            aria-hidden="true"
                            className={cn(
                              'mt-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full border',
                              active ? 'border-primary bg-primary text-primary-foreground' : 'border-border',
                            )}
                          >
                            {active && <Icon name="check" size={10} strokeWidth={2.4} />}
                          </span>
                        </button>
                      )
                    })}
                  </div>
                )}
                <div className="mt-4 flex flex-wrap items-center gap-3">
                  <Button size="sm" onClick={() => void saveProvider()} loading={savingProvider} disabled={!providerDirty}>
                    Save provider
                  </Button>
                  {providerDirty && (
                    <span className="text-[11px] text-muted-foreground">
                      Unsaved change · currently {providers.find((p) => p.id === activeDevice.dns_provider)?.label ?? activeDevice.dns_provider}
                    </span>
                  )}
                </div>
              </div>
            )}

            {/* Appearance */}
            {tab === 'appearance' && (
              <div>
                <SectionTitle hint="Choose a theme or follow your operating system. The preference is saved in this browser only.">
                  Theme
                </SectionTitle>
                <div className="grid gap-2 sm:grid-cols-3" role="group" aria-label="Theme">
                  {THEME_OPTIONS.map((opt) => {
                    const active = mode === opt.id
                    return (
                      <button
                        key={opt.id}
                        type="button"
                        aria-pressed={active}
                        onClick={() => setMode(opt.id)}
                        className={cn(
                          'flex flex-col items-start gap-1.5 rounded-xs border p-3 text-left transition-colors',
                          active ? 'border-primary bg-primary/5' : 'border-border hover:bg-surface',
                        )}
                      >
                        <span className="flex w-full items-center justify-between">
                          <Icon name={opt.icon} size={16} className={active ? 'text-primary' : 'text-muted-foreground'} />
                          {active && <Icon name="check" size={14} className="text-primary" />}
                        </span>
                        <span className="text-[12.5px] font-bold">{opt.label}</span>
                        <span className="text-[11px] text-muted-foreground">{opt.hint}</span>
                      </button>
                    )
                  })}
                </div>
              </div>
            )}

            {/* Backup */}
            {tab === 'backup' && (
              <div>
                <SectionTitle hint="Back up this device profile's filter lists, custom rules, protection modules, and name/icon. Backups never include your account key or query history.">
                  Backup &amp; restore
                </SectionTitle>

                <div className="rounded-xs border border-border bg-surface/40 p-3.5">
                  <h4 className="flex items-center gap-2 text-[12.5px] font-bold">
                    <Icon name="download" size={14} className="text-primary" />
                    Export this device
                  </h4>
                  <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">
                    Downloads <code className="text-foreground">nullroute-profile-backup.json</code>{' '}
                    with {activeDevice.lists.length} selected list
                    {activeDevice.lists.length === 1 ? '' : 's'} and the current custom rules.
                  </p>
                  <Button size="sm" variant="secondary" className="mt-3" onClick={exportBackup}>
                    <Icon name="download" size={14} />
                    Export backup
                  </Button>
                </div>

                <div className="mt-3 rounded-xs border border-border bg-surface/40 p-3.5">
                  <h4 className="flex items-center gap-2 text-[12.5px] font-bold">
                    <Icon name="upload" size={14} className="text-primary" />
                    Import into {activeDevice.name}
                  </h4>
                  <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">
                    Choose a backup file. The current lists, custom rules, modules, and DNS provider
                    of this device profile are replaced after you confirm.
                  </p>
                  <input
                    ref={fileInputRef}
                    id="backup-file"
                    type="file"
                    accept=".json,application/json"
                    className="sr-only"
                    onChange={(e) => void handleBackupFile(e.target.files?.[0])}
                  />
                  <div className="mt-3 flex flex-wrap gap-2">
                    <Button size="sm" variant="secondary" onClick={() => fileInputRef.current?.click()} disabled={backupBusy}>
                      <Icon name="file" size={14} />
                      Choose backup file
                    </Button>
                    {backupPreview && (
                      <Button size="sm" variant="ghost" onClick={() => { setBackupPreview(null); setBackupError(null); if (fileInputRef.current) fileInputRef.current.value = '' }} disabled={backupBusy}>
                        Cancel import
                      </Button>
                    )}
                  </div>
                  {backupError && (
                    <p role="alert" className="mt-2.5 flex items-start gap-2 rounded-xs border border-[color-mix(in_oklab,var(--destructive)_35%,var(--border))] bg-destructive/10 px-3 py-2.5 text-[11.5px] leading-relaxed text-destructive">
                      <Icon name="alert" size={14} className="mt-0.5 shrink-0" />
                      {backupError}
                    </p>
                  )}
                  {backupPreview && (
                    <div className="mt-3 rounded-xs border border-primary/35 bg-primary/5 p-3">
                      <p className="text-[11px] font-bold uppercase tracking-wider text-primary">
                        Ready to import
                      </p>
                      <dl className="mt-2 space-y-1 text-[11.5px]">
                        <div className="flex gap-2">
                          <dt className="w-20 shrink-0 text-muted-foreground">File</dt>
                          <dd className="min-w-0 break-all font-medium">{backupPreview.fileName}</dd>
                        </div>
                        <div className="flex gap-2">
                          <dt className="w-20 shrink-0 text-muted-foreground">Device name</dt>
                          <dd className="min-w-0 break-all font-medium">
                            {typeof backupPreview.device.name === 'string' && backupPreview.device.name.trim()
                              ? backupPreview.device.name
                              : '—'}
                          </dd>
                        </div>
                        <div className="flex gap-2">
                          <dt className="w-20 shrink-0 text-muted-foreground">Lists</dt>
                          <dd className="font-medium tabular-nums">
                            {Array.isArray(backupPreview.device.lists) ? backupPreview.device.lists.length : 0}
                          </dd>
                        </div>
                        <div className="flex gap-2">
                          <dt className="w-20 shrink-0 text-muted-foreground">Custom rules</dt>
                          <dd className="font-medium tabular-nums">
                            {typeof backupPreview.device.custom_rules === 'string'
                              ? backupPreview.device.custom_rules.split(/\r?\n/).filter((l) => l.trim() && !l.trim().startsWith('#')).length
                              : 0}
                          </dd>
                        </div>
                      </dl>
                      <Button size="sm" className="mt-3" onClick={() => void importBackup()} loading={backupBusy}>
                        <Icon name="upload" size={14} />
                        Import backup
                      </Button>
                    </div>
                  )}
                </div>
              </div>
            )}

            {/* Danger zone */}
            {tab === 'danger' && (
              <div className="space-y-3">
                <div className="rounded-xs border border-border bg-surface/40 p-3.5">
                  <h3 className="text-[12.5px] font-bold">Clear query history</h3>
                  <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">
                    Delete stored DNS queries without changing any settings. Anonymous daily
                    counters on the public stats are kept.
                  </p>
                  <div className="mt-3 flex flex-col gap-2 sm:flex-row">
                    <Button
                      size="sm"
                      variant="destructive-outline"
                      onClick={() => setConfirm('device-history')}
                    >
                      <Icon name="trash" size={14} />
                      Clear history for {activeDevice.name}
                    </Button>
                    <Button
                      size="sm"
                      variant="destructive-outline"
                      onClick={() => setConfirm('all-history')}
                    >
                      <Icon name="trash" size={14} />
                      Clear all account history
                    </Button>
                  </div>
                </div>

                <div className="rounded-xs border border-[color-mix(in_oklab,var(--destructive)_35%,var(--border))] bg-destructive/5 p-3.5">
                  <h3 className="text-[12.5px] font-bold text-destructive">Delete account</h3>
                  <p className="mt-1 text-[11.5px] leading-relaxed text-muted-foreground">
                    Permanently delete the account, its device profiles, settings, sessions, and
                    query history. Your account key stops working immediately. This cannot be
                    undone.
                  </p>
                  <label htmlFor="delete-confirm" className="mt-3 block text-[11px] font-semibold text-muted-foreground">
                    Type DELETE to enable account deletion
                  </label>
                  <div className="mt-1.5 flex flex-col gap-2 sm:flex-row">
                    <input
                      id="delete-confirm"
                      type="text"
                      value={deleteInput}
                      onChange={(e) => setDeleteInput(e.target.value)}
                      placeholder="DELETE"
                      autoComplete="off"
                      autoCapitalize="characters"
                      spellCheck={false}
                      className="h-8 w-full rounded-xs border border-border bg-card px-2.5 text-[12px] focus:border-[var(--destructive)] focus:outline-none focus:ring-2 focus:ring-[color-mix(in_oklab,var(--destructive)_25%,transparent)] sm:w-44"
                    />
                    <Button
                      size="sm"
                      variant="destructive"
                      disabled={deleteInput.trim() !== 'DELETE'}
                      onClick={() => setConfirm('delete-account')}
                    >
                      <Icon name="trash" size={14} />
                      Delete account
                    </Button>
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 rounded-xs border border-border bg-surface/40 p-3.5">
                  <div>
                    <h3 className="text-[12.5px] font-bold">Sign out</h3>
                    <p className="mt-0.5 text-[11.5px] text-muted-foreground">
                      End this session on this browser. Your account and key stay valid.
                    </p>
                  </div>
                  <Button size="sm" variant="secondary" onClick={onLogout}>
                    <Icon name="log-out" size={14} />
                    Sign out
                  </Button>
                </div>
              </div>
            )}
          </div>
        </div>
      </Modal>

      <ConfirmDialog
        open={confirm !== null}
        title={confirmTitle}
        description={confirmDescription}
        confirmLabel={confirmLabel}
        tone="danger"
        loading={confirmBusy}
        onConfirm={() => void runConfirm()}
        onClose={() => {
          if (!confirmBusy) setConfirm(null)
        }}
      >
        {confirm === 'delete-account' ? (
          <p className="text-[12px] leading-relaxed text-muted-foreground">
            Every device profile on this account will stop resolving through NullRoute DNS. Make
            sure you have saved anything you need first.
          </p>
        ) : (
          <p className="text-[12px] leading-relaxed text-muted-foreground">
            Recent Queries and dashboard statistics will reset to zero. This cannot be undone.
          </p>
        )}
      </ConfirmDialog>
    </>
  )
}
