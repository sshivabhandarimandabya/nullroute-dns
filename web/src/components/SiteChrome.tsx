// Public site navigation and footer shared by the landing page and the
// standalone pages (/filters, /privacy, /terms).
import { useEffect, useRef, useState } from 'react'
import { Link } from '../nav'
import { cn } from '../lib'
import { Button, Logo, ThemeToggle } from './ui'
import { Icon } from './Icon'

const NAV_LINKS = [
  { label: 'How it works', href: '/#how' },
  { label: 'Filters', to: '/filters' },
  { label: 'Privacy', to: '/privacy' },
  { label: 'FAQ', href: '/#faq' },
]

export function SiteNav({
  inApp = false,
  creating = false,
  onLogin,
  onGetStarted,
  onBackToApp,
}: {
  inApp?: boolean
  creating?: boolean
  onLogin?: () => void
  onGetStarted?: () => void
  onBackToApp?: () => void
}) {
  const [menuOpen, setMenuOpen] = useState(false)
  const menuRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!menuOpen) return
    const onDocClick = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setMenuOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMenuOpen(false)
    }
    document.addEventListener('mousedown', onDocClick)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDocClick)
      document.removeEventListener('keydown', onKey)
    }
  }, [menuOpen])

  const close = () => setMenuOpen(false)

  return (
    <header className="sticky top-0 z-40 border-b border-border bg-background/85 backdrop-blur-md">
      <div className="mx-auto flex h-16 max-w-6xl items-center justify-between gap-3 px-4 sm:px-6">
        <Link
          to="/"
          onClick={close}
          className="rounded-xs transition-opacity hover:opacity-85"
          aria-label="NullRoute DNS home"
        >
          <Logo />
        </Link>

        <nav aria-label="Main" className="hidden items-center gap-6 md:flex">
          {NAV_LINKS.map((item) =>
            item.to ? (
              <Link
                key={item.label}
                to={item.to}
                className="text-[13px] text-muted-foreground transition-colors hover:text-foreground"
              >
                {item.label}
              </Link>
            ) : (
              <a
                key={item.label}
                href={item.href}
                className="text-[13px] text-muted-foreground transition-colors hover:text-foreground"
              >
                {item.label}
              </a>
            ),
          )}
        </nav>

        <div className="flex items-center gap-1.5 sm:gap-2" ref={menuRef}>
          <ThemeToggle />
          {inApp ? (
            <Button size="sm" variant="primary" onClick={onBackToApp}>
              <Icon name="arrow-left" size={14} />
              <span className="hidden sm:inline">Back to dashboard</span>
              <span className="sm:hidden">Dashboard</span>
            </Button>
          ) : (
            <>
              <Button variant="ghost" size="sm" onClick={onLogin} className="hidden sm:inline-flex">
                Sign in
              </Button>
              <Button size="sm" onClick={onGetStarted} loading={creating}>
                Get Started
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="md:hidden"
                aria-label={menuOpen ? 'Close menu' : 'Open menu'}
                aria-expanded={menuOpen}
                aria-controls="mobile-menu"
                onClick={() => setMenuOpen((v) => !v)}
              >
                <Icon name={menuOpen ? 'x' : 'menu'} size={18} />
              </Button>
            </>
          )}
        </div>
      </div>

      {menuOpen && !inApp && (
        <div
          id="mobile-menu"
          className="animate-fade-up border-t border-border bg-background px-4 pb-4 pt-3 md:hidden"
        >
          <nav aria-label="Mobile" className="flex flex-col">
            {NAV_LINKS.map((item) =>
              item.to ? (
                <Link
                  key={item.label}
                  to={item.to}
                  onClick={close}
                  className="rounded-xs px-2 py-2.5 text-[13px] text-foreground transition-colors hover:bg-surface"
                >
                  {item.label}
                </Link>
              ) : (
                <a
                  key={item.label}
                  href={item.href}
                  onClick={close}
                  className="rounded-xs px-2 py-2.5 text-[13px] text-foreground transition-colors hover:bg-surface"
                >
                  {item.label}
                </a>
              ),
            )}
            <button
              type="button"
              onClick={() => {
                close()
                onLogin?.()
              }}
              className="mt-1 flex items-center justify-between rounded-xs border border-border px-2 py-2.5 text-left text-[13px] font-semibold transition-colors hover:bg-surface"
            >
              Already have a key? Sign in
              <Icon name="arrow-right" size={14} />
            </button>
          </nav>
        </div>
      )}
    </header>
  )
}

