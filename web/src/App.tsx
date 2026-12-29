// App shell: routing, session restore, account creation/login/logout, and the
// landing → show-key → dashboard state machine.
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import type { ListsResponse, PolicyResponse, PublicConfig, SessionInfo } from './types'
import { ApiError, api, errorMessage, setAuthErrorHandler } from './api'
import {
  LS,
  clearPending,
  clearSession,
  formatDisplayToken,
  readLS,
  readPending,
  removeLS,
  savePending,
  saveSession,
  storedAccountId,
  storedToken,
  writeLS,
  type PendingCreate,
} from './lib'
import { NavContext, type NavigateFn } from './nav'
import { ThemeProvider } from './theme'
import { ToastProvider, useToast } from './toast'
import { Landing } from './components/Landing'
import { EnterKeyPage, ShowKeyPage } from './components/AuthPages'
import { PublicPage } from './components/PublicPages'
import { Dashboard } from './components/Dashboard'
import { Logo, Spinner } from './components/ui'

const PUBLIC_PATHS = ['/filters', '/privacy', '/terms'] as const
type PublicPath = (typeof PUBLIC_PATHS)[number]
type View = 'booting' | 'landing' | 'show-token' | 'enter-token' | 'dashboard'

function normalizePath(p: string): string {
  const clean = p.replace(/\/+$/, '')
  return clean === '' ? '/' : clean
}

function BootScreen() {
  return (
    <div className="relative flex min-h-dvh flex-col items-center justify-center gap-4 bg-background">
      <div
        aria-hidden="true"
        className="bg-grid mask-fade-center pointer-events-none absolute inset-0 opacity-60"
      />
      <div className="relative flex flex-col items-center gap-4">
        <Logo size="lg" />
        <p className="flex items-center gap-2 text-[12px] text-muted-foreground" role="status">
          <Spinner className="h-3.5 w-3.5" />
          Loading your session…
        </p>
      </div>
    </div>
  )
}

