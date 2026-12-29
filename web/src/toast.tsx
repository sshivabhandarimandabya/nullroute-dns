// Lightweight toast stack: no dependencies, auto-dismiss, aria-live polite.
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { cn } from './lib'
import { Icon } from './components/Icon'

export type ToastVariant = 'success' | 'error' | 'info'
type PushToast = (message: string, variant?: ToastVariant) => void

interface ToastItem {
  id: number
  message: string
  variant: ToastVariant
}

const ToastContext = createContext<PushToast>(() => {})

export function useToast(): PushToast {
  return useContext(ToastContext)
}

const VARIANT_STYLES: Record<ToastVariant, string> = {
  success: 'border-[color-mix(in_oklab,var(--success)_35%,var(--border))] text-foreground',
  error: 'border-[color-mix(in_oklab,var(--destructive)_45%,var(--border))] text-foreground',
  info: 'border-border text-foreground',
}

const VARIANT_ICON: Record<ToastVariant, 'check-circle' | 'alert' | 'info'> = {
  success: 'check-circle',
  error: 'alert',
  info: 'info',
}

const VARIANT_ICON_COLOR: Record<ToastVariant, string> = {
  success: 'text-[var(--success)]',
  error: 'text-[var(--destructive)]',
  info: 'text-[var(--primary)]',
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<ToastItem[]>([])
  const nextId = useRef(1)
  const timers = useRef(new Map<number, number>())

  const dismiss = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id))
    const timer = timers.current.get(id)
    if (timer) {
      window.clearTimeout(timer)
      timers.current.delete(id)
    }
  }, [])

  const push = useCallback<PushToast>(
    (message, variant = 'info') => {
      const id = nextId.current++
      setToasts((prev) => [...prev.slice(-3), { id, message, variant }])
      const timer = window.setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id))
        timers.current.delete(id)
      }, 3800)
      timers.current.set(id, timer)
    },
    [],
  )

  useEffect(() => {
    const map = timers.current
    return () => {
      for (const timer of map.values()) window.clearTimeout(timer)
      map.clear()
    }
  }, [])

  const value = useMemo(() => push, [push])

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div
        aria-live="polite"
        aria-atomic="false"
        className="pointer-events-none fixed inset-x-3 bottom-20 z-[80] flex flex-col items-stretch gap-2 sm:inset-x-auto sm:bottom-5 sm:right-5 sm:w-[360px] sm:items-end"
      >
        {toasts.map((t) => (
          <div
            key={t.id}
            role={t.variant === 'error' ? 'alert' : 'status'}
            className={cn(
              'animate-toast-in pointer-events-auto flex w-full items-start gap-2.5 rounded-xs border bg-card px-3.5 py-3 text-[12px] shadow-lg',
              VARIANT_STYLES[t.variant],
            )}
          >
            <Icon
              name={VARIANT_ICON[t.variant]}
              size={16}
              className={cn('mt-0.5 shrink-0', VARIANT_ICON_COLOR[t.variant])}
            />
            <p className="min-w-0 flex-1 break-words leading-relaxed">{t.message}</p>
            <button
              type="button"
              onClick={() => dismiss(t.id)}
              aria-label="Dismiss notification"
              className="-mr-1 -mt-0.5 rounded-xs p-1 text-muted-foreground transition-colors hover:bg-surface hover:text-foreground"
            >
              <Icon name="x" size={13} />
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}
