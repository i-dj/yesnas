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
  {
    id: 'dog',
    name: t`Dog`,
    bg: '#4E5B3A',
    art: (
      <>
        <path d="M12 22 C10 34 14 44 19 44 C22 36 22 26 18 20Z M52 22 C54 34 50 44 45 44 C42 36 42 26 46 20Z" fill="#8A5A3B" />
        <circle cx="32" cy="36" r="18" fill="#D9A46C" />
        <ellipse cx="32" cy="43" rx="8" ry="6" fill="#F1D6B3" />
        <circle cx="25" cy="33" r="2.6" fill={INK} />
        <circle cx="39" cy="33" r="2.6" fill={INK} />
        <ellipse cx="32" cy="40" rx="3.2" ry="2.3" fill={INK} />
        <path d="M29 44.5 q3 2.4 6 0" fill="none" stroke={INK} strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
  {
    id: 'pig',
    name: t`Pig`,
    bg: '#6B4A5E',
    art: (
      <>
        <path d="M14 26 L16 12 L27 20Z M50 26 L48 12 L37 20Z" fill="#E59BA8" />
        <circle cx="32" cy="36" r="19" fill="#F2B3BE" />
        <ellipse cx="32" cy="41" rx="8" ry="5.5" fill="#E58C9C" />
        <ellipse cx="29" cy="41" rx="1.5" ry="2" fill="#9E4A5A" />
        <ellipse cx="35" cy="41" rx="1.5" ry="2" fill="#9E4A5A" />
        <circle cx="24" cy="31" r="2.5" fill={INK} />
        <circle cx="40" cy="31" r="2.5" fill={INK} />
      </>
    ),
  },
  {
    id: 'koala',
    name: t`Koala`,
    bg: '#3E5A5E',
    art: (
      <>
        <circle cx="14" cy="24" r="9.5" fill="#9AA2AA" />
        <circle cx="50" cy="24" r="9.5" fill="#9AA2AA" />
        <circle cx="14" cy="24" r="5" fill="#E7DCE0" />
        <circle cx="50" cy="24" r="5" fill="#E7DCE0" />
        <circle cx="32" cy="36" r="18" fill="#B4BBC2" />
        <circle cx="25" cy="33" r="2.5" fill={INK} />
        <circle cx="39" cy="33" r="2.5" fill={INK} />
        <ellipse cx="32" cy="40" rx="4" ry="5.5" fill="#3A3D45" />
      </>
    ),
  },
  {
    id: 'tiger',
    name: t`Tiger`,
    bg: '#3B5560',
    art: (
      <>
        <circle cx="17" cy="20" r="6.5" fill="#E8883A" />
        <circle cx="47" cy="20" r="6.5" fill="#E8883A" />
        <circle cx="32" cy="36" r="19" fill="#F09A45" />
        <ellipse cx="32" cy="43" rx="9.5" ry="7" fill="#FBEBD8" />
        <path d="M32 17 v6 M26 18.5 l1.5 5 M38 18.5 l-1.5 5 M13.5 33 h6 M14 38 h5 M50.5 33 h-6 M50 38 h-5" stroke="#3A2A20" strokeWidth="2" strokeLinecap="round" />
        <circle cx="25" cy="32" r="2.5" fill={INK} />
        <circle cx="39" cy="32" r="2.5" fill={INK} />
        <path d="M30 39.5 h4 l-2 2.2z" fill={INK} />
        <path d="M28 43 q4 3.5 8 0" fill="none" stroke={INK} strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
  {
    id: 'monkey',
    name: t`Monkey`,
    bg: '#4A5A3E',
    art: (
      <>
        <circle cx="13" cy="34" r="7" fill="#8A5E44" />
        <circle cx="51" cy="34" r="7" fill="#8A5E44" />
        <circle cx="13" cy="34" r="3.5" fill="#E9C6A2" />
        <circle cx="51" cy="34" r="3.5" fill="#E9C6A2" />
        <circle cx="32" cy="35" r="19" fill="#8A5E44" />
        <path d="M32 30 C24 22 17 30 20 38 C22 46 27 50 32 50 C37 50 42 46 44 38 C47 30 40 22 32 30Z" fill="#E9C6A2" />
        <circle cx="26.5" cy="34" r="2.4" fill={INK} />
        <circle cx="37.5" cy="34" r="2.4" fill={INK} />
        <path d="M28 43 q4 3.5 8 0" fill="none" stroke={INK} strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
  {
    id: 'mouse',
    name: t`Mouse`,
    bg: '#3E4A6B',
    art: (
      <>
        <circle cx="15" cy="21" r="10" fill="#A9ADB8" />
        <circle cx="49" cy="21" r="10" fill="#A9ADB8" />
        <circle cx="15" cy="21" r="6" fill="#F0B8C2" />
        <circle cx="49" cy="21" r="6" fill="#F0B8C2" />
        <circle cx="32" cy="38" r="17" fill="#BFC3CC" />
        <circle cx="26" cy="36" r="2.4" fill={INK} />
        <circle cx="38" cy="36" r="2.4" fill={INK} />
        <circle cx="32" cy="42" r="2.4" fill="#E58C9C" />
        <path d="M18 41 h8 M18 45 l8-1.5 M46 41 h-8 M46 45 l-8-1.5" stroke={INK} strokeWidth="1.2" strokeLinecap="round" opacity=".5" />
      </>
    ),
  },
  {
    id: 'cow',
    name: t`Cow`,
    bg: '#3A5A4E',
    art: (
      <>
        <path d="M15 20 q-2 -7 3 -9 M49 20 q2 -7 -3 -9" fill="none" stroke="#E9DCC4" strokeWidth="3.5" strokeLinecap="round" />
        <ellipse cx="12" cy="29" rx="6" ry="3.5" fill="#F4F2EE" />
        <ellipse cx="52" cy="29" rx="6" ry="3.5" fill="#F4F2EE" />
        <circle cx="32" cy="34" r="18" fill="#F4F2EE" />
        <path d="M18 26 C20 20 27 19 29 24 C30 29 24 32 20 31Z" fill="#2E3036" />
        <ellipse cx="32" cy="45" rx="11" ry="7.5" fill="#F2B3BE" />
        <ellipse cx="28" cy="45" rx="1.6" ry="2" fill="#9E4A5A" />
        <ellipse cx="36" cy="45" rx="1.6" ry="2" fill="#9E4A5A" />
        <circle cx="25" cy="33" r="2.5" fill={INK} />
        <circle cx="39" cy="33" r="2.5" fill={INK} />
      </>
    ),
  },
  {
    id: 'chick',
    name: t`Chick`,
    bg: '#4A4A6B',
    art: (
      <>
        <path d="M30 16 q2 -6 4 0 q3 -5 4 1" fill="none" stroke="#F2C230" strokeWidth="2.5" strokeLinecap="round" />
        <circle cx="32" cy="36" r="19" fill="#F7D046" />
        <circle cx="25" cy="33" r="2.6" fill={INK} />
        <circle cx="39" cy="33" r="2.6" fill={INK} />
        <path d="M27.5 39 L36.5 39 L32 44Z" fill="#E8832E" />
        <circle cx="20" cy="41" r="3" fill="#F2A33A" opacity=".55" />
        <circle cx="44" cy="41" r="3" fill="#F2A33A" opacity=".55" />
      </>
    ),
  },
  {
    id: 'sheep',
    name: t`Sheep`,
    bg: '#3E4E5E',
    art: (
      <>
        <circle cx="20" cy="22" r="7" fill="#F4F2EE" />
        <circle cx="32" cy="18" r="8" fill="#F4F2EE" />
        <circle cx="44" cy="22" r="7" fill="#F4F2EE" />
        <ellipse cx="12" cy="34" rx="6" ry="3.5" fill="#3A3D45" />
        <ellipse cx="52" cy="34" rx="6" ry="3.5" fill="#3A3D45" />
        <ellipse cx="32" cy="38" rx="15" ry="16" fill="#3A3D45" />
        <circle cx="26" cy="35" r="2.6" fill="#F4F2EE" />
        <circle cx="38" cy="35" r="2.6" fill="#F4F2EE" />
        <path d="M28 44 q4 3 8 0" fill="none" stroke="#F4F2EE" strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
  {
    id: 'elephant',
    name: t`Elephant`,
    bg: '#5E3E4E',
    art: (
      <>
        <ellipse cx="13" cy="34" rx="10" ry="13" fill="#8E9BB0" />
        <ellipse cx="51" cy="34" rx="10" ry="13" fill="#8E9BB0" />
        <circle cx="32" cy="32" r="17" fill="#A7B3C6" />
        <path d="M28 38 C28 46 26 52 31 54 C35 55 36 51 34 48 C33 46 36 42 36 38Z" fill="#A7B3C6" />
        <circle cx="25" cy="30" r="2.5" fill={INK} />
        <circle cx="39" cy="30" r="2.5" fill={INK} />
        <circle cx="21" cy="36" r="2.6" fill="#E9A3B0" opacity=".6" />
        <circle cx="43" cy="36" r="2.6" fill="#E9A3B0" opacity=".6" />
      </>
    ),
  },
  {
    id: 'whale',
    name: t`Whale`,
    bg: '#2E3E5E',
    art: (
      <>
        <path d="M28 14 q-2 -5 -6 -4 M32 14 v-6 M36 14 q2 -5 6 -4" fill="none" stroke="#9FD3F0" strokeWidth="2.2" strokeLinecap="round" />
        <circle cx="32" cy="37" r="19" fill="#4F8FD0" />
        <path d="M15 42 C19 52 45 52 49 42 C44 45 20 45 15 42Z" fill="#DCEBF7" />
        <circle cx="25" cy="34" r="2.5" fill={INK} />
        <circle cx="39" cy="34" r="2.5" fill={INK} />
        <path d="M28 39.5 q4 3 8 0" fill="none" stroke={INK} strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
  {
    id: 'octopus',
    name: t`Octopus`,
    bg: '#4E3E6B',
    art: (
      <>
        <path d="M16 40 q-4 10 2 14 M24 46 q-2 8 2 10 M32 47 v10 M40 46 q2 8 -2 10 M48 40 q4 10 -2 14" fill="none" stroke="#E07A8E" strokeWidth="5" strokeLinecap="round" />
        <ellipse cx="32" cy="31" rx="18" ry="17" fill="#EC8FA0" />
        <circle cx="25" cy="32" r="2.6" fill={INK} />
        <circle cx="39" cy="32" r="2.6" fill={INK} />
        <path d="M28.5 38 q3.5 2.6 7 0" fill="none" stroke={INK} strokeWidth="1.8" strokeLinecap="round" />
      </>
    ),
  },
]

export const presetOf = (v?: string) => (v?.startsWith('preset:') ? PRESETS.find((p) => `preset:${p.id}` === v) : undefined)
