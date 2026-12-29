// Device manager and Connect Device (setup) modals.
import { useEffect, useState } from 'react'
import type { Device, PublicConfig } from '../types'
import { api, appleProfileUrl, errorMessage } from '../api'
import { cliKeyFromDisplay, cn } from '../lib'
import { DEVICE_ICONS, ICON_LABELS } from '../format'
import { useToast } from '../toast'
import { Badge, Button, ConfirmDialog, CopyButton, Modal, buttonClass } from './ui'
import { DeviceIcon, Icon, type IconName } from './Icon'

// ── Icon picker ─────────────────────────────────────────────────────────────

export function IconPicker({
  value,
  onChange,
  disabled = false,
  compact = false,
}: {
  value: string
  onChange: (icon: string) => void
  disabled?: boolean
  compact?: boolean
}) {
  return (
    <div
      role="group"
      aria-label="Device icon"
      className={cn('grid gap-1.5', compact ? 'grid-cols-6' : 'grid-cols-6')}
    >
      {DEVICE_ICONS.map((id) => {
        const active = value === id
        return (
          <button
            key={id}
            type="button"
            aria-label={ICON_LABELS[id] ?? id}
            aria-pressed={active}
            title={ICON_LABELS[id] ?? id}
            disabled={disabled}
            onClick={() => onChange(id)}
            className={cn(
              'inline-flex h-9 items-center justify-center rounded-xs border transition-colors disabled:cursor-not-allowed disabled:opacity-50',
              active
                ? 'border-primary bg-primary/10 text-primary'
                : 'border-border bg-card text-muted-foreground hover:bg-surface hover:text-foreground',
            )}
          >
            <DeviceIcon icon={id} size={16} />
          </button>
        )
      })}
    </div>
  )
}

// ── Device manager ──────────────────────────────────────────────────────────

export interface DeviceManagerModalProps {
  open: boolean
  onClose: () => void
  accountId: string
  devices: Device[]
  activeId: string
  dohBase: string
  deviceLimit: number
  onSelect: (id: string) => void
  onDevicesChange: (next: Device[]) => void
  onChanged: () => void
}

