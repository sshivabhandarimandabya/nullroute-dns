// Inline SVG icon set (no icon library, no external requests). Every icon is a
// 24x24 stroke path; paths are simple and inherit currentColor.
import { cn } from '../lib'

export type IconName =
  | 'shield'
  | 'shield-check'
  | 'house'
  | 'home'
  | 'settings'
  | 'sun'
  | 'moon'
  | 'copy'
  | 'check'
  | 'x'
  | 'plus'
  | 'trash'
  | 'chevron-down'
  | 'chevron-right'
  | 'chevron-left'
  | 'arrow-right'
  | 'arrow-left'
  | 'search'
  | 'desktop'
  | 'laptop'
  | 'phone'
  | 'tablet'
  | 'tv'
  | 'console'
  | 'smile'
  | 'browser'
  | 'router'
  | 'secure'
  | 'other'
  | 'download'
  | 'upload'
  | 'refresh'
  | 'alert'
  | 'external'
  | 'key'
  | 'eye'
  | 'eye-off'
  | 'lock'
  | 'globe'
  | 'wifi'
  | 'menu'
  | 'sparkles'
  | 'zap'
  | 'loader'
  | 'file'
  | 'save'
  | 'log-out'
  | 'edit'
  | 'info'
  | 'check-circle'
  | 'x-circle'
  | 'apple'
  | 'android'
  | 'chrome'
  | 'flame'
  | 'windows'
  | 'terminal'
  | 'code'
  | 'database'
  | 'user'
  | 'filter'
  | 'activity'
  | 'bar-chart'
  | 'link'
  | 'clock'
  | 'layers'
  | 'mail'

