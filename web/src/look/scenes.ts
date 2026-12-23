// SPDX-License-Identifier: AGPL-3.0-or-later

// Banners drawn from numbers. Original artwork: they hint at a kind of
// game and copy nothing from one. The names are also in the server's
// internal/controller/templates/look.go.

export const banners = ['hills', 'islands', 'jungle', 'mountains', 'circuit', 'city', 'hearth', 'snow'] as const
export type BannerName = (typeof banners)[number]

const W = 1200
const H = 300

/** The same "random" numbers every time. */
const rnd = (s: number) => () => (
  (s = (Math.imul(s ^ (s >>> 15), 1 | s) + 0x6d2b79f5) | 0),
  ((s ^ (s >>> 14)) >>> 0) / 4294967296
)
type R = () => number
const n = (v: number) => v.toFixed(1)
const many = (count: number, f: (i: number) => string) => Array.from({ length: count }, (_, i) => f(i)).join('')

const sky = (...stops: string[]) =>
  `<defs><linearGradient id="s" x2="0" y2="1">${stops
    .map((c, i) => `<stop offset="${i / (stops.length - 1)}" stop-color="${c}"/>`)
    .join('')}</linearGradient></defs><rect width="${W}" height="${H}" fill="url(#s)"/>`
const glow = (x: number, y: number, r: number, color: string, strength = 0.8) =>
  `<defs><radialGradient id="g${x}"><stop stop-color="${color}" stop-opacity="${strength}"/><stop offset="1" stop-color="${color}" stop-opacity="0"/></radialGradient></defs><circle cx="${x}" cy="${y}" r="${r}" fill="url(#g${x})"/>`
const disc = (x: number, y: number, r: number, fill: string) =>
  `<circle cx="${n(x)}" cy="${n(y)}" r="${n(r)}" fill="${fill}"/>`

/** A soft line of hills, as a function of x. */
const wave = (r: R, base: number, amp: number) => {
  const a = r() * 7
  const b = r() * 7
  const f = 0.004 + r() * 0.003
  return (x: number) => base + Math.sin(x * f + a) * amp + Math.sin(x * f * 2.3 + b) * amp * 0.4
}
const land = (y: (x: number) => number, fill: string) =>
  `<path d="M0 ${H}${many(61, (i) => `L${i * 20} ${n(y(i * 20))}`)}L${W} ${H}Z" fill="${fill}"/>`
const peaks = (r: R, base: number, amp: number, step: number, fill: string) => {
  let d = `M-40 ${H}`
  for (let x = -40, up = false; x <= W + step; x += step * (0.6 + r() * 0.7), up = !up)
    d += `L${n(x)} ${n(base - (up ? amp * (0.6 + r() * 0.6) : -amp * r() * 0.2))}`
  return `<path d="${d}L${W + 40} ${H}Z" fill="${fill}"/>`
}
const roundTree = (x: number, y: number, s: number, leaf: string, trunk: string) =>
  `<path d="M${n(x)} ${n(y)}v${n(-s)}" stroke="${trunk}" stroke-width="${n(s * 0.16)}"/>` +
  disc(x, y - s * 1.2, s * 0.55, leaf) +
  disc(x - s * 0.4, y - s * 0.95, s * 0.4, leaf) +
  disc(x + s * 0.4, y - s * 0.95, s * 0.4, leaf)
const pine = (x: number, y: number, s: number, fill: string, top = '') =>
  many(3, (i) => {
    const w = s * (0.52 - i * 0.12)
    const b = y - s * (0.12 + i * 0.36)
    const tri = (k: number) =>
      `M${n(x - w * k)} ${n(b - (1 - k) * s * 0.55)}L${n(x)} ${n(b - s * 0.55)}L${n(x + w * k)} ${n(b - (1 - k) * s * 0.55)}Z`
    return `<path d="${tri(1)}" fill="${fill}"/>` + (top && `<path d="${tri(0.45)}" fill="${top}"/>`)
  })