export function DeviceManagerModal({
  open,
  onClose,
  accountId,
  devices,
  activeId,
  dohBase,
  deviceLimit,
  onSelect,
  onDevicesChange,
  onChanged,
}: DeviceManagerModalProps) {
  const toast = useToast()
  const [name, setName] = useState('')
  const [icon, setIcon] = useState('desktop')
  const [adding, setAdding] = useState(false)

  const [editingId, setEditingId] = useState<string | null>(null)
  const [editName, setEditName] = useState('')
  const [editIcon, setEditIcon] = useState('desktop')
  const [savingEdit, setSavingEdit] = useState(false)

  const [deleteTarget, setDeleteTarget] = useState<Device | null>(null)
  const [deleting, setDeleting] = useState(false)

  useEffect(() => {
    if (open) {
      setEditingId(null)
      setDeleteTarget(null)
      setName('')
      setIcon('desktop')
    }
  }, [open])

  const atLimit = devices.length >= deviceLimit
  const trimmed = name.trim()

  async function handleAdd() {
    if (adding || atLimit || !trimmed) return
    setAdding(true)
    try {
      const created = await api.createDevice(accountId, { name: trimmed, icon })
      onDevicesChange([...devices, created])
      toast(`Device “${created.name}” created.`, 'success')
      setName('')
      setIcon('desktop')
    } catch (e) {
      toast(errorMessage(e), 'error')
    } finally {
      setAdding(false)
    }
  }

  function startEdit(d: Device) {
    setEditingId(d.id)
    setEditName(d.name)
    setEditIcon(d.icon || 'other')
  }

  async function handleRename(d: Device) {
    if (savingEdit) return
    const nextName = editName.trim()
    if (!nextName) {
      toast('Device name cannot be empty.', 'error')
      return
    }
    setSavingEdit(true)
    try {
      const updated = await api.patchDevice(accountId, d.id, { name: nextName, icon: editIcon })
      onDevicesChange(devices.map((x) => (x.id === d.id ? updated : x)))
      toast('Device updated.', 'success')
      setEditingId(null)
    } catch (e) {
      toast(errorMessage(e), 'error')
    } finally {
      setSavingEdit(false)
    }
  }

  async function handleDelete() {
    if (!deleteTarget || deleting) return
    setDeleting(true)
    try {
      await api.deleteDevice(accountId, deleteTarget.id)
      const next = devices.filter((x) => x.id !== deleteTarget.id)
      onDevicesChange(next)
      if (deleteTarget.id === activeId && next.length > 0) onSelect(next[0].id)
      toast(`Device “${deleteTarget.name}” deleted.`, 'success')
      onChanged()
      setDeleteTarget(null)
    } catch (e) {
      toast(errorMessage(e), 'error')
      setDeleteTarget(null)
    } finally {
      setDeleting(false)
    }
  }

  return (
    <>
      <Modal
        open={open}
        onClose={() => {
          if (!deleteTarget) onClose()
        }}
        title="Devices"
        description="Each device profile has its own filter lists, custom rules, and query history. Switch between them to choose which one a query log, export, or setup step applies to."
        size="lg"
        headerExtra={
          <Badge tone={atLimit ? 'warning' : 'neutral'}>
            {devices.length} / {deviceLimit} devices
          </Badge>
        }
      >
        <ul className="space-y-2.5">
          {devices.map((d) => (
            <li key={d.id} className="rounded-xs border border-border bg-card p-3">
              {editingId === d.id ? (
                <form
                  onSubmit={(e) => {
                    e.preventDefault()
                    void handleRename(d)
                  }}
                >
                  <label className="text-[11px] font-semibold text-muted-foreground" htmlFor={`edit-name-${d.id}`}>
                    Device name
                  </label>
                  <input
                    id={`edit-name-${d.id}`}
                    data-autofocus
                    type="text"
                    value={editName}
                    onChange={(e) => setEditName(e.target.value)}
                    maxLength={60}
                    disabled={savingEdit}
                    className="mt-1 h-9 w-full rounded-xs border border-border bg-card px-2.5 text-[12.5px] focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/25"
                  />
                  <p className="mb-1.5 mt-2.5 text-[11px] font-semibold text-muted-foreground">Icon</p>
                  <IconPicker value={editIcon} onChange={setEditIcon} disabled={savingEdit} compact />
                  <div className="mt-3 flex flex-wrap gap-2">
                    <Button type="submit" size="sm" loading={savingEdit} disabled={!editName.trim()}>
                      Save changes
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      onClick={() => setEditingId(null)}
                      disabled={savingEdit}
                    >
                      Cancel
                    </Button>
                  </div>
                </form>
              ) : (
                <div className="flex items-start gap-3">
                  <span className="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-xs border border-border bg-surface text-primary">
                    <DeviceIcon icon={d.icon} size={17} />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="break-words text-[12.5px] font-bold">{d.name}</span>
                      {d.id === activeId && <Badge tone="primary">Active</Badge>}
                    </div>
                    <div className="mt-1 flex items-center gap-1.5">
                      <code className="min-w-0 truncate text-[10.5px] text-muted-foreground">
                        {dohBase}/{d.id}
                      </code>
                      <CopyButton
                        text={`${dohBase}/${d.id}`}
                        iconOnly
                        ariaLabel={`Copy DoH URL for ${d.name}`}
                      />
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-0.5">
                    {d.id !== activeId && (
                      <Button size="sm" variant="secondary" onClick={() => onSelect(d.id)}>
                        Use
                      </Button>
                    )}
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Edit ${d.name}`}
                      title="Edit name and icon"
                      onClick={() => startEdit(d)}
                    >
                      <Icon name="edit" size={14} />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Delete ${d.name}`}
                      title="Delete device"
                      onClick={() => setDeleteTarget(d)}
                      className="hover:text-destructive"
                    >
                      <Icon name="trash" size={14} />
                    </Button>
                  </div>
                </div>
              )}
            </li>
          ))}
        </ul>

        <div className="mt-5 rounded-xs border border-border bg-surface/60 p-4">
          <h3 className="flex items-center gap-2 text-[12px] font-bold">
            <Icon name="plus" size={14} className="text-primary" />
            Add a device
          </h3>
          {atLimit ? (
            <p className="mt-2 text-[11.5px] leading-relaxed text-muted-foreground">
              You have reached the limit of {deviceLimit} device profiles. Delete one to add another.
            </p>
          ) : (
            <form
              className="mt-3 space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                void handleAdd()
              }}
            >
              <div>
                <label htmlFor="new-device-name" className="text-[11px] font-semibold text-muted-foreground">
                  Device name
                </label>
                <input
                  id="new-device-name"
                  type="text"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="e.g. Living room TV"
                  maxLength={60}
                  autoComplete="off"
                  disabled={adding}
                  className="mt-1 h-9 w-full rounded-xs border border-border bg-card px-2.5 text-[12.5px] placeholder:text-muted-foreground/60 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/25 disabled:opacity-60"
                />
              </div>
              <div>
                <p className="mb-1.5 text-[11px] font-semibold text-muted-foreground">Icon</p>
                <IconPicker value={icon} onChange={setIcon} disabled={adding} />
              </div>
              <Button type="submit" size="sm" loading={adding} disabled={!trimmed || atLimit}>
                <Icon name="plus" size={14} />
                Add device
              </Button>
            </form>
          )}
        </div>
      </Modal>

      <ConfirmDialog
        open={deleteTarget !== null}
        title={deleteTarget ? `Delete “${deleteTarget.name}”?` : 'Delete device?'}
        description="Its settings and query history will be removed. This cannot be undone."
        confirmLabel="Delete device"
        tone="danger"
        loading={deleting}
        onConfirm={() => void handleDelete()}
        onClose={() => {
          if (!deleting) setDeleteTarget(null)
        }}
      >
        <p className="text-[12px] leading-relaxed text-muted-foreground">
          Devices using this profile&apos;s DoH URL will stop resolving through NullRoute DNS. An
          account always keeps at least one device profile.
        </p>
      </ConfirmDialog>
    </>
  )
}

