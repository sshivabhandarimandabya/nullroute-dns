// Full-screen account journeys: "Your Account Key" (after signup) and
// "Enter Your Account Key" (sign in). No email, no password, no recovery.
import { useEffect, useRef, useState, type ClipboardEvent, type KeyboardEvent } from 'react'
import {
  cn,
  downloadFile,
  formatDisplayToken,
  keyCandidateFromWords,
  type PendingCreate,
} from '../lib'
import { Badge, Button, Card, CopyButton, Logo, ThemeToggle } from './ui'
import { Icon } from './Icon'

function AuthShell({ children }: { children: React.ReactNode }) {
  return (
    <div className="relative flex min-h-dvh flex-col bg-background">
      <div
        aria-hidden="true"
        className="bg-grid mask-fade-center pointer-events-none absolute inset-0 opacity-60"
      />
      <header className="relative z-10 flex items-center justify-between px-4 py-4 sm:px-8">
        <Logo />
        <ThemeToggle />
      </header>
      <main className="relative z-10 flex flex-1 items-start justify-center px-4 pb-12 pt-4 sm:items-center sm:pt-0">
        <div className="w-full max-w-xl">{children}</div>
      </main>
      <footer className="relative z-10 px-4 py-5 text-center text-[11px] text-muted-foreground">
        No email. No password. No third-party tracking.
      </footer>
    </div>
  )
}

// ── Four-box account key input ──────────────────────────────────────────────

