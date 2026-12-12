/**
 * Full time zone list: the browser's built-in IANA zones (about 400).
 * Common cities have a name of their own (translated with t), the rest show the city from the zone id;
 * grouped by region and sorted by UTC offset within a group.
 * The city's name in both languages is a search keyword, whatever the UI language.
 */
import { CITIES } from '../i18n/zh/timezones'
import { isEn, locale, t } from './i18n'

type TimeZone = { id: string; city: string; name: string; offset: number; utc: string; region: string; keywords: string }

const CITY: Record<string, keyof typeof CITIES> = {
  'Asia/Shanghai': 'Beijing / Shanghai',
  'Asia/Urumqi': 'Urumqi',
  'Asia/Hong_Kong': 'Hong Kong',
  'Asia/Macau': 'Macau',
  'Asia/Taipei': 'Taipei',
  'Asia/Tokyo': 'Tokyo',
  'Asia/Seoul': 'Seoul',
  'Asia/Pyongyang': 'Pyongyang',
  'Asia/Singapore': 'Singapore',
  'Asia/Kuala_Lumpur': 'Kuala Lumpur',
  'Asia/Bangkok': 'Bangkok',
  'Asia/Ho_Chi_Minh': 'Ho Chi Minh City',
  'Asia/Saigon': 'Ho Chi Minh City',
  'Asia/Jakarta': 'Jakarta',
  'Asia/Manila': 'Manila',
  'Asia/Yangon': 'Yangon',
  'Asia/Rangoon': 'Yangon',
  'Asia/Phnom_Penh': 'Phnom Penh',
  'Asia/Vientiane': 'Vientiane',
  'Asia/Ulaanbaatar': 'Ulaanbaatar',
  'Asia/Kolkata': 'New Delhi / Mumbai',
  'Asia/Calcutta': 'New Delhi / Mumbai',
  'Asia/Kathmandu': 'Kathmandu',
  'Asia/Katmandu': 'Kathmandu',
  'Asia/Dhaka': 'Dhaka',
  'Asia/Karachi': 'Karachi',
  'Asia/Colombo': 'Colombo',
  'Asia/Tashkent': 'Tashkent',
  'Asia/Almaty': 'Almaty',
  'Asia/Kabul': 'Kabul',
  'Asia/Tehran': 'Tehran',
  'Asia/Dubai': 'Dubai',
  'Asia/Riyadh': 'Riyadh',
  'Asia/Qatar': 'Doha',
  'Asia/Baghdad': 'Baghdad',
  'Asia/Jerusalem': 'Jerusalem',
  'Asia/Beirut': 'Beirut',
  'Asia/Yekaterinburg': 'Yekaterinburg',
  'Asia/Novosibirsk': 'Novosibirsk',
  'Asia/Vladivostok': 'Vladivostok',
  'Europe/London': 'London',
  'Europe/Dublin': 'Dublin',
  'Europe/Lisbon': 'Lisbon',
  'Europe/Paris': 'Paris',
  'Europe/Berlin': 'Berlin',
  'Europe/Madrid': 'Madrid',
  'Europe/Rome': 'Rome',
  'Europe/Amsterdam': 'Amsterdam',
  'Europe/Brussels': 'Brussels',
  'Europe/Zurich': 'Zurich',
  'Europe/Vienna': 'Vienna',
  'Europe/Prague': 'Prague',
  'Europe/Warsaw': 'Warsaw',
  'Europe/Stockholm': 'Stockholm',
  'Europe/Oslo': 'Oslo',
  'Europe/Copenhagen': 'Copenhagen',
  'Europe/Helsinki': 'Helsinki',
  'Europe/Athens': 'Athens',
  'Europe/Istanbul': 'Istanbul',
  'Europe/Kiev': 'Kyiv',
  'Europe/Kyiv': 'Kyiv',
  'Europe/Moscow': 'Moscow',
  'America/New_York': 'New York',
  'America/Toronto': 'Toronto',
  'America/Chicago': 'Chicago',
  'America/Denver': 'Denver',
  'America/Phoenix': 'Phoenix',
  'America/Los_Angeles': 'Los Angeles',
  'America/Vancouver': 'Vancouver',
  'America/Anchorage': 'Anchorage',
  'America/Mexico_City': 'Mexico City',
  'America/Bogota': 'Bogotá',
  'America/Lima': 'Lima',
  'America/Santiago': 'Santiago',
  'America/Caracas': 'Caracas',
  'America/Sao_Paulo': 'São Paulo',
  'America/Argentina/Buenos_Aires': 'Buenos Aires',
  'America/Buenos_Aires': 'Buenos Aires',
  'America/Havana': 'Havana',
  'Pacific/Honolulu': 'Honolulu',
  'Pacific/Auckland': 'Auckland',
  'Pacific/Fiji': 'Fiji',
  'Pacific/Guam': 'Guam',
  'Australia/Sydney': 'Sydney',
  'Australia/Melbourne': 'Melbourne',
  'Australia/Brisbane': 'Brisbane',
  'Australia/Adelaide': 'Adelaide',
  'Australia/Perth': 'Perth',
  'Africa/Cairo': 'Cairo',
  'Africa/Johannesburg': 'Johannesburg',
  'Africa/Lagos': 'Lagos',
  'Africa/Nairobi': 'Nairobi',
  'Africa/Casablanca': 'Casablanca',
  'Africa/Addis_Ababa': 'Addis Ababa',
  UTC: 'Coordinated Universal Time',
}