// ── Setup modal (Connect Device) ────────────────────────────────────────────

type SetupTab = 'macos' | 'windows' | 'ios' | 'android' | 'chrome' | 'firefox' | 'router'

const SETUP_TABS: { id: SetupTab; label: string; icon: IconName }[] = [
  { id: 'macos', label: 'macOS / Linux', icon: 'terminal' },
  { id: 'windows', label: 'Windows', icon: 'windows' },
  { id: 'ios', label: 'iOS / iPadOS', icon: 'apple' },
  { id: 'android', label: 'Android', icon: 'android' },
  { id: 'chrome', label: 'Chrome', icon: 'chrome' },
  { id: 'firefox', label: 'Firefox', icon: 'flame' },
  { id: 'router', label: 'Router', icon: 'router' },
]

function detectTab(): SetupTab {
  const ua = typeof navigator !== 'undefined' ? navigator.userAgent : ''
  if (/iPhone|iPad|iPod/i.test(ua)) return 'ios'
  if (/Android/i.test(ua)) return 'android'
  if (/Windows/i.test(ua)) return 'windows'
  if (/Macintosh|Mac OS X|Linux/i.test(ua)) return 'macos'
  return 'macos'
}

interface SetupStep {
  text: string
  code?: string
}

function SetupCode({ code }: { code: string }) {
  return (
    <div className="relative mt-2 overflow-hidden rounded-xs border border-border bg-surface">
      <pre className="scrollbar-thin overflow-x-auto px-3 py-2.5 pr-11 text-[11.5px] leading-relaxed">
        <code>{code}</code>
      </pre>
      <div className="absolute right-1.5 top-1.5">
        <CopyButton text={code} iconOnly ariaLabel="Copy command" />
      </div>
    </div>
  )
}

export interface SetupModalProps {
  open: boolean
  onClose: () => void
  accountId: string
  device: Device | null
  token: string
  config: PublicConfig | null
  dohBase: string
  onRefreshQueries: () => void
}