function KeyBoxes({
  values,
  onChange,
  invalid = false,
  autoFocus = false,
  label = 'Account key',
  disabled = false,
}: {
  values: string[]
  onChange: (next: string[]) => void
  invalid?: boolean
  autoFocus?: boolean
  label?: string
  disabled?: boolean
}) {
  const refs = useRef<Array<HTMLInputElement | null>>([])

  useEffect(() => {
    if (!autoFocus) return
    const firstEmpty = values.findIndex((v) => !v)
    const idx = firstEmpty === -1 ? 3 : firstEmpty
    refs.current[idx]?.focus()
    // Only on mount: intentionally not re-running when values change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  function focusBox(idx: number) {
    const el = refs.current[idx]
    if (!el) return
    el.focus()
    try {
      const len = el.value.length
      el.setSelectionRange(len, len)
    } catch {
      /* some browsers disallow setSelectionRange on certain inputs */
    }
  }

  /** Distribute pasted / multi-part text across the boxes. Returns null for a single token. */
  function applyParts(text: string, startIndex: number): { next: string[]; focusIndex: number } | null {
    const lower = text.trim().toLowerCase()
    if (!lower) return null
    const digitsOnly = /^[0-9\s-]+$/.test(lower)
    const digitCount = lower.replace(/\D/g, '').length
    if (digitsOnly && digitCount === 16) {
      const d = lower.replace(/\D/g, '')
      return { next: [d.slice(0, 4), d.slice(4, 8), d.slice(8, 12), d.slice(12, 16)], focusIndex: 3 }
    }
    const parts = lower
      .split(/[\s\-–—_,]+/)
      .map((p) => p.replace(/[^a-z0-9]/g, ''))
      .filter(Boolean)
    if (parts.length <= 1) return null
    const next = [...values]
    for (let k = 0; k < parts.length && startIndex + k < 4; k++) {
      next[startIndex + k] = parts[k].slice(0, 20)
    }
    return { next, focusIndex: Math.min(startIndex + parts.length, 3) }
  }

  function handleChange(i: number, raw: string) {
    const multi = applyParts(raw, i)
    if (multi) {
      onChange(multi.next)
      focusBox(multi.focusIndex)
      return
    }
    const val = raw.toLowerCase().replace(/[^a-z0-9]/g, '').slice(0, 20)
    const next = [...values]
    next[i] = val
    onChange(next)
    // Numeric keys are four groups of four digits: advance automatically.
    if (/^\d{4}$/.test(val) && i < 3) focusBox(i + 1)
  }

  function handlePaste(i: number, e: ClipboardEvent<HTMLInputElement>) {
    const text = e.clipboardData.getData('text')
    if (!text) return
    e.preventDefault()
    const multi = applyParts(text, i)
    if (multi) {
      onChange(multi.next)
      focusBox(multi.focusIndex)
      return
    }
    const single = text.trim().toLowerCase().replace(/[^a-z0-9]/g, '').slice(0, 20)
    const next = [...values]
    next[i] = single
    onChange(next)
    if (single && i < 3) focusBox(i + 1)
  }

  function handleKeyDown(i: number, e: KeyboardEvent<HTMLInputElement>) {
    const val = values[i] ?? ''
    if (e.key === ' ' || e.key === '-') {
      e.preventDefault()
      if (i < 3) focusBox(i + 1)
      return
    }
    if (e.key === 'Tab' && !e.shiftKey && val !== '' && i < 3) {
      e.preventDefault()
      focusBox(i + 1)
      return
    }
    if (e.key === 'Backspace' && val === '' && i > 0) {
      e.preventDefault()
      focusBox(i - 1)
      return
    }
    if (e.key === 'ArrowLeft' && i > 0 && e.currentTarget.selectionStart === 0) {
      e.preventDefault()
      focusBox(i - 1)
      return
    }
    if (e.key === 'ArrowRight' && i < 3 && e.currentTarget.selectionStart === val.length) {
      e.preventDefault()
      focusBox(i + 1)
    }
  }

  return (
    <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" role="group" aria-label={`${label}, four parts`}>
      {[0, 1, 2, 3].map((i) => (
        <input
          key={i}
          ref={(el) => {
            refs.current[i] = el
          }}
          value={values[i] ?? ''}
          onChange={(e) => handleChange(i, e.target.value)}
          onPaste={(e) => handlePaste(i, e)}
          onKeyDown={(e) => handleKeyDown(i, e)}
          onFocus={(e) => e.currentTarget.select()}
          type="text"
          autoComplete="off"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          maxLength={48}
          disabled={disabled}
          placeholder={i === 0 ? 'Word 1' : `Word ${i + 1}`}
          aria-label={`${label} part ${i + 1} of 4`}
          aria-invalid={invalid || undefined}
          className={cn(
            'h-14 w-full rounded-xs border bg-card px-2 text-center text-[15px] font-bold tracking-wide transition-colors placeholder:text-[11px] placeholder:font-normal placeholder:tracking-normal placeholder:text-muted-foreground/60 focus:outline-none focus-visible:outline-none focus:ring-2 disabled:opacity-60',
            invalid
              ? 'border-[var(--destructive)] focus:border-[var(--destructive)] focus:ring-[color-mix(in_oklab,var(--destructive)_25%,transparent)]'
              : 'border-border focus:border-primary focus:ring-[color-mix(in_oklab,var(--primary)_25%,transparent)]',
          )}
        />
      ))}
    </div>
  )
}

function ErrorLine({ children }: { children: React.ReactNode }) {
  return (
    <p role="alert" className="flex items-start gap-1.5 text-[12px] leading-relaxed text-destructive">
      <Icon name="alert" size={14} className="mt-0.5 shrink-0" />
      <span>{children}</span>
    </p>
  )
}

// ── Show Account Key ────────────────────────────────────────────────────────

export function ShowKeyPage({
  pending,
  onContinue,
  onStartOver,
}: {
  pending: PendingCreate
  onContinue: () => void
  onStartOver: () => void
}) {
  const [words, setWords] = useState(['', '', '', ''])
  const [checked, setChecked] = useState(false)

  const canonical = pending.token.toLowerCase()
  const isNumeric = /^\d{16}$/.test(canonical)
  const display = formatDisplayToken(canonical)
  const tiles = display.split(' - ')
  const candidate = keyCandidateFromWords(words)
  const complete = words.every((w) => w.trim() !== '')
  const match = candidate !== null && candidate === canonical
  const showError = complete && !match
  const canContinue = match && checked

  function saveKeyFile() {
    const signInUrl = `${window.location.origin}/?login=1`
    const content = [
      'NullRoute DNS — Account Key',
      '============================',
      '',
      `Key:        ${display}`,
      `Sign in:    ${signInUrl}`,
      `Created:    ${new Date(pending.created_at * 1000).toISOString()}`,
      '',
      'This key is the only way to sign in to your account. There is no',
      'password reset and no email recovery. Anyone who has this key can',
      'control your device profiles, filter lists, and view recent queries.',
      '',
      'Keep this file somewhere safe and private.',
      '',
    ].join('\n')
    downloadFile('nullroute-account-key.txt', content)
  }

  return (
    <AuthShell>
      <Card className="p-6 shadow-sm sm:p-8">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex h-9 w-9 items-center justify-center rounded-xs border border-border bg-surface text-primary">
            <Icon name="key" size={18} />
          </span>
          <Badge tone="success">Account created</Badge>
        </div>

        <h1 className="mt-4 text-2xl font-extrabold tracking-tight">Your Account Key</h1>
        <p className="mt-2 text-[12.5px] leading-relaxed text-muted-foreground">
          This key is the only way to sign in to your account. There is no email or password, and
          we cannot recover it for you.
        </p>

        <div className="mt-5 grid grid-cols-2 gap-2 sm:grid-cols-4" aria-label="Your account key">
          {tiles.map((word, i) => (
            <div key={i} className="rounded-xs border border-border bg-surface px-2 py-2.5 text-center">
              <span className="block text-[9px] font-bold uppercase tracking-widest text-muted-foreground">
                {isNumeric ? `Part ${i + 1}` : `Word ${i + 1}`}
              </span>
              <span className="mt-0.5 block break-all text-[14px] font-bold leading-snug sm:text-[15px]">
                {word}
              </span>
            </div>
          ))}
        </div>

        <div className="mt-3 flex flex-col gap-2 sm:flex-row">
          <CopyButton
            text={canonical}
            label="Copy key"
            variant="primary"
            size="md"
            className="w-full sm:flex-1"
            ariaLabel="Copy account key"
          />
          <Button variant="secondary" size="md" onClick={saveKeyFile} className="w-full sm:flex-1">
            <Icon name="download" size={15} />
            Save as file
          </Button>
        </div>

        <p className="mt-3 flex items-start gap-2 rounded-xs border border-border bg-surface px-3 py-2.5 text-[11.5px] leading-relaxed text-muted-foreground">
          <Icon name="alert" size={14} className="mt-0.5 shrink-0 text-[var(--warning)]" />
          Treat it like a password. Store it in a password manager or print the file. We only keep
          a one-way hash of the key.
        </p>

        <div className="my-6 h-px bg-border" />

        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (canContinue) onContinue()
          }}
        >
          <h2 className="text-sm font-bold">Confirm you saved it</h2>
          <p className="mt-1 text-[12px] leading-relaxed text-muted-foreground">
            {isNumeric
              ? 'Enter the four groups of digits in order to continue.'
              : 'Enter the four words in order to continue.'}
          </p>

          <div className="mt-3">
            <KeyBoxes
              values={words}
              onChange={(next) => setWords(next)}
              invalid={showError}
              label="Confirm account key"
            />
          </div>

          <div className="mt-2 min-h-[22px]">
            {showError && (
              <ErrorLine>
                {candidate === null
                  ? 'Use letters and numbers only. Check each word and try again.'
                  : "That doesn't match your key. Check each word and try again."}
              </ErrorLine>
            )}
          </div>

          <label htmlFor="confirm-saved" className="mt-2 flex cursor-pointer items-start gap-2.5 text-[12.5px]">
            <input
              id="confirm-saved"
              type="checkbox"
              checked={checked}
              onChange={(e) => setChecked(e.target.checked)}
              className="mt-0.5 h-4 w-4 shrink-0 cursor-pointer rounded-xs"
            />
            <span>I saved my account key somewhere safe.</span>
          </label>

          <Button type="submit" size="md" className="mt-5 w-full" disabled={!canContinue}>
            Continue to Dashboard
            <Icon name="arrow-right" size={15} />
          </Button>
        </form>

        <div className="mt-4 text-center">
          <button
            type="button"
            onClick={onStartOver}
            className="text-[11.5px] text-muted-foreground underline decoration-border underline-offset-4 transition-colors hover:text-foreground"
          >
            Start over with a different account
          </button>
        </div>
      </Card>
    </AuthShell>
  )
}