export function SiteFooter({
  inApp = false,
  onLogin,
  onGetStarted,
  releaseRepo,
  className,
}: {
  inApp?: boolean
  onLogin?: () => void
  onGetStarted?: () => void
  releaseRepo?: string
  className?: string
}) {
  const year = new Date().getFullYear()
  const repo = releaseRepo && releaseRepo.trim() ? releaseRepo.trim() : 'your-org/nullroutedns'
  return (
    <footer className={cn('border-t border-border bg-surface/40', className)}>
      <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6 sm:py-12">
        <div className="grid gap-9 sm:grid-cols-2 lg:grid-cols-[1.6fr_1fr_1fr]">
          <div>
            <Link to="/" className="inline-flex rounded-xs" aria-label="NullRoute DNS home">
              <Logo />
            </Link>
            <p className="mt-3 max-w-sm text-[12px] leading-relaxed text-muted-foreground">
              DNS-level ad, tracker, and malware blocking for every device you own. Encrypted,
              fast, and private by design.
            </p>
            <p className="mt-4 inline-flex items-center gap-2 rounded-xs border border-border bg-card px-2.5 py-1.5 text-[11px] text-muted-foreground">
              <Icon name="shield-check" size={13} className="text-[var(--success)]" />
              No analytics. No third-party requests.
            </p>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-widest text-muted-foreground">
              Product
            </h2>
            <ul className="mt-3 space-y-2 text-[12px]">
              <li>
                <a href="/#how" className="text-muted-foreground transition-colors hover:text-foreground">
                  How it works
                </a>
              </li>
              <li>
                <Link to="/filters" className="text-muted-foreground transition-colors hover:text-foreground">
                  Filter catalog
                </Link>
              </li>
              <li>
                <a href="/#setup" className="text-muted-foreground transition-colors hover:text-foreground">
                  Setup guide
                </a>
              </li>
              <li>
                <a href="/#faq" className="text-muted-foreground transition-colors hover:text-foreground">
                  FAQ
                </a>
              </li>
              {!inApp && (
                <li>
                  <button
                    type="button"
                    onClick={onLogin}
                    className="text-left text-muted-foreground transition-colors hover:text-foreground"
                  >
                    Sign in with your key
                  </button>
                </li>
              )}
            </ul>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-widest text-muted-foreground">
              Project &amp; legal
            </h2>
            <ul className="mt-3 space-y-2 text-[12px]">
              <li>
                <a
                  href={`https://github.com/${repo}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1.5 text-muted-foreground transition-colors hover:text-foreground"
                >
                  Open-source client
                  <Icon name="external" size={12} />
                </a>
              </li>
              <li>
                <Link to="/privacy" className="text-muted-foreground transition-colors hover:text-foreground">
                  Privacy policy
                </Link>
              </li>
              <li>
                <Link to="/terms" className="text-muted-foreground transition-colors hover:text-foreground">
                  Terms of service
                </Link>
              </li>
              <li>
                <a
                  href="/#about"
                  className="text-muted-foreground transition-colors hover:text-foreground"
                >
                  About this project
                </a>
              </li>
            </ul>
          </div>
        </div>

        <div className="mt-9 flex flex-col gap-2 border-t border-border pt-5 text-[11px] text-muted-foreground sm:flex-row sm:items-center sm:justify-between">
          <p>© {year} NullRoute DNS. Independent project, not affiliated with any content blocker.</p>
          <p className="inline-flex items-center gap-1.5">
            <Icon name="lock" size={12} />
            Encrypted DNS · Built for privacy
          </p>
        </div>
        {!inApp && onGetStarted && (
          <div className="mt-5 sm:hidden">
            <Button onClick={onGetStarted} className="w-full" size="md">
              Get Started
              <Icon name="arrow-right" size={15} />
            </Button>
          </div>
        )}
      </div>
    </footer>
  )
}
