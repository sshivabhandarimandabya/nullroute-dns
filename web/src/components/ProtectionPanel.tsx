// Protection panel: presets, extra protection modules, site exceptions,
// advanced list selection, and custom rules. Reused in the desktop sidebar and
// the mobile "Blocking" sheet.
import { useEffect, useMemo, useRef, useState } from 'react'
import type { Device, DeviceConfigPatch, ListsResponse, PolicyResponse } from '../types'
import { cn } from '../lib'
import {
  allowDomainsFromRules,
  categoryLabel,
  countRules,
  MODULE_ORDER,
  normalizeDomainInput,
  removeAllowRule,
} from '../format'
import { Badge, Button, Card, Skeleton, Switch } from './ui'
import { Icon } from './Icon'

export type UpdateResult = { ok: boolean; error?: string }

export interface ProtectionPanelProps {
  device: Device
  policy: PolicyResponse | null
  lists: ListsResponse | null
  busy: boolean
  onUpdate: (patch: DeviceConfigPatch, opts?: { silent?: boolean }) => Promise<UpdateResult>
  className?: string
}

const ALL_MODULES_OFF: Record<string, boolean> = {
  'adult-content': false,
  gambling: false,
  'social-apps': false,
}

export function ProtectionPanel({ device, policy, lists, busy, onUpdate, className }: ProtectionPanelProps) {
  const [exceptionsOpen, setExceptionsOpen] = useState(true)
  const [listsOpen, setListsOpen] = useState(false)
  const [rulesOpen, setRulesOpen] = useState(false)

  const [rulesDraft, setRulesDraft] = useState(device.custom_rules)
  const [rulesError, setRulesError] = useState<string | null>(null)

  const [exceptionInput, setExceptionInput] = useState('')
  const [exceptionError, setExceptionError] = useState<string | null>(null)

  // Keep the textarea in sync when the saved device changes (preset applied,
  // exception added/removed, backup imported, ...). Unsaved edits survive
  // unrelated updates (for example toggling a protection module).
  const lastSavedRules = useRef(device.custom_rules)
  useEffect(() => {
    const newSaved = device.custom_rules
    const previous = lastSavedRules.current
    lastSavedRules.current = newSaved
    setRulesDraft((draft) => (draft.trim() === previous.trim() ? newSaved : draft))
    setRulesError(null)
  }, [device.custom_rules])

  useEffect(() => {
    lastSavedRules.current = device.custom_rules
    setRulesDraft(device.custom_rules)
    setRulesError(null)
    setExceptionError(null)
    setExceptionInput('')
    // Reset local editors only when switching to a different device profile.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [device.id])

  const modules = useMemo(() => {
    const out: Record<string, boolean> = {}
    for (const id of MODULE_ORDER) out[id] = Boolean(device.policy_modules?.[id])
    for (const [k, v] of Object.entries(device.policy_modules ?? {})) out[k] = Boolean(v)
    return out
  }, [device.policy_modules])

  const allowDomains = useMemo(() => allowDomainsFromRules(device.custom_rules), [device.custom_rules])

  const moduleListOwner = useMemo(() => {
    const map = new Map<string, string>()
    for (const m of policy?.modules ?? []) {
      if (!modules[m.id]) continue
      for (const listId of m.list_ids) map.set(listId, m.label)
    }
    return map
  }, [policy, modules])

  const catalog = lists?.lists ?? []
  const enabledCount = catalog.filter(
    (l) => device.lists.includes(l.id) || moduleListOwner.has(l.id),
  ).length

  const groupedLists = useMemo(() => {
    const groups = new Map<string, typeof catalog>()
    for (const l of catalog) {
      const key = l.category || 'other'
      const arr = groups.get(key) ?? []
      arr.push(l)
      groups.set(key, arr)
    }
    return groups
  }, [catalog])

  const presets = policy?.presets ?? []
  const modulesDefs = policy?.modules ?? []
  const activePreset = presets.find((p) => p.id === device.preset_id)
  const presetTone = activePreset ? 'primary' : 'neutral'
  const presetLabel = activePreset ? activePreset.label : 'Custom'

  const normalizedDraft = rulesDraft.replace(/\r\n/g, '\n').trimEnd()
  const savedRules = device.custom_rules.replace(/\r\n/g, '\n').trimEnd()
  const rulesDirty = normalizedDraft !== savedRules
  const ruleCount = countRules(rulesDraft)
  const ruleLimit = policy?.custom_rules_limit ?? 1000
  const rulesTooMany = ruleCount > ruleLimit
  const anyModuleOn = MODULE_ORDER.some((id) => modules[id])

  async function applyPreset(presetId: string) {
    const preset = presets.find((p) => p.id === presetId)
    if (!preset) return
    await onUpdate({
      lists: [...preset.list_ids],
      policy_modules: { ...ALL_MODULES_OFF },
      preset_id: preset.id,
    })
  }

  async function toggleModule(id: string, next: boolean) {
    const nextModules = { ...ALL_MODULES_OFF, ...modules, [id]: next }
    await onUpdate({ policy_modules: nextModules, preset_id: 'custom' })
  }

  async function toggleList(id: string, next: boolean) {
    const selected = new Set(device.lists)
    if (next) selected.add(id)
    else selected.delete(id)
    const order = catalog.length > 0 ? catalog.map((l) => l.id) : Array.from(selected)
    const ordered = order.filter((lid) => selected.has(lid))
    for (const lid of selected) if (!ordered.includes(lid)) ordered.push(lid)
    await onUpdate({ lists: ordered, preset_id: 'custom' })
  }

  async function addException() {
    if (busy) return
    const domain = normalizeDomainInput(exceptionInput)
    if (!domain) {
      setExceptionError('Enter a valid domain, for example example.com')
      return
    }
    if (allowDomains.includes(domain)) {
      setExceptionError(`${domain} is already allowed.`)
      return
    }
    setExceptionError(null)
    const line = `@@||${domain}^`
    const base = device.custom_rules.trimEnd()
    const nextRules = base ? `${base}\n${line}` : line
    const res = await onUpdate({ custom_rules: nextRules, preset_id: 'custom' })
    if (!res.ok) {
      setExceptionError(res.error ?? 'Could not add exception.')
      return
    }
    setExceptionInput('')
  }

  async function removeException(domain: string) {
    if (busy) return
    const nextRules = removeAllowRule(device.custom_rules, domain).replace(/\n{3,}/g, '\n\n').trim()
    setExceptionError(null)
    const res = await onUpdate({ custom_rules: nextRules, preset_id: 'custom' })
    if (!res.ok) setExceptionError(res.error ?? 'Could not remove exception.')
  }

  async function saveRules() {
    if (busy || !rulesDirty) return
    if (rulesTooMany) {
      setRulesError(`Too many custom rules (${ruleCount} of ${ruleLimit}). Remove some and try again.`)
      return
    }
    setRulesError(null)
    const res = await onUpdate(
      { custom_rules: rulesDraft, preset_id: 'custom' },
      { silent: true },
    )
    if (!res.ok) {
      setRulesError(res.error ?? 'Could not save custom rules.')
    }
  }

  return (
    <Card className={cn('overflow-hidden', className)}>
      {/* Header */}
      <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-3">
        <h2 className="flex items-center gap-2 text-[13px] font-bold">
          <Icon name="shield-check" size={15} className="text-primary" />
          Protection
        </h2>
        <Badge tone={presetTone}>{presetLabel}</Badge>
      </div>

      {/* Presets */}
      <div className="space-y-3 p-4">
        {presets.length === 0 ? (
          <div className="space-y-2">
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
          </div>
        ) : (
          <div className="space-y-1.5" role="group" aria-label="Protection presets">
            {presets.map((p) => {
              const active = device.preset_id === p.id
              return (
                <button
                  key={p.id}
                  type="button"
                  aria-pressed={active}
                  disabled={busy}
                  onClick={() => void applyPreset(p.id)}
                  className={cn(
                    'flex w-full items-start justify-between gap-3 rounded-xs border px-3 py-2 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-60',
                    active
                      ? 'border-primary bg-primary/5'
                      : 'border-border hover:bg-surface',
                  )}
                >
                  <span className="min-w-0">
                    <span className="block text-[12px] font-bold">{p.label}</span>
                    <span className="mt-0.5 block text-[10.5px] leading-snug text-muted-foreground">
                      {p.description}
                    </span>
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

        {/* Extra protections */}
        <div className="border-t border-border pt-3">
          <p className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
            Extra Protections
          </p>
          {modulesDefs.length === 0 ? (
            <div className="mt-2 space-y-2">
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
            </div>
          ) : (
            <ul className="mt-2 space-y-2">
              {modulesDefs.map((m) => {
                const on = Boolean(modules[m.id])
                return (
                  <li key={m.id} className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <span className="block text-[12px] font-semibold">{m.label}</span>
                      <span className="mt-0.5 block text-[10.5px] leading-snug text-muted-foreground">
                        {m.description}
                      </span>
                    </div>
                    <Switch
                      checked={on}
                      onChange={(next) => void toggleModule(m.id, next)}
                      disabled={busy}
                      label={`${m.label} extra protection`}
                    />
                  </li>
                )
              })}
            </ul>
          )}
          {anyModuleOn && (
            <p className="mt-2.5 flex items-start gap-1.5 rounded-xs border border-[color-mix(in_oklab,var(--warning)_30%,var(--border))] bg-warning/10 px-2.5 py-2 text-[10.5px] leading-relaxed text-[var(--warning)]">
              <Icon name="alert" size={12} className="mt-0.5 shrink-0" />
              Extra protections block whole categories. Add a site exception if something you need
              stops working.
            </p>
          )}
        </div>

        {/* Site exceptions */}
        <div className="border-t border-border pt-3">
          <button
            type="button"
            onClick={() => setExceptionsOpen((v) => !v)}
            aria-expanded={exceptionsOpen}
            aria-controls="site-exceptions-body"
            className="flex w-full items-center justify-between gap-2 text-left"
          >
            <span className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
              Site Exceptions
              {allowDomains.length > 0 && (
                <span className="ml-1.5 text-primary">({allowDomains.length})</span>
              )}
            </span>
            <Icon
              name="chevron-down"
              size={14}
              className={cn('text-muted-foreground transition-transform', exceptionsOpen && 'rotate-180')}
            />
          </button>
          {exceptionsOpen && (
            <div id="site-exceptions-body" className="mt-2.5">
              <p className="text-[10.5px] leading-relaxed text-muted-foreground">
                Allow a domain and its subdomains. Exceptions override filter lists and block rules.
              </p>
              {allowDomains.length > 0 ? (
                <ul className="mt-2 flex flex-wrap gap-1.5">
                  {allowDomains.map((domain) => (
                    <li
                      key={domain}
                      className="inline-flex max-w-full items-center gap-1 rounded-xs border border-border bg-surface py-0.5 pl-2 pr-0.5 text-[11px]"
                    >
                      <span className="truncate font-medium">{domain}</span>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void removeException(domain)}
                        aria-label={`Remove exception for ${domain}`}
                        className="rounded-xs p-0.5 text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive disabled:opacity-50"
                      >
                        <Icon name="x" size={12} />
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-2 text-[10.5px] italic text-muted-foreground">No exceptions yet.</p>
              )}
              <form
                className="mt-2.5 flex gap-1.5"
                onSubmit={(e) => {
                  e.preventDefault()
                  void addException()
                }}
              >
                <input
                  type="text"
                  value={exceptionInput}
                  onChange={(e) => {
                    setExceptionInput(e.target.value)
                    if (exceptionError) setExceptionError(null)
                  }}
                  placeholder="example.com"
                  aria-label="Domain to allow"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  disabled={busy}
                  className={cn(
                    'h-8 min-w-0 flex-1 rounded-xs border bg-card px-2.5 text-[12px] placeholder:text-muted-foreground/60 focus:outline-none focus:ring-2 focus:ring-primary/25 disabled:opacity-60',
                    exceptionError ? 'border-[var(--destructive)]' : 'border-border focus:border-primary',
                  )}
                />
                <Button type="submit" size="sm" variant="secondary" disabled={busy || exceptionInput.trim() === ''}>
                  Allow
                </Button>
              </form>
              {exceptionError && (
                <p role="alert" className="mt-1.5 text-[10.5px] leading-relaxed text-destructive">
                  {exceptionError}
                </p>
              )}
            </div>
          )}
        </div>

        {/* Advanced lists */}
        <div className="border-t border-border pt-3">
          <button
            type="button"
            onClick={() => setListsOpen((v) => !v)}
            aria-expanded={listsOpen}
            aria-controls="advanced-lists-body"
            className="flex w-full items-center justify-between gap-2 text-left"
          >
            <span className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
              Advanced Lists
              {catalog.length > 0 && (
                <span className="ml-1.5 font-semibold normal-case tracking-normal text-primary">
                  {enabledCount}/{catalog.length} on
                </span>
              )}
            </span>
            <Icon
              name="chevron-down"
              size={14}
              className={cn('text-muted-foreground transition-transform', listsOpen && 'rotate-180')}
            />
          </button>
          {listsOpen && (
            <div
              id="advanced-lists-body"
              className="scrollbar-thin mt-2.5 max-h-80 space-y-3 overflow-y-auto rounded-xs border border-border bg-surface/50 p-2.5"
            >
              {catalog.length === 0 ? (
                <p className="text-[11px] text-muted-foreground">
                  {lists ? 'No filter lists are available.' : 'Loading filter lists…'}
                </p>
              ) : (
                Array.from(groupedLists.entries()).map(([cat, items]) => (
                  <div key={cat}>
                    <p className="text-[9.5px] font-bold uppercase tracking-widest text-muted-foreground">
                      {categoryLabel(cat)}
                    </p>
                    <ul className="mt-1.5 space-y-2">
                      {items.map((l) => {
                        const moduleOwner = moduleListOwner.get(l.id)
                        const checked = moduleOwner !== undefined || device.lists.includes(l.id)
                        return (
                          <li key={l.id} className="flex items-start justify-between gap-2.5">
                            <div className="min-w-0">
                              <span className="flex flex-wrap items-center gap-1.5 text-[11.5px] font-semibold leading-snug">
                                {l.name}
                                {l.audience === 'advanced' && (
                                  <Badge tone="warning" className="px-1 py-0 text-[9px]">
                                    Advanced
                                  </Badge>
                                )}
                              </span>
                              <span className="mt-0.5 block text-[10px] text-muted-foreground">
                                {l.domains.toLocaleString('en-US')} domains
                                {moduleOwner ? ` · Enabled by ${moduleOwner}` : ''}
                              </span>
                              {l.warning && checked && (
                                <span className="mt-0.5 block text-[10px] leading-snug text-[var(--warning)]">
                                  {l.warning}
                                </span>
                              )}
                            </div>
                            <Switch
                              checked={checked}
                              onChange={(next) => void toggleList(l.id, next)}
                              disabled={busy || moduleOwner !== undefined}
                              label={`${l.name} filter list`}
                            />
                          </li>
                        )
                      })}
                    </ul>
                  </div>
                ))
              )}
            </div>
          )}
        </div>

        {/* Custom rules */}
        <div className="border-t border-border pt-3">
          <button
            type="button"
            onClick={() => setRulesOpen((v) => !v)}
            aria-expanded={rulesOpen}
            aria-controls="custom-rules-body"
            className="flex w-full items-center justify-between gap-2 text-left"
          >
            <span className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground">
              Custom Rules
              {rulesDirty && <span className="ml-1.5 text-primary">(unsaved)</span>}
            </span>
            <Icon
              name="chevron-down"
              size={14}
              className={cn('text-muted-foreground transition-transform', rulesOpen && 'rotate-180')}
            />
          </button>
          {rulesOpen && (
            <div id="custom-rules-body" className="mt-2.5">
              <p className="text-[10.5px] leading-relaxed text-muted-foreground">
                One rule per line. <code className="text-foreground">||domain.com^</code> blocks a
                domain and its subdomains; <code className="text-foreground">@@||domain.com^</code>{' '}
                allows it. The most specific rule wins, and allow wins ties. Lines starting with #
                are comments.
              </p>
              <textarea
                value={rulesDraft}
                onChange={(e) => {
                  setRulesDraft(e.target.value)
                  if (rulesError) setRulesError(null)
                }}
                rows={6}
                spellCheck={false}
                autoCapitalize="none"
                autoCorrect="off"
                disabled={busy}
                aria-label="Custom rules"
                placeholder={'||ads.example.com^\n@@||good.example.com^'}
                className={cn(
                  'scrollbar-thin mt-2 w-full resize-y rounded-xs border bg-card px-2.5 py-2 text-[11.5px] leading-relaxed placeholder:text-muted-foreground/50 focus:outline-none focus:ring-2 focus:ring-primary/25 disabled:opacity-60',
                  rulesError || rulesTooMany
                    ? 'border-[var(--destructive)]'
                    : 'border-border focus:border-primary',
                )}
              />
              <div className="mt-1.5 flex items-center justify-between gap-2 text-[10px] text-muted-foreground">
                <span className={cn(rulesTooMany && 'font-semibold text-destructive')}>
                  {ruleCount} / {ruleLimit} rules
                </span>
                <span>Invalid rules are rejected with the line number</span>
              </div>
              {(rulesError || rulesTooMany) && (
                <p role="alert" className="mt-1.5 text-[10.5px] leading-relaxed text-destructive">
                  {rulesError ??
                    `Too many custom rules (${ruleCount} of ${ruleLimit}). Remove some and save again.`}
                </p>
              )}
              <div className="mt-2.5 flex gap-2">
                <Button
                  size="sm"
                  onClick={() => void saveRules()}
                  disabled={busy || !rulesDirty || rulesTooMany}
                >
                  Save rules
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setRulesDraft(device.custom_rules)
                    setRulesError(null)
                  }}
                  disabled={busy || !rulesDirty}
                >
                  Reset
                </Button>
              </div>
            </div>
          )}
        </div>
      </div>
    </Card>
  )
}