const ICON_PATHS: Record<IconName, string[]> = {
  shield: ['M12 3l7 3v5.2c0 4.4-2.9 8-7 9.8-4.1-1.8-7-5.4-7-9.8V6l7-3z'],
  'shield-check': [
    'M12 3l7 3v5.2c0 4.4-2.9 8-7 9.8-4.1-1.8-7-5.4-7-9.8V6l7-3z',
    'M9 11.8l2.1 2.1 4-4.2',
  ],
  house: ['M3 10.8l9-7.3 9 7.3', 'M5.2 9.4V20h13.6V9.4', 'M9.8 20v-5.6h4.4V20'],
  home: ['M3 10.8l9-7.3 9 7.3', 'M5.2 9.4V20h13.6V9.4', 'M9.8 20v-5.6h4.4V20'],
  settings: [
    'M12 9a3 3 0 100 6 3 3 0 000-6z',
    'M12 5.5a6.5 6.5 0 100 13 6.5 6.5 0 000-13z',
    'M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M18.7 5.3l-1.4 1.4M6.7 17.3l-1.4 1.4',
  ],
  sun: [
    'M12 8a4 4 0 100 8 4 4 0 000-8z',
    'M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4',
  ],
  moon: ['M20.5 14.2A8.6 8.6 0 019.8 3.5a8.6 8.6 0 1010.7 10.7z'],
  copy: [
    'M9 9h10a1 1 0 011 1v10a1 1 0 01-1 1H9a1 1 0 01-1-1V10a1 1 0 011-1z',
    'M5 15H4a1 1 0 01-1-1V4a1 1 0 011-1h10a1 1 0 011 1v1',
  ],
  check: ['M4.5 12.5l5 5L20 6.5'],
  x: ['M6 6l12 12M18 6L6 18'],
  plus: ['M12 5v14M5 12h14'],
  trash: ['M4 7h16M9 7V4h6v3M6.5 7l.9 13h9.2l.9-13M10 11v5.5M14 11v5.5'],
  'chevron-down': ['M6 9l6 6 6-6'],
  'chevron-right': ['M9 6l6 6-6 6'],
  'chevron-left': ['M15 6l-6 6 6 6'],
  'arrow-right': ['M5 12h14M13 6l6 6-6 6'],
  'arrow-left': ['M19 12H5M11 6l-6 6 6 6'],
  search: ['M11 4a7 7 0 100 14 7 7 0 000-14z', 'M20 20l-4.2-4.2'],
  desktop: ['M5 4h14a2 2 0 012 2v9a2 2 0 01-2 2H5a2 2 0 01-2-2V6a2 2 0 012-2z', 'M8 21h8M12 17v4'],
  laptop: [
    'M5 5h14a1 1 0 011 1v9a1 1 0 01-1 1H5a1 1 0 01-1-1V6a1 1 0 011-1z',
    'M2 19h20l-1.5-3H3.5L2 19z',
  ],
  phone: [
    'M8 2.5h8A1.5 1.5 0 0117.5 4v16a1.5 1.5 0 01-1.5 1.5H8A1.5 1.5 0 016.5 20V4A1.5 1.5 0 018 2.5z',
    'M11 18h2',
  ],
  tablet: [
    'M6 3h12a1.5 1.5 0 011.5 1.5v15A1.5 1.5 0 0118 21H6a1.5 1.5 0 01-1.5-1.5v-15A1.5 1.5 0 016 3z',
    'M11 17.5h2',
  ],
  tv: [
    'M4 5h16a1.5 1.5 0 011.5 1.5v9A1.5 1.5 0 0120 17H4a1.5 1.5 0 01-1.5-1.5v-9A1.5 1.5 0 014 5z',
    'M8 21h8M12 17v4',
  ],
  console: [
    'M7 8h10a5 5 0 015 5v3a2.5 2.5 0 01-4.6 1.3L15.5 15h-7l-1.9 2.3A2.5 2.5 0 012 16v-3a5 5 0 015-5z',
    'M8 11v2M7 12h2',
    'M15.5 11.5h.01M17.5 13.5h.01',
  ],
  smile: [
    'M12 3a9 9 0 100 18 9 9 0 000-18z',
    'M8.5 14s1.3 2 3.5 2 3.5-2 3.5-2',
    'M9 9.5h.01M15 9.5h.01',
  ],
  browser: [
    'M5 4h14a2 2 0 012 2v12a2 2 0 01-2 2H5a2 2 0 01-2-2V6a2 2 0 012-2z',
    'M3 9h18',
    'M6.5 6.5h.01M9 6.5h.01',
  ],
  router: [
    'M5 13h14a2 2 0 012 2v3a2 2 0 01-2 2H5a2 2 0 01-2-2v-3a2 2 0 012-2z',
    'M7 16.5h.01M10 16.5h.01',
    'M12 13V9.5',
    'M8.6 6.2a5 5 0 016.8 0',
  ],
  secure: [
    'M6 11h12a1.5 1.5 0 011.5 1.5v7A1.5 1.5 0 0118 21H6a1.5 1.5 0 01-1.5-1.5v-7A1.5 1.5 0 016 11z',
    'M8.5 11V8a3.5 3.5 0 017 0v3',
    'M12 15v2.5',
  ],
  other: ['M5 12h.01M12 12h.01M19 12h.01'],
  download: ['M12 3v12M7 10l5 5 5-5M4 21h16'],
  upload: ['M12 21V9M7 14l5-5 5 5M4 3h16'],
  refresh: ['M20.5 12a8.5 8.5 0 11-2.5-6.1M20.5 3.5V9h-5.5'],
  alert: ['M12 3.5l9.5 17h-19l9.5-17z', 'M12 9.5v4.5M12 17h.01'],
  external: ['M14 4h6v6M20 4l-9 9M18 13.5V19a1 1 0 01-1 1H5a1 1 0 01-1-1V7a1 1 0 011-1h5.5'],
  key: ['M8 11a4 4 0 100 8 4 4 0 000-8z', 'M11 12l9-9M17 6l3 3M14 9l2 2'],
  eye: [
    'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z',
    'M12 9a3 3 0 100 6 3 3 0 000-6z',
  ],
  'eye-off': [
    'M3 3l18 18',
    'M10.6 5.7A9.8 9.8 0 0112 5.5c6 0 9.5 6.5 9.5 6.5a16.5 16.5 0 01-3.1 4.1M6.4 7.1C3.9 8.8 2.5 12 2.5 12S6 18.5 12 18.5c1.7 0 3.2-.5 4.5-1.2',
    'M9.9 9.9a3 3 0 004.2 4.2',
  ],
  lock: [
    'M6 11h12a1.5 1.5 0 011.5 1.5v7A1.5 1.5 0 0118 21H6a1.5 1.5 0 01-1.5-1.5v-7A1.5 1.5 0 016 11z',
    'M8.5 11V8a3.5 3.5 0 017 0v3',
    'M12 15v2.5',
  ],
  globe: [
    'M12 3a9 9 0 100 18 9 9 0 000-18z',
    'M3 12h18',
    'M12 3c2.8 3.3 2.8 14.7 0 18-2.8-3.3-2.8-14.7 0-18z',
  ],
  wifi: [
    'M2.5 9a14 14 0 0119 0',
    'M5.5 12.5a9.5 9.5 0 0113 0',
    'M8.7 16a5 5 0 016.6 0',
    'M12 19.5h.01',
  ],
  menu: ['M4 7h16M4 12h16M4 17h16'],
  sparkles: [
    'M11 3l1.7 4.6L17 9.3l-4.3 1.7L11 15.5l-1.7-4.5L5 9.3l4.3-1.7L11 3z',
    'M18.5 14.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8.8-2.2z',
  ],
  zap: ['M13 2.5L4.5 13.5H11l-1 8L18.5 10H12l1-7.5z'],
  loader: [
    'M12 2.5v4M12 17.5v4M4.9 4.9l2.8 2.8M16.3 16.3l2.8 2.8M2.5 12h4M17.5 12h4M4.9 19.1l2.8-2.8M16.3 7.7l2.8-2.8',
  ],
  file: [
    'M14 2.5H6.5a1 1 0 00-1 1v17a1 1 0 001 1h11a1 1 0 001-1V7.5l-4.5-5z',
    'M14 2.5v5h4.5',
  ],
  save: [
    'M19 21H5a1 1 0 01-1-1V4a1 1 0 011-1h11l4 4v13a1 1 0 01-1 1z',
    'M8 3v5h7V3M8 21v-7h8v7',
  ],
  'log-out': ['M9 21H5a1 1 0 01-1-1V4a1 1 0 011-1h4', 'M16 17l5-5-5-5', 'M21 12H9'],
  edit: ['M12 20h9', 'M16.5 3.5a2.1 2.1 0 013 3L8 18l-4 1 1-4L16.5 3.5z'],
  info: ['M12 3a9 9 0 100 18 9 9 0 000-18z', 'M12 11v5.5M12 7.8h.01'],
  'check-circle': [
    'M12 3a9 9 0 100 18 9 9 0 000-18z',
    'M8 12.2l2.8 2.8L16 9.5',
  ],
  'x-circle': ['M12 3a9 9 0 100 18 9 9 0 000-18z', 'M9 9l6 6M15 9l-6 6'],
  apple: [
    'M12 7c0-2 1.5-3.5 4-4 .1 2.4-1.4 4-4 4z',
    'M16.8 12.6c0-2.3 1.9-3.4 2-3.5-1.1-1.6-2.8-1.8-3.4-1.8-1.4-.1-2.8.9-3.5.9-.7 0-1.8-.9-3-.8-1.5 0-3 .9-3.8 2.3-1.6 2.8-.4 7 1.2 9.3.8 1.1 1.7 2.4 2.9 2.3 1.2 0 1.6-.7 3-.7s1.8.7 3 .7c1.2 0 2-1.1 2.8-2.2.9-1.3 1.2-2.5 1.3-2.6-.1 0-2.5-1-2.5-3.9z',
  ],
  android: [
    'M7 10h10v7a2 2 0 01-2 2H9a2 2 0 01-2-2v-7z',
    'M7 10a5 5 0 0110 0',
    'M8 5L6.5 3M16 5l1.5-2',
    'M10 8h.01M14 8h.01',
    'M4 11.5v4.5M20 11.5v4.5',
  ],
  chrome: [
    'M12 3a9 9 0 100 18 9 9 0 000-18z',
    'M12 9a3 3 0 100 6 3 3 0 000-6z',
    'M12 3v6M5.3 17.4l5.2-3M18.7 17.4l-5.2-3',
  ],
  flame: [
    'M12 22c4 0 7-2.8 7-6.8 0-2.6-1.6-4.3-3.1-6.2C14.5 7.4 13.3 5.5 13 2c-3 2.2-5 5.2-5 8.5 0 .9.2 1.7.5 2.5-1-.5-1.8-1.4-2.2-2.5C5.5 12 5 13.5 5 15.2 5 19.2 8 22 12 22z',
  ],
  windows: [
    'M4 5l7-1v7H4V5zM13 3.7L20 3v8h-7V3.7zM4 13h7v7l-7-1v-6zM13 13h7v8l-7-1v-7z',
  ],
  terminal: ['M4 17l6-5-6-5', 'M12 19h8'],
  code: ['M8 6l-6 6 6 6M16 6l6 6-6 6M13.5 4l-3 16'],
  database: [
    'M12 2.5c-4.4 0-8 1.2-8 2.8v13.4c0 1.6 3.6 2.8 8 2.8s8-1.2 8-2.8V5.3c0-1.6-3.6-2.8-8-2.8z',
    'M4 5.3c0 1.6 3.6 2.8 8 2.8s8-1.2 8-2.8M4 12c0 1.6 3.6 2.8 8 2.8s8-1.2 8-2.8',
  ],
  user: ['M12 4a4 4 0 100 8 4 4 0 000-8z', 'M4.5 21a7.5 7.5 0 0115 0'],
  filter: ['M3 5h18l-7 8v6l-4 2v-8L3 5z'],
  activity: ['M3 12h4l3-8 4 16 3-8h4'],
  'bar-chart': ['M5 20V10M11 20V4M17 20v-7M3 20h18'],
  link: [
    'M10 14a5 5 0 007.1 0l2.8-2.8a5 5 0 00-7.1-7.1L11 5.8',
    'M14 10a5 5 0 00-7.1 0L4.1 12.8a5 5 0 007.1 7.1L13 18.2',
  ],
  clock: ['M12 3a9 9 0 100 18 9 9 0 000-18z', 'M12 7v5.2l3.2 2'],
  layers: ['M12 3l9 5-9 5-9-5 9-5z', 'M3 12.5l9 5 9-5'],
  mail: [
    'M4 5h16a1.5 1.5 0 011.5 1.5v11A1.5 1.5 0 0120 19H4a1.5 1.5 0 01-1.5-1.5v-11A1.5 1.5 0 014 5z',
    'M3 7l9 6 9-6',
  ],
}

const DEVICE_ICON_MAP: Record<string, IconName> = {
  desktop: 'desktop',
  laptop: 'laptop',
  phone: 'phone',
  tablet: 'tablet',
  tv: 'tv',
  console: 'console',
  home: 'house',
  kids: 'smile',
  browser: 'browser',
  router: 'router',
  secure: 'secure',
  other: 'other',
}

export function Icon({
  name,
  size = 18,
  className,
  strokeWidth = 1.7,
}: {
  name: IconName
  size?: number
  className?: string
  strokeWidth?: number
}) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
      className={cn('shrink-0', className)}
    >
      {ICON_PATHS[name].map((d, i) => (
        <path key={i} d={d} />
      ))}
    </svg>
  )
}

export function DeviceIcon({
  icon,
  size = 18,
  className,
}: {
  icon: string
  size?: number
  className?: string
}) {
  return <Icon name={DEVICE_ICON_MAP[icon] ?? 'other'} size={size} className={className} />
}
