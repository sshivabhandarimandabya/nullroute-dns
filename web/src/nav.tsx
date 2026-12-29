// Minimal History API router: a navigation function in context plus a Link
// component. The app has only four paths, so a router library would be overkill.
import { createContext, useContext, type AnchorHTMLAttributes, type MouseEvent } from 'react'

export type NavigateFn = (to: string, opts?: { replace?: boolean }) => void

export const NavContext = createContext<NavigateFn>(() => {
  window.location.assign('/')
})

export function useNavigate(): NavigateFn {
  return useContext(NavContext)
}

interface LinkProps extends AnchorHTMLAttributes<HTMLAnchorElement> {
  to: string
}

export function Link({ to, onClick, children, ...rest }: LinkProps) {
  const navigate = useNavigate()
  const handleClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    if (/^(https?:|mailto:|tel:)/i.test(to)) return
    e.preventDefault()
    onClick?.(e)
    navigate(to)
  }
  return (
    <a href={to} onClick={handleClick} {...rest}>
      {children}
    </a>
  )
}
