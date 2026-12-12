import type { ReactNode } from 'react'
import { t } from '../lib/i18n'

const INK = '#1b1c20'
const eyes = (y = 34, l = 25, r = 39, s = 2.6) => (
  <>
    <circle cx={l} cy={y} r={s} fill={INK} />
    <circle cx={r} cy={y} r={s} fill={INK} />
  </>
)
const smile = (y = 42) => <path d={`M28 ${y} q4 3.5 8 0`} fill="none" stroke={INK} strokeWidth="2" strokeLinecap="round" />

/** Built-in cartoon avatars: background color and drawing */
export const PRESETS: { id: string; name: string; bg: string; art: ReactNode }[] = [
  {
    id: 'cat',
    name: t`Cat`,
    bg: '#3B4A6B',
    art: (
      <>
        <path d="M13 30 L17 9 L29 19Z M51 30 L47 9 L35 19Z" fill="#F2C48D" />
        <circle cx="32" cy="36" r="19" fill="#F2C48D" />
        {eyes()}
        <path d="M30 39.5 h4 l-2 2.2z" fill={INK} />
        {smile(42)}
        <path d="M14 39 h8 M14 43 l8-1.5 M50 39 h-8 M50 43 l-8-1.5" stroke={INK} strokeWidth="1.2" strokeLinecap="round" opacity=".55" />
      </>
    ),
  },
  {
    id: 'bear',
    name: t`Bear`,
    bg: '#5A4A42',
    art: (
      <>
        <circle cx="17" cy="20" r="7.5" fill="#C08A5E" />
        <circle cx="47" cy="20" r="7.5" fill="#C08A5E" />
        <circle cx="17" cy="20" r="3.6" fill="#94643F" />
        <circle cx="47" cy="20" r="3.6" fill="#94643F" />
        <circle cx="32" cy="36" r="19" fill="#C08A5E" />
        <ellipse cx="32" cy="43" rx="8.5" ry="6.5" fill="#EBD0B0" />
        {eyes(33)}
        <ellipse cx="32" cy="40" rx="2.8" ry="2" fill={INK} />
        <path d="M29 44.5 q3 2.4 6 0" fill="none" stroke={INK} strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
  {
    id: 'rabbit',
    name: t`Rabbit`,
    bg: '#5B4B7A',
    art: (
      <>
        <ellipse cx="24" cy="15" rx="5" ry="12" fill="#F4F1EC" />
        <ellipse cx="40" cy="15" rx="5" ry="12" fill="#F4F1EC" />
        <ellipse cx="24" cy="16" rx="2.2" ry="8" fill="#F2B8C6" />
        <ellipse cx="40" cy="16" rx="2.2" ry="8" fill="#F2B8C6" />
        <circle cx="32" cy="38" r="18" fill="#F4F1EC" />
        {eyes(36)}
        <circle cx="21" cy="42" r="3" fill="#F2B8C6" opacity=".8" />
        <circle cx="43" cy="42" r="3" fill="#F2B8C6" opacity=".8" />
        <path d="M30 41 h4 l-2 2z" fill="#D9809A" />
        {smile(44)}
      </>
    ),
  },
  {
    id: 'fox',
    name: t`Fox`,
    bg: '#2F4A45',
    art: (
      <>
        <path d="M12 30 L15 8 L28 20Z M52 30 L49 8 L36 20Z" fill="#E8833A" />
        <path d="M15.5 25 L17 13 L24 20Z M48.5 25 L47 13 L40 20Z" fill="#3A2A22" opacity=".55" />
        <circle cx="32" cy="36" r="19" fill="#E8833A" />
        <path d="M13 37 Q22 40 32 50 Q42 40 51 37 Q48 55 32 55 Q16 55 13 37Z" fill="#FFF3E6" />
        {eyes(33)}
        <ellipse cx="32" cy="45" rx="2.6" ry="2" fill={INK} />
      </>
    ),
  },
  {
    id: 'panda',
    name: t`Panda`,
    bg: '#3E5C4A',
    art: (
      <>
        <circle cx="17" cy="20" r="7" fill={INK} />
        <circle cx="47" cy="20" r="7" fill={INK} />
        <circle cx="32" cy="36" r="19" fill="#F6F6F2" />
        <ellipse cx="24.5" cy="34" rx="4.6" ry="6" fill={INK} transform="rotate(-25 24.5 34)" />
        <ellipse cx="39.5" cy="34" rx="4.6" ry="6" fill={INK} transform="rotate(25 39.5 34)" />
        <circle cx="25" cy="33.5" r="1.6" fill="#fff" />
        <circle cx="39" cy="33.5" r="1.6" fill="#fff" />
        <ellipse cx="32" cy="41" rx="2.6" ry="1.9" fill={INK} />
        {smile(44)}
      </>
    ),
  },
  {
    id: 'frog',
    name: t`Frog`,
    bg: '#24476B',
    art: (
      <>
        <circle cx="22" cy="22" r="8.5" fill="#7CC47F" />
        <circle cx="42" cy="22" r="8.5" fill="#7CC47F" />
        <ellipse cx="32" cy="39" rx="21" ry="16" fill="#7CC47F" />
        <circle cx="22" cy="22" r="5" fill="#fff" />
        <circle cx="42" cy="22" r="5" fill="#fff" />
        <circle cx="23" cy="22.5" r="2.6" fill={INK} />
        <circle cx="41" cy="22.5" r="2.6" fill={INK} />
        <path d="M21 41 q11 9 22 0" fill="none" stroke={INK} strokeWidth="2.2" strokeLinecap="round" />
        <circle cx="18" cy="38" r="2.6" fill="#F2A3A3" opacity=".7" />
        <circle cx="46" cy="38" r="2.6" fill="#F2A3A3" opacity=".7" />
      </>
    ),
  },
  {
    id: 'penguin',
    name: t`Penguin`,
    bg: '#6B3B4A',
    art: (
      <>
        <circle cx="32" cy="35" r="21" fill="#2B2D33" />
        <path d="M32 26 C24 18 13 26 16 38 C18 48 26 53 32 53 C38 53 46 48 48 38 C51 26 40 18 32 26Z" fill="#F6F6F2" />
        {eyes(35, 25, 39, 2.4)}
        <path d="M27.5 40 L36.5 40 L32 45Z" fill="#F2A33A" />
      </>
    ),
  },
  {
    id: 'owl',
    name: t`Owl`,
    bg: '#4A5470',
    art: (
      <>
        <path d="M14 24 L16 10 L26 19Z M50 24 L48 10 L38 19Z" fill="#9C7A5B" />
        <circle cx="32" cy="36" r="19" fill="#9C7A5B" />
        <circle cx="24.5" cy="33" r="7.5" fill="#F4EBDD" />
        <circle cx="39.5" cy="33" r="7.5" fill="#F4EBDD" />
        <circle cx="24.5" cy="33" r="3.4" fill={INK} />
        <circle cx="39.5" cy="33" r="3.4" fill={INK} />
        <path d="M29.5 40 L34.5 40 L32 45Z" fill="#F2A33A" />
        <path d="M22 48 q3 2 6 0 M30 49 q2 1.6 4 0 M36 48 q3 2 6 0" fill="none" stroke="#7A5B40" strokeWidth="1.5" strokeLinecap="round" />
      </>
    ),
  },
]

export const presetOf = (v?: string) => (v?.startsWith('preset:') ? PRESETS.find((p) => `preset:${p.id}` === v) : undefined)