function Root() {
  const toast = useToast()
  const [path, setPath] = useState<string>(() => normalizePath(window.location.pathname))
  const [view, setView] = useState<View>('booting')
  const [session, setSession] = useState<SessionInfo | null>(null)
  const [pending, setPending] = useState<PendingCreate | null>(() => readPending())
  const [creating, setCreating] = useState(false)

  const [config, setConfig] = useState<PublicConfig | null>(null)
  const [policy, setPolicy] = useState<PolicyResponse | null>(null)
  const [lists, setLists] = useState<ListsResponse | null>(null)

  const expiredRef = useRef(false)
  const pathRef = useRef(path)
  pathRef.current = path

  // ── Routing ───────────────────────────────────────────────────────────────
  const navigate = useCallback<NavigateFn>(
    (to, opts) => {
      try {
        const url = new URL(to, window.location.origin)
        if (url.origin !== window.location.origin) {
          window.location.assign(url.toString())
          return
        }
        const nextPath = normalizePath(url.pathname)
        const target = nextPath + url.search + url.hash
        if (opts?.replace) window.history.replaceState({}, '', target)
        else window.history.pushState({}, '', target)
        const samePath = nextPath === pathRef.current
        setPath(nextPath)
        if (!samePath && !url.hash) window.scrollTo(0, 0)
      } catch {
        window.location.assign(to)
      }
    },
    [],
  )

  useEffect(() => {
    const onPop = () => setPath(normalizePath(window.location.pathname))
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])

  // Scroll to the anchor when landing on /#how etc. (including cross-page links).
  useEffect(() => {
    const hash = window.location.hash
    if (!hash) return
    const t = window.setTimeout(() => {
      document.getElementById(hash.slice(1))?.scrollIntoView({ behavior: 'smooth' })
    }, 60)
    return () => window.clearTimeout(t)
  }, [path, view])

  // ── Catalog (public metadata) ─────────────────────────────────────────────
  useEffect(() => {
    let alive = true
    void (async () => {
      const [c, p, l] = await Promise.allSettled([api.config(), api.policy(), api.lists()])
      if (!alive) return
      if (c.status === 'fulfilled') setConfig(c.value)
      if (p.status === 'fulfilled') setPolicy(p.value)
      if (l.status === 'fulfilled') setLists(l.value)
    })()
    return () => {
      alive = false
    }
  }, [])

  // ── Boot: restore session or pending signup ───────────────────────────────
  useEffect(() => {
    let alive = true
    const params = new URLSearchParams(window.location.search)
    const wantsLogin = params.get('login') === '1'
    const cleanQuery = () => {
      if (window.location.search) window.history.replaceState({}, '', window.location.pathname)
    }
    const stored = storedAccountId()
    const p = readPending()
    // A pending signup has a live server session but is not written to
    // localStorage until the key is confirmed. Restore the key page on reload
    // so a refresh never loses the only copy of the new account key.
    if (p) {
      setPending(p)
      setSession({ accountId: p.account_id, token: formatDisplayToken(p.token) })
      setView('show-token')
      cleanQuery()
      return
    }
    if (stored) {
      void (async () => {
        try {
          const devs = await api.devices(stored)
          if (!alive) return
          const safe = Array.isArray(devs) ? devs : []
          const storedProfile = readLS(LS.profile)
          const pid = storedProfile && safe.some((d) => d.id === storedProfile) ? storedProfile : safe[0]?.id ?? ''
          if (storedProfile && storedProfile !== pid) removeLS(LS.profile)
          expiredRef.current = false
          setSession({ accountId: stored, token: storedToken() })
          setView('dashboard')
          cleanQuery()
        } catch (e) {
          if (!alive) return
          const isAuth = e instanceof ApiError && (e.status === 401 || e.status === 403)
          if (isAuth) clearSession()
          setSession(null)
          setView(wantsLogin ? 'enter-token' : 'landing')
          cleanQuery()
          if (!isAuth) {
            toast('Could not reach the server to restore your session. Reload the page to try again.', 'error')
          }
        }
      })()
      return () => {
        alive = false
      }
    }
    setView(wantsLogin ? 'enter-token' : 'landing')
    cleanQuery()
    return () => {
      alive = false
    }
  }, [toast])

  // ── Global session-expiry handling ────────────────────────────────────────
  useEffect(() => {
    if (view !== 'dashboard' || !session) {
      setAuthErrorHandler(null)
      return
    }
    setAuthErrorHandler(() => {
      if (expiredRef.current) return
      expiredRef.current = true
      clearSession()
      setSession(null)
      setView('landing')
      window.history.replaceState({}, '', '/')
      setPath('/')
      toast('Your session expired. Enter your account key to sign in again.', 'error')
    })
    return () => setAuthErrorHandler(null)
  }, [view, session, toast])

  // ── Account lifecycle ─────────────────────────────────────────────────────
  const goHome = useCallback((replace = false) => {
    if (normalizePath(window.location.pathname) !== '/') {
      if (replace) window.history.replaceState({}, '', '/')
      else window.history.pushState({}, '', '/')
    } else if (window.location.search) {
      window.history.replaceState({}, '', '/')
    }
    setPath('/')
  }, [])

  const createAccount = useCallback(async () => {
    if (creating) return
    setCreating(true)
    try {
      const res = await api.createAccount()
      const p: PendingCreate = {
        account_id: res.account_id,
        device_id: res.device_id,
        profile_id: res.profile_id || res.device_id,
        token: res.token,
        created_at: res.created_at,
      }
      savePending(p)
      setPending(p)
      expiredRef.current = false
      setSession({ accountId: res.account_id, token: formatDisplayToken(res.token) })
      goHome(true)
      setView('show-token')
      window.scrollTo(0, 0)
    } catch (e) {
      toast(errorMessage(e), 'error')
    } finally {
      setCreating(false)
    }
  }, [creating, goHome, toast])

  const continueFromPending = useCallback(() => {
    const p = pending ?? readPending()
    if (!p) {
      setView('landing')
      return
    }
    saveSession(p.account_id, p.device_id, p.device_id, p.token)
    writeLS(LS.deviceCount, '1')
    writeLS(LS.setupSeen, 'false')
    clearPending()
    setPending(null)
    expiredRef.current = false
    setSession({ accountId: p.account_id, token: formatDisplayToken(p.token) })
    goHome(true)
    setView('dashboard')
    window.scrollTo(0, 0)
  }, [pending, goHome])

  const startOver = useCallback(() => {
    clearPending()
    setPending(null)
    clearSession()
    void api.logout().catch(() => undefined)
    setSession(null)
    setView('landing')
    goHome(true)
    window.scrollTo(0, 0)
  }, [goHome])

  const login = useCallback(
    async (key: string): Promise<string | null> => {
      try {
        const res = await api.auth(key)
        const list = Array.isArray(res.devices) ? res.devices : []
        const primary = res.primary_id || res.profile_id || list[0]?.id || ''
        saveSession(res.account_id, primary, res.primary_id || primary, key)
        writeLS(LS.deviceCount, String(list.length))
        clearPending()
        setPending(null)
        expiredRef.current = false
        setSession({ accountId: res.account_id, token: formatDisplayToken(key) })
        goHome(true)
        setView('dashboard')
        window.scrollTo(0, 0)
        return null
      } catch (e) {
        return errorMessage(e)
      }
    },
    [goHome],
  )

  const logout = useCallback(async () => {
    try {
      await api.logout()
    } catch {
      /* the local session is cleared regardless */
    }
    clearSession()
    clearPending()
    setPending(null)
    setSession(null)
    expiredRef.current = false
    setView('landing')
    goHome(true)
    window.scrollTo(0, 0)
  }, [goHome])

  const accountDeleted = useCallback(() => {
    clearSession()
    clearPending()
    setPending(null)
    setSession(null)
    expiredRef.current = false
    setView('landing')
    goHome(true)
    window.scrollTo(0, 0)
  }, [goHome])

  const openLogin = useCallback(() => {
    goHome(false)
    setView('enter-token')
    window.scrollTo(0, 0)
  }, [goHome])

  const backFromLogin = useCallback(() => {
    goHome(true)
    setView('landing')
    window.scrollTo(0, 0)
  }, [goHome])

  // ── Render ────────────────────────────────────────────────────────────────
  const publicPath = PUBLIC_PATHS.find((p) => p === path) as PublicPath | undefined
  const inApp = view === 'dashboard' && session !== null

  let content: ReactNode
  if (publicPath) {
    content = (
      <PublicPage
        path={publicPath.slice(1) as 'filters' | 'privacy' | 'terms'}
        config={config}
        lists={lists}
        inApp={inApp}
        onBack={() => navigate('/')}
        onLogin={openLogin}
        onGetStarted={() => void createAccount()}
        creating={creating}
      />
    )
  } else if (view === 'booting') {
    content = <BootScreen />
  } else if (view === 'show-token' && pending) {
    content = <ShowKeyPage pending={pending} onContinue={continueFromPending} onStartOver={startOver} />
  } else if (view === 'enter-token') {
    content = (
      <EnterKeyPage
        onLogin={login}
        onCreate={() => void createAccount()}
        creating={creating}
        onBack={backFromLogin}
      />
    )
  } else if (view === 'dashboard' && session) {
    content = (
      <Dashboard
        key={session.accountId}
        session={session}
        config={config}
        policy={policy}
        lists={lists}
        onLogout={() => void logout()}
        onAccountDeleted={accountDeleted}
      />
    )
  } else {
    content = (
      <Landing
        config={config}
        policy={policy}
        lists={lists}
        creating={creating}
        onGetStarted={() => void createAccount()}
        onLogin={openLogin}
      />
    )
  }

  return <NavContext.Provider value={navigate}>{content}</NavContext.Provider>
}

export default function App() {
  return (
    <ThemeProvider>
      <ToastProvider>
        <Root />
      </ToastProvider>
    </ThemeProvider>
  )
}