const REGION: Record<string, string> = {
  Asia: t`Asia`,
  Europe: t`Europe`,
  America: t`Americas`,
  Africa: t`Africa`,
  Australia: t`Oceania`,
  Pacific: t`Pacific`,
  Atlantic: t`Atlantic`,
  Indian: t`Indian Ocean`,
  Antarctica: t`Antarctica`,
  Arctic: t`Arctic`,
}
const UNIVERSAL = t`General`
const REGION_ORDER = [UNIVERSAL, t`Asia`, t`Europe`, t`Americas`, t`Oceania`, t`Pacific`, t`Africa`, t`Atlantic`, t`Indian Ocean`, t`Antarctica`, t`Arctic`]

/** 'GMT+5:30' → 330 minutes */
function offsetOf(id: string, at: Date) {
  const part = new Intl.DateTimeFormat('en-US', { timeZone: id, timeZoneName: 'shortOffset' }).formatToParts(at).find((p) => p.type === 'timeZoneName')?.value ?? 'GMT'
  const m = /GMT([+-])(\d+)(?::(\d+))?/.exec(part)
  return m ? (m[1] === '-' ? -1 : 1) * (+m[2] * 60 + +(m[3] ?? 0)) : 0
}

const utcLabel = (min: number) => (min === 0 ? 'UTC' : `UTC${min > 0 ? '+' : '−'}${Math.floor(Math.abs(min) / 60)}${Math.abs(min) % 60 ? `:${String(Math.abs(min) % 60).padStart(2, '0')}` : ''}`)

function build(): TimeZone[] {
  const at = new Date()
  const ids = Intl.supportedValuesOf('timeZone').filter((id) => id.includes('/') && REGION[id.split('/')[0]])
  const generic = (id: string) => {
    const g = id === 'UTC' ? 'UTC' : (new Intl.DateTimeFormat(locale, { timeZone: id, timeZoneName: 'longGeneric' }).formatToParts(at).find((p) => p.type === 'timeZoneName')?.value ?? '')
    // without a name longGeneric falls back to 'GMT+08:00'; don't show that
    return /^GMT/.test(g) ? '' : g
  }
  const list = ['UTC', ...ids].map((id): TimeZone => {
    const offset = id === 'UTC' ? 0 : offsetOf(id, at)
    const en = CITY[id]
    const city = en ? t(en) : id.split('/').pop()!.replace(/_/g, ' ')
    const name = generic(id)
    const utc = utcLabel(offset)
    const region = id === 'UTC' ? UNIVERSAL : REGION[id.split('/')[0]]
    // the city is found by its name in the other language too
    const more = !en ? '' : isEn ? CITIES[en] : en
    return { id, city, name, offset, utc, region, keywords: `${city} ${name} ${id} ${utc} ${utc.replace('UTC', 'GMT')} ${more}`.toLowerCase() }
  })
  return list.sort((a, b) => REGION_ORDER.indexOf(a.region) - REGION_ORDER.indexOf(b.region) || a.offset - b.offset || a.city.localeCompare(b.city, locale))
}

let cache: TimeZone[] | null = null
/** Built on first use (about 400 entries), then reused */
export const timeZones = () => (cache ??= build())