// ── Enter Account Key (login) ───────────────────────────────────────────────

export function EnterKeyPage({
  onLogin,
  onCreate,
  creating,
  onBack,
}: {
  onLogin: (key: string) => Promise<string | null>
  onCreate: () => void
  creating: boolean
  onBack: () => void
}) {
  const [words, setWords] = useState(['', '', '', ''])
  const [error, setError] = useState<string | null>(null)
  const [invalid, setInvalid] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  async function handleSubmit() {
    if (submitting) return
    const candidate = keyCandidateFromWords(words)
    if (!candidate) {
      setInvalid(true)
      setError('Enter all four words of your account key.')
      return
    }
    setInvalid(false)
    setError(null)
    setSubmitting(true)
    const err = await onLogin(candidate)
    setSubmitting(false)
    if (err) {
      setInvalid(true)
      setError(err)
    }
  }

  return (
    <AuthShell>
      <Card className="p-6 shadow-sm sm:p-8">
        <span className="inline-flex h-9 w-9 items-center justify-center rounded-xs border border-border bg-surface text-primary">
          <Icon name="key" size={18} />
        </span>
        <h1 className="mt-4 text-2xl font-extrabold tracking-tight">Enter Your Account Key</h1>
        <p className="mt-2 text-[12.5px] leading-relaxed text-muted-foreground">
          Sign in with the four-word key you saved when you created your account. No email, no
          password.
        </p>

        <form
          className="mt-5"
          onSubmit={(e) => {
            e.preventDefault()
            void handleSubmit()
          }}
        >
          <KeyBoxes
            values={words}
            onChange={(next) => {
              setWords(next)
              if (error) {
                setError(null)
                setInvalid(false)
              }
            }}
            invalid={invalid}
            autoFocus
            label="Account key"
            disabled={submitting}
          />

          <div className="mt-2 min-h-[22px]">{error && <ErrorLine>{error}</ErrorLine>}</div>

          <Button type="submit" size="md" className="mt-3 w-full" loading={submitting}>
            Continue
            <Icon name="arrow-right" size={15} />
          </Button>
        </form>

        <div className="my-5 flex items-center gap-3 text-[10px] font-semibold uppercase tracking-widest text-muted-foreground">
          <span className="h-px flex-1 bg-border" />
          or
          <span className="h-px flex-1 bg-border" />
        </div>

        <Button variant="secondary" size="md" className="w-full" onClick={onCreate} loading={creating} disabled={submitting}>
          Create a New Account
        </Button>

        <p className="mt-4 text-center text-[11.5px] leading-relaxed text-muted-foreground">
          Lost your key? Without it an account cannot be recovered — create a new account instead.
        </p>

        <div className="mt-5 text-center">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1.5 text-[12px] text-muted-foreground underline decoration-border underline-offset-4 transition-colors hover:text-foreground"
          >
            <Icon name="arrow-left" size={13} />
            Back to home
          </button>
        </div>
      </Card>
    </AuthShell>
  )
}