export function SetupModal({
  open,
  onClose,
  accountId,
  device,
  token,
  config,
  dohBase,
  onRefreshQueries,
}: SetupModalProps) {
  const toast = useToast()
  const [tab, setTab] = useState<SetupTab>(() => detectTab())

  if (!device) return null
  const dohUrl = `${dohBase}/${device.id}`
  const dotEnabled = config?.dot_enabled ?? false
  const dotHost = `${device.id}.${config?.dot_hostname_suffix ?? 'dns.nullroute.example'}`
  const installSh = config?.install_sh_url ?? `${window.location.origin}/install.sh`
  const installPs1 = config?.install_ps1_url ?? `${window.location.origin}/install.ps1`
  const cliKey = token ? cliKeyFromDisplay(token) : '<account-key>'
  const curlCmd = `curl -sSfL ${installSh} | sh -s -- ${device.id} ${cliKey}`
  const psCmd = `& ([scriptblock]::Create((irm ${installPs1}))) -ProfileId ${device.id} -AccountToken ${cliKey}`

  const guides: Record<SetupTab, SetupStep[]> = {
    macos: [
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
    windows: [
      { text: 'Open PowerShell as Administrator.' },
      { text: 'Install the client and its Windows service:', code: psCmd },
      {
        text: 'Confirm the service is active:',
        code: '& "$env:ProgramFiles\\NullRouteDNS\\nullroutedns.exe" status',
      },
      { text: 'Windows 10 or later is required.' },
    ],
    ios: [
      {
        text: 'Download the Apple configuration profile for this device profile, then open the downloaded .mobileconfig file.',
      },
      {
        text: 'Install it under Settings → General → VPN & Device Management and enter your passcode.',
      },
      { text: 'Turn on the installed DNS settings. Apps on this device now use NullRoute DNS over HTTPS.' },
    ],
    android: dotEnabled
      ? [
          { text: 'Open Settings → Network & internet → Private DNS.' },
          { text: 'Choose “Private DNS provider hostname” and enter:', code: dotHost },
          { text: 'Save. Android sends DNS-over-TLS queries for every app on the device.' },
        ]
      : [
          {
            text: 'Android’s built-in Private DNS speaks DNS-over-TLS, and DoT is not enabled on this server. Use the DoH URL below in a DoH-capable browser or a DoH client app to cover apps.',
          },
          {
            text: 'In Chrome or Firefox on Android, open the secure DNS setting, choose Custom, and paste the DoH URL from the top of this dialog.',
          },
          { text: 'Watch Recent Queries in your dashboard to confirm queries are arriving.' },
        ],
    chrome: [
      { text: 'Open Chrome → Settings → Privacy and security → Security.' },
      { text: 'Turn on “Use secure DNS”.' },
      { text: 'Choose “With…” → “Custom” and paste the DoH URL from the top of this dialog.' },
      { text: 'This browser only. Other browsers and apps keep their current DNS.' },
    ],
    firefox: [
      { text: 'Open Firefox → Settings → Privacy & Security.' },
      { text: 'Find “DNS over HTTPS” and choose “Max Protection”.' },
      { text: 'Select “Custom” and paste the DoH URL from the top of this dialog.' },
      { text: 'This browser only. Other browsers and apps keep their current DNS.' },
    ],
    router: [
      {
        text: 'Open your router’s admin page and look for DNS-over-HTTPS or DNS-over-TLS settings. Not every router supports them.',
      },
      { text: 'If your router accepts a full DoH URL per client, enter the DoH URL from the top of this dialog.' },
      dotEnabled
        ? { text: 'Or set the DoT hostname to:', code: dotHost }
        : { text: 'DoT is not enabled on this server, so use DoH if your router supports it.' },
      { text: 'Save and apply. Every device on this network is now filtered.' },
    ],
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={
        <span className="flex flex-wrap items-center gap-2">
          <Icon name="link" size={16} className="text-primary" />
          Connect {device.name}
        </span>
      }
      description="Pick a platform and follow the steps. Changes made in the dashboard reach connected devices within seconds."
      size="lg"
      footer={
        <Button variant="secondary" size="sm" onClick={onClose}>
          Close
        </Button>
      }
    >
      {/* Connection details */}
      <div className="rounded-xs border border-border bg-surface/70 p-3.5">
        <div className="flex items-center gap-2.5">
          <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-xs border border-border bg-card text-primary">
            <DeviceIcon icon={device.icon} size={16} />
          </span>
          <div className="min-w-0 flex-1">
            <p className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
              DNS-over-HTTPS URL
            </p>
            <code className="mt-0.5 block break-all text-[12px] font-semibold">{dohUrl}</code>
          </div>
          <CopyButton text={dohUrl} iconOnly ariaLabel="Copy DoH URL" variant="secondary" />
        </div>
        {dotEnabled && (
          <div className="mt-3 flex items-center gap-2 border-t border-border pt-3">
            <div className="min-w-0 flex-1">
              <p className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
                DNS-over-TLS hostname
              </p>
              <code className="mt-0.5 block break-all text-[12px] font-semibold">{dotHost}</code>
            </div>
            <CopyButton text={dotHost} iconOnly ariaLabel="Copy DoT hostname" variant="secondary" />
          </div>
        )}
      </div>

      {/* Platform tabs */}
      <div
        role="tablist"
        aria-label="Platform"
        className="no-scrollbar mt-4 flex gap-1.5 overflow-x-auto pb-1"
      >
        {SETUP_TABS.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            id={`connect-tab-${t.id}`}
            aria-selected={tab === t.id}
            aria-controls={`connect-panel-${t.id}`}
            onClick={() => setTab(t.id)}
            className={cn(
              'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-xs border px-2.5 text-[11.5px] font-semibold transition-colors',
              tab === t.id
                ? 'border-primary bg-primary text-primary-foreground'
                : 'border-border bg-card text-muted-foreground hover:bg-surface hover:text-foreground',
            )}
          >
            <Icon name={t.icon} size={13} />
            {t.label}
          </button>
        ))}
      </div>

      <div
        role="tabpanel"
        id={`connect-panel-${tab}`}
        aria-labelledby={`connect-tab-${tab}`}
        className="mt-4"
      >
        <ol className="space-y-4">
          {guides[tab].map((step, i) => (
            <li key={i} className="flex gap-3">
              <span
                aria-hidden="true"
                className="mt-0.5 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-xs border border-border bg-surface text-[10px] font-bold text-muted-foreground"
              >
                {i + 1}
              </span>
              <div className="min-w-0 flex-1 text-[12.5px] leading-relaxed">
                {step.text}
                {step.code && <SetupCode code={step.code} />}
              </div>
            </li>
          ))}
        </ol>

        {tab === 'ios' && (
          <div className="mt-4">
            <a
              href={appleProfileUrl(accountId, device.id)}
              className={buttonClass('primary', 'sm')}
            >
              <Icon name="download" size={14} />
              Download Apple profile
            </a>
          </div>
        )}

        {tab === 'android' && !dotEnabled && (
          <p className="mt-4 rounded-xs border border-border bg-surface px-3 py-2.5 text-[11.5px] leading-relaxed text-muted-foreground">
            The server operator can enable DNS-over-TLS on the DNS hostname. Until then, use the DoH
            URL above in a browser or a DoH client app.
          </p>
        )}
      </div>

      <div className="mt-5 flex flex-col gap-2.5 rounded-xs border border-border bg-surface/60 px-3.5 py-3 sm:flex-row sm:items-center sm:justify-between">
        <p className="flex items-start gap-2 text-[11.5px] leading-relaxed text-muted-foreground">
          <Icon name="check-circle" size={14} className="mt-0.5 shrink-0 text-[var(--success)]" />
          Run a query on the device, then refresh Recent Queries. Queries normally appear within a
          second.
        </p>
        <Button
          size="sm"
          variant="secondary"
          className="shrink-0"
          onClick={() => {
            onRefreshQueries()
            toast('Recent queries refreshed.', 'info')
          }}
        >
          <Icon name="refresh" size={13} />
          Refresh queries
        </Button>
      </div>
    </Modal>
  )
}