const cloud = (x: number, y: number, s: number, o: number) =>
  `<g fill="#fff" opacity="${o}"><rect x="${x}" y="${y}" width="${s * 3}" height="${s * 0.7}" rx="${s * 0.35}"/>${disc(x + s, y, s * 0.6, '#fff')}${disc(x + s * 1.9, y + s * 0.1, s * 0.45, '#fff')}</g>`
const stars = (r: R, count: number, maxY: number) =>
  many(
    count,
    () =>
      `<circle cx="${n(r() * W)}" cy="${n(r() * maxY)}" r="${n(0.6 + r() * 1.3)}" fill="#fff" opacity="${n(0.3 + r() * 0.6)}"/>`,
  )

const draw: Record<BannerName, () => string> = {
  hills() {
    const r = rnd(5)
    const back = wave(r, 190, 22)
    const mid = wave(r, 222, 18)
    const front = wave(r, 258, 14)
    return (
      sky('#7db7d8', '#bfdcd9', '#fbe3b8') +
      glow(880, 130, 170, '#fff3c9') +
      disc(880, 130, 34, '#fff1c0') +
      cloud(170, 70, 34, 0.7) +
      cloud(560, 48, 24, 0.55) +
      peaks(r, 190, 55, 120, '#8fb3a8') +
      land(back, '#7fa863') +
      many(16, () => {
        const x = r() * W
        return roundTree(x, back(x) + 4, 13 + r() * 8, '#5f8d4c', '#6d5136')
      }) +
      land(mid, '#5e9147') +
      many(12, () => {
        const x = r() * W
        return roundTree(x, mid(x) + 5, 24 + r() * 14, '#467a3a', '#5a4029')
      }) +
      land(front, '#427430') +
      many(70, () => {
        const x = r() * W
        return disc(
          x,
          front(x) + 8 + r() * 30,
          2 + r() * 1.6,
          ['#ffd667', '#fff4e0', '#f2938c'][Math.floor(r() * 3)] ?? '',
        )
      })
    )
  },
  islands() {
    const r = rnd(21)
    const island = (x: number, y: number, w: number, h: number) =>
      `<path d="M${x - w} ${y}Q${x - w * 0.5} ${y - h} ${x} ${y - h}T${x + w} ${y}Z" fill="#5fa15a"/><path d="M${x - w * 1.12} ${y + 3}Q${x} ${y - 16} ${x + w * 1.12} ${y + 3}Z" fill="#f0d79b"/>` +
      many(5, (i) => roundTree(x - w * 0.5 + (i * w) / 4, y - h * 0.62, h * 0.5 + r() * 9, '#3f8450', '#6d5136'))
    return (
      sky('#5fb0dd', '#a9dbe6', '#fdebc5', '#fdebc5') +
      glow(300, 150, 190, '#fff6d6') +
      disc(300, 128, 32, '#fff4cd') +
      cloud(620, 56, 32, 0.8) +
      cloud(980, 92, 24, 0.6) +
      `<rect y="180" width="${W}" height="120" fill="#3f98bf"/><rect y="180" width="${W}" height="34" fill="#6db7cf"/>` +
      many(
        26,
        () =>
          `<rect x="${n(230 + r() * 140)}" y="${n(184 + r() * 108)}" width="${n(20 + r() * 44)}" height="2.4" rx="1" fill="#fff4cd" opacity=".55"/>`,
      ) +
      island(700, 192, 70, 26) +
      island(980, 214, 150, 62) +
      island(70, 236, 120, 46) +
      many(
        34,
        () =>
          `<rect x="${n(r() * W)}" y="${n(216 + r() * 80)}" width="${n(24 + r() * 60)}" height="2.6" rx="1.3" fill="#a5dbe6" opacity=".5"/>`,
      ) +
      `<path d="M528 246h96l-16 22h-62Z" fill="#7a4a2b"/><path d="M574 244V180" stroke="#5a3520" stroke-width="5"/><path d="M580 184q42 26 38 54h-38Z" fill="#fff7e8"/><path d="M569 196q-30 20-30 42h30Z" fill="#f3dfbd"/>`
    )
  },
  jungle() {
    const r = rnd(9)
    const fern = (x: number, y: number, s: number, fill: string) =>
      many(7, (i) => {
        const a = ((i - 3) / 3) * 1.25
        const ex = x + Math.sin(a) * s
        const ey = y - Math.cos(a) * s * 0.85
        const mx = x + Math.sin(a * 0.45) * s * 0.75
        const my = y - s * 0.8
        return `<path d="M${n(x - 5)} ${y}Q${n(mx - 9)} ${n(my)} ${n(ex)} ${n(ey)}Q${n(mx + 9)} ${n(my + 18)} ${n(x + 5)} ${y}Z" fill="${fill}"/>`
      })
    return (
      sky('#0f4c4a', '#3f8f78', '#e6d28a') +
      glow(640, 170, 230, '#ffe9a3') +
      peaks(r, 200, 80, 170, '#2f7a6b') +
      land(wave(r, 214, 14), '#1f6355') +
      many(15, () => {
        const x = r() * W
        const w = 8 + r() * 12
        return `<path d="M${n(x)} ${H}V0" stroke="#123f38" stroke-width="${n(w)}" opacity=".85"/><ellipse cx="${n(x)}" cy="${n(-4 + r() * 20)}" rx="${n(70 + r() * 50)}" ry="${n(26 + r() * 18)}" fill="#174f43"/>`
      }) +
      many(12, () => {
        const x = r() * W
        const l = 50 + r() * 90
        return `<path d="M${n(x)} 0q${n(16 + r() * 20)} ${n(l)} ${n(40 + r() * 60)} 0" fill="none" stroke="#2c7a56" stroke-width="3"/>`
      }) +
      land(wave(r, 262, 8), '#0e3a33') +
      many(13, (i) => fern(i * 100 + r() * 40, 306, 60 + r() * 46, i % 2 ? '#1d6a4c' : '#2f8a5b'))
    )
  },
  mountains() {
    const r = rnd(14)
    return (
      sky('#39406f', '#b8647a', '#f7b267', '#fbd79a') +
      glow(820, 168, 200, '#ffe3a6') +
      disc(820, 168, 30, '#ffedc2') +
      peaks(r, 205, 110, 150, '#7b5377') +
      peaks(r, 226, 74, 110, '#573f63') +
      land(wave(r, 236, 10), '#3a2f4a') +
      many(22, () => {
        const x = r() * W
        return x > 380 && x < 800 ? '' : pine(x, 252 + r() * 16, 34 + r() * 24, '#2a2338')
      }) +
      `<path d="M330 300Q520 262 660 256T590 236T690 226L700 226Q640 234 760 246T560 300Z" fill="#6d6378"/><path d="M448 300Q610 262 704 254T622 236T694 226" fill="none" stroke="#ffe6b8" stroke-width="2" stroke-dasharray="12 12"/>` +
      `<path d="M0 ${H}V286Q300 268 420 ${H}ZM${W} ${H}V276Q900 262 640 ${H}Z" fill="#1c1826"/>`
    )
  },
  circuit() {
    const r = rnd(30)
    const kerb = many(
      24,
      (i) =>
        `<path d="M${-60 + i * 56} ${n(262 - Math.sin(i / 7.6) * 46)}l56 ${n(-(Math.sin((i + 1) / 7.6) - Math.sin(i / 7.6)) * 46)}" stroke="${i % 2 ? '#f4efe6' : '#d23b3b'}" stroke-width="13"/>`,
    )
    return (
      sky('#0e1430', '#2b2f5b', '#a1526a') +
      stars(r, 60, 120) +
      many(
        6,
        (i) =>
          `<path d="M${110 + i * 200} 196V${62 + (i % 2) * 14}" stroke="#0b0e1f" stroke-width="5"/><rect x="${84 + i * 200}" y="${52 + (i % 2) * 14}" width="52" height="14" rx="3" fill="#fff6d8"/>` +
          glow(110 + i * 200, 59 + (i % 2) * 14, 74, '#ffe9b0', 0.75),
      ) +
      `<path d="M470 196V126l330-24v94Z" fill="#151a38"/><path d="M456 130L816 100v10L456 142Z" fill="#c8cbe0"/>` +
      many(96, (i) =>
        disc(
          486 + (i % 24) * 13,
          150 + Math.floor(i / 24) * 12 - (i % 24) * 0.7,
          3.6,
          ['#e8b04b', '#d8dbea', '#c4515b', '#5f8fc7', '#7a7f9c'][Math.floor(r() * 5)] ?? '',
        ),
      ) +
      `<rect y="190" width="${W}" height="110" fill="#1d3b35"/>` +
      `<path d="M-60 330V262${many(24, (i) => `L${-4 + i * 56} ${n(262 - Math.sin((i + 1) / 7.6) * 46)}`)}V330Z" fill="#2c2f3d"/>` +
      kerb +
      `<path d="M-60 318${many(24, (i) => `L${-4 + i * 56} ${n(312 - Math.sin((i + 1) / 7.6) * 40)}`)}" fill="none" stroke="#e9e4d8" stroke-width="3" stroke-dasharray="46 34" opacity=".7"/>` +
      many(
        9,
        (i) =>
          `<rect x="${60 + i * 16}" y="${206 + (i % 2) * 0}" width="16" height="22" fill="${i % 2 ? '#12141f' : '#f4efe6'}"/><rect x="${60 + i * 16}" y="228" width="16" height="14" fill="${i % 2 ? '#f4efe6' : '#12141f'}"/>`,
      )
    )
  },
  city() {
    const r = rnd(17)
    const row = (base: number, min: number, max: number, fill: string, light: string, chance: number) => {
      let out = ''
      for (let x = -10; x < W; ) {
        const w = 44 + r() * 52
        const h = min + r() * (max - min)
        out += `<rect x="${n(x)}" y="${n(base - h)}" width="${n(w)}" height="${n(h + 60)}" fill="${fill}"/>`
        for (let wx = x + 8; wx < x + w - 10; wx += 13)
          for (let wy = base - h + 10; wy < base - 8; wy += 15)
            if (r() < chance)
              out += `<rect x="${n(wx)}" y="${n(wy)}" width="6" height="8" fill="${light}" opacity="${n(0.5 + r() * 0.5)}"/>`
        x += w + (r() < 0.2 ? 10 : 0)
      }
      return out
    }
    const trail = (y: number, c: string, w: number) =>
      `<path d="M0 ${y}Q600 ${y - 34} ${W} ${y - 6}" fill="none" stroke="${c}" stroke-width="${w}" stroke-linecap="round" opacity=".85"/>`
    return (
      sky('#150f35', '#3a2163', '#a8477d') +
      stars(r, 70, 110) +
      disc(950, 70, 26, '#f7e6cf') +
      row(214, 60, 150, '#2b1c52', '#f3a7c8', 0.18) +
      row(232, 40, 110, '#1b123a', '#ffd98a', 0.4) +
      `<rect y="232" width="${W}" height="68" fill="#0f0b22"/>` +
      trail(256, '#ff5d6c', 3) +
      trail(264, '#ff8a5c', 2) +
      trail(278, '#fff1c9', 3) +
      trail(288, '#9fd8ff', 2) +
      trail(296, '#fff1c9', 4)
    )
  },
  hearth() {
    const r = rnd(8)
    const flame = (x: number, h: number, w: number, fill: string) =>
      `<path d="M${x - w} 246Q${x - w * 1.1} ${246 - h * 0.5} ${x - w * 0.2} ${246 - h * 0.62}Q${x - w * 0.1} ${246 - h * 0.85} ${x + w * 0.1} ${246 - h}Q${x + w * 0.35} ${246 - h * 0.6} ${x + w * 0.8} ${246 - h * 0.5}Q${x + w * 1.1} ${246 - h * 0.25} ${x + w} 246Z" fill="${fill}"/>`
    return (
      sky('#2a1610', '#3a1f14', '#4a2817') +
      many(10, (row) =>
        many(
          17,
          (i) =>
            `<rect x="${n(i * 76 - (row % 2) * 38 + r() * 3)}" y="${row * 31}" width="71" height="27" rx="5" fill="${['#4a2a1d', '#53301f', '#432418'][Math.floor(r() * 3)]}"/>`,
        ),
      ) +
      `<rect x="330" y="40" width="540" height="24" rx="6" fill="#7a4a2b"/><rect x="330" y="40" width="540" height="6" rx="3" fill="#a06a3f"/>` +
      `<path d="M420 262V170Q420 92 600 92T780 170V262Z" fill="#170a07"/><path d="M420 262V170Q420 92 600 92T780 170V262" fill="none" stroke="#6b4632" stroke-width="16"/>` +
      glow(600, 206, 330, '#ff9a3c', 0.7) +
      flame(600, 128, 52, '#e4621f') +
      flame(552, 82, 32, '#ee7d2a') +
      flame(652, 90, 34, '#ee7d2a') +
      flame(602, 92, 34, '#f9a63f') +
      flame(604, 54, 20, '#ffe08a') +
      `<g stroke-linecap="round" stroke-width="20"><path d="M508 254L684 240" stroke="#5a3520"/><path d="M518 240L692 256" stroke="#6d4126"/></g>` +
      `<rect y="266" width="${W}" height="34" fill="#22110b"/><rect y="266" width="${W}" height="5" fill="#5a3520"/>` +
      `<g><rect x="372" y="8" width="16" height="32" rx="3" fill="#8c3b2a"/><rect x="390" y="2" width="13" height="38" rx="3" fill="#c98a3a"/><rect x="405" y="10" width="18" height="30" rx="3" fill="#3f5a57"/><path d="M782 40V18" stroke="#f3dcb0" stroke-width="12" stroke-linecap="round"/>${disc(782, 6, 5, '#ffd36b')}</g>` +
      many(26, () => disc(480 + r() * 240, 70 + r() * 130, 1 + r() * 1.8, '#ffc36b'))
    )
  },
  snow() {
    const r = rnd(41)
    const back = wave(r, 212, 16)
    const front = wave(r, 252, 12)
    return (
      sky('#16264a', '#31507f', '#8fb2cf') +
      stars(r, 80, 130) +
      glow(260, 76, 120, '#e8f1ff', 0.55) +
      disc(260, 76, 28, '#f6f3e4') +
      peaks(r, 206, 92, 140, '#5b7ba3') +
      land(back, '#c9dbea') +
      many(24, () => {
        const x = r() * W
        return pine(x, back(x) + 8, 34 + r() * 22, '#2d4a63', '#e9f2f9')
      }) +
      `<g><path d="M846 246v-34h84v34Z" fill="#6d4328"/><path d="M834 216l54-34 54 34Z" fill="#f4f8fc"/><rect x="862" y="222" width="18" height="16" fill="#ffd36b"/><rect x="898" y="220" width="16" height="26" fill="#45281a"/></g>` +
      glow(871, 230, 60, '#ffcf70', 0.7) +
      land(front, '#eef5fa') +
      many(9, () => {
        const x = r() * W
        return pine(x, front(x) + 22, 66 + r() * 34, '#1f3a50', '#f6fafd')
      }) +
      many(110, () => `<circle cx="${n(r() * W)}" cy="${n(r() * H)}" r="${n(1 + r() * 2)}" fill="#fff" opacity=".8"/>`)
    )
  },
}

const cache = new Map<BannerName, string>()

/** A drawn banner as an image address. */
export function sceneUrl(name: string): string {
  const b = banners.find((x) => x === name) ?? 'hearth'
  let url = cache.get(b)
  if (!url) {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" preserveAspectRatio="xMidYMax slice">${draw[b]()}</svg>`
    url = `data:image/svg+xml,${encodeURIComponent(svg)}`
    cache.set(b, url)
  }
  return url
}
