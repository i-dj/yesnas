import { t } from './i18n'

/** Generate a QR code: fixed version 5, error correction L (37×37, up to 106 bytes), enough for a two-step verification secret. Returns the black/white of each row */
export function qr(text: string): boolean[][] {
  const bytes = [...new TextEncoder().encode(text)]
  if (bytes.length > MAX) throw new Error(t`Too long`)

  // data: 4-bit mode, 8-bit length, content, terminator, then padding
  const bits: number[] = []
  const push = (v: number, n: number) => {
    for (let i = n - 1; i >= 0; i--) bits.push((v >> i) & 1)
  }
  push(4, 4)
  push(bytes.length, 8)
  bytes.forEach((b) => push(b, 8))
  push(0, 4)
  const data: number[] = []
  for (let i = 0; i < bits.length; i += 8)
    data.push(
      parseInt(
        bits
          .slice(i, i + 8)
          .join('')
          .padEnd(8, '0'),
        2,
      ),
    )
  for (let pad = 0xec; data.length < DATA; pad ^= 0xec ^ 0x11) data.push(pad)
  const all = [...data, ...check(data)]

  const m = Array.from({ length: N }, () => Array<boolean>(N).fill(false))
  const fixed = m.map((r) => [...r])
  const set = (x: number, y: number, on: boolean) => {
    if (x < 0 || y < 0 || x >= N || y >= N) return
    m[y][x] = on
    fixed[y][x] = true
  }
  for (let i = 0; i < N; i++) {
    set(i, 6, i % 2 === 0)
    set(6, i, i % 2 === 0)
  }
  // three corners and the small square at bottom right
  const square = (cx: number, cy: number, r: number, light: number[]) => {
    for (let dy = -r; dy <= r; dy++) for (let dx = -r; dx <= r; dx++) set(cx + dx, cy + dy, !light.includes(Math.max(Math.abs(dx), Math.abs(dy))))
  }
  square(3, 3, 4, [2, 4])
  square(N - 4, 3, 4, [2, 4])
  square(3, N - 4, 4, [2, 4])
  square(N - 7, N - 7, 2, [1])
  // format: error correction L, mask 0
  for (let i = 0; i < 15; i++) {
    const on = ((FORMAT >> i) & 1) === 1
    set(8, i < 6 ? i : i < 8 ? i + 1 : N - 15 + i, on)
    set(i < 8 ? N - 1 - i : i < 9 ? 7 : 14 - i, 8, on)
  }
  set(8, N - 8, true)

  // start from the bottom right, two columns at a time, going up and down
  let k = 0
  for (let right = N - 1; right > 0; right -= 2) {
    if (right === 6) right = 5
    const up = ((right + 1) & 2) === 0
    for (let v = 0; v < N; v++)
      for (const x of [right, right - 1]) {
        const y = up ? N - 1 - v : v
        if (fixed[y][x]) continue
        const on = k < all.length * 8 && ((all[k >> 3] >> (7 - (k & 7))) & 1) === 1
        k++
        m[y][x] = on !== ((x + y) % 2 === 0)
      }
  }
  return m
}

const N = 37
const DATA = 108
const CHECK = 26
const MAX = 106
const FORMAT = 0b111011111000100

const mul = (a: number, b: number) => {
  let r = 0
  for (let i = 7; i >= 0; i--) r = (r << 1) ^ ((r >> 7) * 0x11d) ^ (((b >> i) & 1) * a)
  return r
}

/** Error correction code (Reed–Solomon) */
function check(data: number[]) {
  const gen = [...Array<number>(CHECK - 1).fill(0), 1]
  for (let i = 0, root = 1; i < CHECK; i++, root = mul(root, 2)) for (let j = 0; j < CHECK; j++) gen[j] = mul(gen[j], root) ^ (gen[j + 1] ?? 0)
  const out = Array<number>(CHECK).fill(0)
  for (const b of data) {
    const f = b ^ out.shift()!
    out.push(0)
    gen.forEach((g, i) => (out[i] ^= mul(g, f)))
  }
  return out
}
