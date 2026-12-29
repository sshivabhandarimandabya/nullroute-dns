// Shared UI primitives: buttons, badges, modal dialog with focus trap, switch,
// logo, copy button, theme toggle, and small display helpers.
import {
  useEffect,
  useId,
  useRef,
  useState,
  type ButtonHTMLAttributes,
  type HTMLAttributes,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { cn, copyText } from '../lib'
import { actionLabel, actionTone } from '../format'
import { useTheme } from '../theme'
import { useToast } from '../toast'
import { Icon } from './Icon'

// ── Button ──────────────────────────────────────────────────────────────────

export type ButtonVariant =
  | 'primary'
  | 'secondary'
  | 'outline'
  | 'ghost'
  | 'destructive'
  | 'destructive-outline'
export type ButtonSize = 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm'

const BTN_BASE =
  'inline-flex select-none items-center justify-center gap-2 whitespace-nowrap rounded-xs font-semibold transition-colors duration-150 disabled:cursor-not-allowed disabled:opacity-50'

const BTN_VARIANT: Record<ButtonVariant, string> = {
  primary: 'bg-primary text-primary-foreground shadow-sm hover:opacity-90',
  secondary: 'border border-border bg-card text-foreground hover:bg-surface',
  outline: 'border border-border bg-transparent text-foreground hover:bg-surface',
  ghost: 'text-muted-foreground hover:bg-surface hover:text-foreground',
  destructive: 'bg-destructive text-white hover:opacity-90 dark:text-background',
  'destructive-outline':
    'border border-[color-mix(in_oklab,var(--destructive)_45%,var(--border))] bg-transparent text-destructive hover:bg-destructive/10',
}

const BTN_SIZE: Record<ButtonSize, string> = {
  sm: 'h-8 px-3 text-[12px]',
  md: 'h-10 px-4 text-[13px]',
  lg: 'h-12 px-6 text-sm',
  icon: 'h-9 w-9',
  'icon-sm': 'h-8 w-8',
}

export function buttonClass(
  variant: ButtonVariant = 'primary',
  size: ButtonSize = 'md',
  className?: string,
): string {
  return cn(BTN_BASE, BTN_VARIANT[variant], BTN_SIZE[size], className)
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  loading?: boolean
}

export function Button({
  variant = 'primary',
  size = 'md',
  loading = false,
  className,
  children,
  disabled,
  type = 'button',
  ...rest
}: ButtonProps) {
  return (
    <button
      type={type}
      disabled={disabled || loading}
      className={buttonClass(variant, size, className)}
      {...rest}
    >
      {loading && <Spinner className="h-3.5 w-3.5" />}
      {children}
    </button>
  )
}

export function Spinner({ className, size }: { className?: string; size?: number }) {
  return <Icon name="loader" size={size ?? 16} className={cn('animate-spin', className)} />
}

export function Skeleton({ className, style }: { className?: string; style?: React.CSSProperties }) {
  return <div aria-hidden="true" style={style} className={cn('skeleton rounded-xs', className)} />
}

// ── Badge / Card / display helpers ──────────────────────────────────────────

export type BadgeTone = 'neutral' | 'primary' | 'success' | 'destructive' | 'warning' | 'outline'

const BADGE_TONE: Record<BadgeTone, string> = {
  neutral: 'border-border bg-surface text-muted-foreground',
  primary: 'border-[color-mix(in_oklab,var(--primary)_30%,transparent)] bg-primary/10 text-primary',
  success: 'border-[color-mix(in_oklab,var(--success)_30%,transparent)] bg-success/10 text-success',
  destructive:
    'border-[color-mix(in_oklab,var(--destructive)_30%,transparent)] bg-destructive/10 text-destructive',
  warning: 'border-[color-mix(in_oklab,var(--warning)_35%,transparent)] bg-warning/10 text-[var(--warning)]',
  outline: 'border-border bg-transparent text-foreground',
}

export function Badge({
  tone = 'neutral',
  className,
  children,
}: {
  tone?: BadgeTone
  className?: string
  children: ReactNode
}) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 whitespace-nowrap rounded-xs border px-1.5 py-0.5 text-[10px] font-semibold uppercase leading-4 tracking-wider',
        BADGE_TONE[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

export function Card({ className, children, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={cn('rounded-xs border border-border bg-card', className)} {...rest}>
      {children}
    </div>
  )
}

export function ActionBadge({ action, className }: { action: string; className?: string }) {
  return (
    <Badge tone={actionTone(action)} className={className}>
      {actionLabel(action)}
    </Badge>
  )
}

export function DomainAvatar({
  domain,
  action,
  className,
}: {
  domain: string
  action: string
  className?: string
}) {
  const letter = (domain.replace(/^[^a-z0-9]+/i, '')[0] ?? '?').toUpperCase()
  const blocked = action === 'blocked' || action === 'mixed'
  return (
    <span
      aria-hidden="true"
      className={cn(
        'inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-xs border text-[12px] font-bold',
        blocked
          ? 'border-[color-mix(in_oklab,var(--destructive)_28%,transparent)] bg-destructive/10 text-destructive'
          : 'border-border bg-surface text-muted-foreground',
        className,
      )}
    >
      {letter}
    </span>
  )
}

export function LiveDot({ className }: { className?: string }) {
  return <span aria-hidden="true" className={cn('live-dot', className)} />
}

// ── Logo & theme toggle ─────────────────────────────────────────────────────

export function LogoMark({ size = 28, className }: { size?: number; className?: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 32 32"
      aria-hidden="true"
      focusable="false"
      className={cn('shrink-0', className)}
    >
      <rect width="32" height="32" rx="7" fill="var(--primary)" />
      <path
        d="M6.5 22.5h6.2c3.4 0 3.4-13 6.8-13h3.3"
        fill="none"
        stroke="var(--primary-foreground)"
        strokeWidth="2.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="24.5" cy="22.5" r="3.4" fill="var(--primary-foreground)" />
      <path d="M22.2 24.8l4.6-4.6" stroke="var(--primary)" strokeWidth="1.9" strokeLinecap="round" />
    </svg>
  )
}

export function Logo({
  size = 'md',
  className,
  subtitle = true,
}: {
  size?: 'sm' | 'md' | 'lg'
  className?: string
  subtitle?: boolean
}) {
  const mark = size === 'sm' ? 24 : size === 'lg' ? 36 : 28
  const text = size === 'sm' ? 'text-[13px]' : size === 'lg' ? 'text-lg' : 'text-[15px]'
  return (
    <span className={cn('inline-flex select-none items-center gap-2', className)}>
      <LogoMark size={mark} />
      <span className={cn('font-bold leading-none tracking-tight', text)}>
        NullRoute
        {subtitle && <span className="font-semibold text-muted-foreground"> DNS</span>}
      </span>
    </span>
  )
}

export function ThemeToggle({ className }: { className?: string }) {
  const { resolved, toggle } = useTheme()
  const next = resolved === 'dark' ? 'light' : 'dark'
  return (
    <Button
      variant="ghost"
      size="icon"
      onClick={toggle}
      aria-label={`Switch to ${next} theme`}
      title={`Switch to ${next} theme`}
      className={className}
    >
      <Icon name={resolved === 'dark' ? 'sun' : 'moon'} size={17} />
    </Button>
  )
}

// ── Copy button ─────────────────────────────────────────────────────────────

export function CopyButton({
  text,
  label,
  iconOnly = false,
  size = 'sm',
  variant = 'outline',
  className,
  ariaLabel,
  disabled,
}: {
  text: string
  label?: string
  iconOnly?: boolean
  size?: ButtonSize
  variant?: ButtonVariant
  className?: string
  ariaLabel?: string
  disabled?: boolean
}) {
  const toast = useToast()
  const [copied, setCopied] = useState(false)
  const timer = useRef<number | null>(null)

  useEffect(
    () => () => {
      if (timer.current) window.clearTimeout(timer.current)
    },
    [],
  )

  async function handleCopy() {
    const ok = await copyText(text)
    if (!ok) {
      toast('Could not copy to clipboard. Select the text and copy it manually.', 'error')
      return
    }
    setCopied(true)
    if (timer.current) window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setCopied(false), 1600)
  }

  if (iconOnly) {
    return (
      <Button
        variant={variant}
        size="icon-sm"
        onClick={handleCopy}
        disabled={disabled}
        aria-label={ariaLabel ?? `Copy ${label ?? 'value'}`}
        title={copied ? 'Copied' : (ariaLabel ?? 'Copy')}
        className={className}
      >
        <Icon
          name={copied ? 'check' : 'copy'}
          size={14}
          className={copied ? 'text-[var(--success)]' : undefined}
        />
      </Button>
    )
  }

  return (
    <Button
      variant={variant}
      size={size}
      onClick={handleCopy}
      disabled={disabled}
      aria-label={ariaLabel ?? `Copy ${label ?? 'value'}`}
      className={className}
    >
      <Icon
        name={copied ? 'check' : 'copy'}
        size={14}
        className={copied ? 'text-[var(--success)]' : undefined}
      />
      {copied ? 'Copied' : (label ?? 'Copy')}
    </Button>
  )
}

// ── Switch ──────────────────────────────────────────────────────────────────

export function Switch({
  checked,
  onChange,
  disabled = false,
  label,
  id,
}: {
  checked: boolean
  onChange: (next: boolean) => void
  disabled?: boolean
  label: string
  id?: string
}) {
  return (
    <button
      type="button"
      id={id}
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cn(
        'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors duration-150 disabled:cursor-not-allowed disabled:opacity-50',
        checked ? 'border-primary bg-primary' : 'border-border bg-muted',
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
          checked
            ? 'translate-x-[18px] bg-primary-foreground'
            : 'translate-x-[2px] bg-muted-foreground',
        )}
      />
    </button>
  )
}

// ── Modal ───────────────────────────────────────────────────────────────────

const MODAL_SIZES = {
  sm: 'sm:max-w-md',
  md: 'sm:max-w-lg',
  lg: 'sm:max-w-2xl',
  xl: 'sm:max-w-3xl',
  full: 'sm:max-w-5xl',
} as const

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

export interface ModalProps {
  open: boolean
  onClose: () => void
  title: ReactNode
  description?: ReactNode
  children: ReactNode
  footer?: ReactNode
  size?: keyof typeof MODAL_SIZES
  bodyClassName?: string
  headerExtra?: ReactNode
}

export function Modal({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  size = 'md',
  bodyClassName,
  headerExtra,
}: ModalProps) {
  const panelRef = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const descId = useId()
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose

  useEffect(() => {
    if (!open) return
    const previouslyFocused = document.activeElement as HTMLElement | null
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'

    const focusTimer = window.setTimeout(() => {
      const root = panelRef.current
      if (!root) return
      const preferred = root.querySelector<HTMLElement>('[data-autofocus]')
      const first = root.querySelector<HTMLElement>(FOCUSABLE)
      ;(preferred ?? first ?? root).focus()
    }, 40)

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onCloseRef.current()
        return
      }
      if (e.key !== 'Tab') return
      const root = panelRef.current
      if (!root) return
      const active = document.activeElement as HTMLElement | null
      // A nested dialog (e.g. a confirm prompt) owns the keyboard while it is open.
      if (active && !root.contains(active) && active.closest('[role="dialog"]')) return
      const nodes = Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(
        (el) => el.offsetParent !== null || el === document.activeElement,
      )
      if (nodes.length === 0) {
        e.preventDefault()
        root.focus()
        return
      }
      const first = nodes[0]
      const last = nodes[nodes.length - 1]
      if (e.shiftKey) {
        if (active === first || !root.contains(active)) {
          e.preventDefault()
          last.focus()
        }
      } else if (active === last || !root.contains(active)) {
        e.preventDefault()
        first.focus()
      }
    }

    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      window.clearTimeout(focusTimer)
      document.removeEventListener('keydown', onKeyDown, true)
      document.body.style.overflow = previousOverflow
      previouslyFocused?.focus?.()
    }
  }, [open])

  if (!open) return null

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-end justify-center overflow-y-auto bg-black/55 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onCloseRef.current()
      }}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={description ? descId : undefined}
        tabIndex={-1}
        className={cn(
          'animate-fade-up relative flex max-h-[92dvh] w-full flex-col overflow-hidden rounded-t-lg border border-border bg-card shadow-2xl outline-none sm:my-auto sm:rounded-xs',
          MODAL_SIZES[size],
        )}
      >
        <div className="flex items-start justify-between gap-4 border-b border-border px-5 py-4">
          <div className="min-w-0">
            <h2 id={titleId} className="break-words text-[15px] font-bold leading-tight">
              {title}
            </h2>
            {description && (
              <div id={descId} className="mt-1 text-[12px] leading-relaxed text-muted-foreground">
                {description}
              </div>
            )}
            {headerExtra && <div className="mt-2">{headerExtra}</div>}
          </div>
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={() => onCloseRef.current()}
            aria-label="Close dialog"
            className="-mr-1.5 -mt-1"
          >
            <Icon name="x" size={16} />
          </Button>
        </div>
        <div className={cn('scrollbar-thin min-h-0 flex-1 overflow-y-auto px-5 py-4', bodyClassName)}>
          {children}
        </div>
        {footer && (
          <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border bg-surface/60 px-5 py-3.5">
            {footer}
          </div>
        )}
      </div>
    </div>,
    document.body,
  )
}

export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel = 'Confirm',
  cancelLabel = 'Cancel',
  tone = 'danger',
  loading = false,
  onConfirm,
  onClose,
  children,
}: {
  open: boolean
  title: string
  description?: ReactNode
  confirmLabel?: string
  cancelLabel?: string
  tone?: 'danger' | 'primary'
  loading?: boolean
  onConfirm: () => void
  onClose: () => void
  children?: ReactNode
}) {
  return (
    <Modal
      open={open}
      onClose={() => {
        if (!loading) onClose()
      }}
      title={title}
      description={description}
      size="sm"
      footer={
        <>
          <Button variant="secondary" size="sm" onClick={onClose} disabled={loading}>
            {cancelLabel}
          </Button>
          <Button
            variant={tone === 'danger' ? 'destructive' : 'primary'}
            size="sm"
            onClick={onConfirm}
            loading={loading}
            data-autofocus
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      {children ?? (
        <p className="text-[12px] leading-relaxed text-muted-foreground">
          This action cannot be undone.
        </p>
      )}
    </Modal>
  )
}
