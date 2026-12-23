// SPDX-License-Identifier: AGPL-3.0-or-later

// The cottage room, drawn from numbers: every stone, plank and book is laid
// by a fixed sequence of "random" values, so it always looks the same.
// Original artwork; the colours come from hearth.css.

const rnd = (s: number) => () => (
  (s = (Math.imul(s ^ (s >>> 15), 1 | s) + 0x6d2b79f5) | 0),
  ((s ^ (s >>> 14)) >>> 0) / 4294967296
)
const pick = <T>(r: () => number, a: T[]) => a[Math.floor(r() * a.length)] as T
const stone = (r: () => number, x: number, y: number, w: number, h: number, fill: string) => {
  const j = () => (r() - 0.5) * 5,
    k = 7
  const a: [number, number] = [x + j(), y + j()],
    b: [number, number] = [x + w + j(), y + j()],
    c: [number, number] = [x + w + j(), y + h + j()],
    d: [number, number] = [x + j(), y + h + j()]
  const path = `M${a[0] + k} ${a[1]}L${b[0] - k} ${b[1]}Q${b[0]} ${b[1]} ${b[0]} ${b[1] + k}L${c[0]} ${c[1] - k}Q${c[0]} ${c[1]} ${c[0] - k} ${c[1]}L${d[0] + k} ${d[1]}Q${d[0]} ${d[1]} ${d[0]} ${d[1] - k}L${a[0]} ${a[1] + k}Q${a[0]} ${a[1]} ${a[0] + k} ${a[1]}Z`
  return `<path d="${path}" fill="var(${fill})"/><path d="M${d[0] + k} ${d[1] - 2}L${c[0] - k} ${c[1] - 2}" stroke="var(--st-sh)" stroke-width="4" stroke-linecap="round" opacity=".55"/><path d="M${a[0] + k} ${a[1] + 2.5}L${b[0] - k} ${b[1] + 2.5}" stroke="var(--st-hi)" stroke-width="2" stroke-linecap="round" opacity=".5"/>`
}
function drawRoom() {
  const r = rnd(11)
  let st = ''
  for (let y = 196, row = 0; y < 520; y += 36, row++) {
    let x = 386 - (row % 2) * 4
    while (x < 814) {
      let w = 44 + r() * 44
      if (x + w > 796) w = 816 - x
      st += stone(r, x + 2, y + 2, w - 4, 32, pick(r, ['--st1', '--st2', '--st3', '--st2']))
      x += w
    }
  }
  let ar = ''
  for (let i = 0; i < 13; i++) {
    const a0 = Math.PI * (1 + i / 13),
      a1 = Math.PI * (1 + (i + 1) / 13),
      q = (a: number, R: number) => `${600 + Math.cos(a) * R} ${372 + Math.sin(a) * R * 0.86}`
    ar += `<path d="M${q(a0 + 0.02, 128)}L${q(a0 + 0.02, 164)}L${q(a1 - 0.02, 164)}L${q(a1 - 0.02, 128)}Z" fill="var(${i % 2 ? '--st1' : '--st3'})" stroke="var(--st-sh)" stroke-width="2" stroke-linejoin="round"/>`
  }
  let planks = ''
  for (let i = 0; i < 16; i++) planks += `<path d="M${i * 80} 0V505" stroke="var(--wall-line)" stroke-width="3"/>`
  let fl = ''
  for (let i = -9; i <= 9; i++)
    fl += `<path d="M${600 + i * 62} 505L${600 + i * 128} 640" stroke="var(--floor-line)" stroke-width="3"/>`
  let books = ''
  {
    let x = 64
    const c = ['#8c3b2a', '#c98a3a', '#3f5a57', '#a9572b', '#5c3a56', '#b9a075', '#35506b']
    while (x < 246) {
      const w = 11 + r() * 13,
        h = 40 + r() * 24
      books += `<rect x="${x}" y="${336 - h}" width="${w}" height="${h}" rx="2" fill="${pick(r, c)}"/><rect x="${x + 2.5}" y="${344 - h}" width="${w - 5}" height="3" fill="#f3dcb0" opacity=".6"/>`
      x += w + 1.5
    }
  }
  const blanket = `<path d="M58 470q26-14 58 4l4 76-14 8-12-7-12 9-12-8-14 6Z" fill="var(--rug2)"/><path d="M58 492q30-10 60 2M60 516q30-8 60 2" stroke="var(--rug1)" stroke-width="7" fill="none"/>`
  const cushion = `<path d="M-52 446q30-14 56 0 10 30 2 60-30 10-60 0-8-30 2-60Z" fill="var(--rug1)"/><path d="M-24 452v46M-46 474h46" stroke="var(--rug2)" stroke-width="4" stroke-linecap="round"/>`
  const chair = (x: number, f: number, extra: string) =>
    `<g transform="translate(${x} 0) scale(${f} 1)"><ellipse cx="10" cy="596" rx="120" ry="13" fill="#000" opacity=".28"/><path d="M-78 580v16M84 580v16" stroke="var(--wood-d)" stroke-width="11" stroke-linecap="round"/><path d="M-92 430q0-62 52-62 34 0 40 40l14 92h-96Z" fill="var(--ch2)"/><path d="M-84 436q2-54 44-56 26 0 30 34l10 80h-80Z" fill="var(--ch1)"/><path d="M-100 500q-6-34 22-36 24 0 26 30v24h140q0-34 24-32 22 4 18 36l-10 62h-206Z" fill="var(--ch2)"/><path d="M-50 508h136q8 0 8 10v16h-150v-16q0-10 6-10Z" fill="var(--ch1)"/><path d="M-50 511h134" stroke="var(--ch-hi)" stroke-width="3" stroke-linecap="round"/><path d="M-66 392q18 24 10 62" stroke="var(--ch2)" stroke-width="3" fill="none"/>${extra}<g class="rim" fill="none" stroke-linecap="round"><path d="M-6 392q5 6 7 18l12 82" stroke-width="4"/><path d="M92 500q4-22 20-22 20 4 17 32l-10 60" stroke-width="5"/><path d="M-44 510h126" stroke-width="3"/></g></g>`
  // A wire of small lights along the beam, on both sides of the chimney.
  let lights = ''
  for (const [x0, x1] of [
    [-10, 410],
    [790, 1210],
  ] as const) {
    const sag = (u: number) => 62 + Math.sin(((u * 2) % 1) * Math.PI) * 24
    let wire = ''
    for (let u = 0; u <= 1.001; u += 0.025)
      wire += `${wire ? 'L' : 'M'}${(x0 + (x1 - x0) * u).toFixed(1)} ${sag(Math.min(u, 0.9999)).toFixed(1)}`
    lights += `<path d="${wire}" fill="none" stroke="var(--wood-d)" stroke-width="2.5"/>`
    for (let i = 1; i < 12; i++) {
      const u = i / 12
      if (i === 6) continue
      const x = (x0 + (x1 - x0) * u).toFixed(1)
      const y = sag(u)
      lights += `<g transform="translate(${x} ${y.toFixed(1)})"><path d="M-3-1h6v6h-6Z" fill="var(--iron)"/><path d="M0 4q7 3 5 10-2 5-5 6-3-1-5-6-2-7 5-10Z" fill="var(--bulb)"/><g class="bulb"><circle cy="12" r="26" fill="url(#lg)"/><path d="M0 4q7 3 5 10-2 5-5 6-3-1-5-6-2-7 5-10Z" fill="#ffd98f"/></g></g>`
    }
  }
  let gloss = ''
  for (const [x, y, w] of [
    [600, 562, 420],
    [440, 574, 200],
    [765, 575, 190],
    [600, 628, 520],
  ] as const)
    gloss += `<rect x="${x - w / 2}" y="${y}" width="${w}" height="4" rx="2" fill="url(#gloss)"/>`
  const dots = (n: number, w: number, h: number, size: number) =>
    Array.from(
      { length: n },
      () => `<circle cx="${(r() * w).toFixed(0)}" cy="${(r() * h).toFixed(0)}" r="${(1 + r() * size).toFixed(1)}"/>`,
    ).join('')
  // Drawn twice, one above the other, so that it can fall for ever.
  const flakes = (n: number) => {
    const once = dots(n, 200, 218, 1.7)
    return `${once}<g transform="translate(0 218)">${once}</g>`
  }
  const wall = `<defs>
 <radialGradient id="lg"><stop offset="0" stop-color="#ffc56a" stop-opacity=".75"/><stop offset="1" stop-color="#ff9b3d" stop-opacity="0"/></radialGradient>
 <radialGradient id="cast"><stop offset="0" stop-color="#ff9a45" stop-opacity=".8"/><stop offset=".45" stop-color="#f2782e" stop-opacity=".32"/><stop offset="1" stop-color="#e4682b" stop-opacity="0"/></radialGradient>
 <linearGradient id="wl" x2="0" y2="1"><stop stop-color="var(--wall1)"/><stop offset="1" stop-color="var(--wall2)"/></linearGradient>
 <linearGradient id="sky1" x2="0" y2="1"><stop stop-color="var(--sky1)"/><stop offset="1" stop-color="var(--sky2)"/></linearGradient>
 <linearGradient id="soot" x2="0" y2="1"><stop stop-color="#0b0605"/><stop offset="1" stop-color="#2b120a"/></linearGradient>
 <linearGradient id="gloss"><stop stop-color="#ffb169" stop-opacity="0"/><stop offset=".5" stop-color="#ffb169" stop-opacity=".55"/><stop offset="1" stop-color="#ffb169" stop-opacity="0"/></linearGradient>
 <radialGradient id="vig" cx=".5" cy=".62" r=".72"><stop offset=".5" stop-color="#1a0803" stop-opacity="0"/><stop offset="1" stop-color="#1a0803"/></radialGradient></defs>
 <rect width="1200" height="520" fill="url(#wl)"/>${planks}
 <path d="M0 0h1200v34H0Z" fill="var(--wood-d)"/><path d="M0 34h1200v7H0Z" fill="#000" opacity=".25"/>
 <g transform="translate(905 96)"><rect x="-14" y="-14" width="228" height="246" rx="6" fill="var(--wood)"/><rect width="200" height="218" fill="url(#sky1)"/><circle cx="146" cy="56" r="21" fill="var(--moon)"/><path d="M0 164q42-40 84-14t116-20v88H0Z" fill="var(--far)"/><path d="M0 188q60-26 110-6t90-8v44H0Z" fill="var(--near)"/><path d="M28 186l13-42 13 42ZM52 192l10-30 10 30Z" fill="var(--pine)"/></g>`
  const room = `<g transform="translate(905 96)"><path d="M100 0v218M0 104h200" stroke="var(--wood)" stroke-width="9"/><rect x="-24" y="218" width="248" height="17" rx="4" fill="var(--wood)"/><path d="M-24 233h248" stroke="#000" stroke-width="4" opacity=".25"/></g>
 <g><rect x="46" y="336" width="222" height="13" rx="3" fill="var(--wood)"/><path d="M48 350h218" stroke="#000" stroke-width="5" opacity=".22"/><path d="M76 349v26M238 349v26" stroke="var(--wood-d)" stroke-width="8"/>${books}</g>
 <g transform="translate(92 98)"><rect width="140" height="106" rx="4" fill="var(--wood)"/><rect x="10" y="10" width="120" height="86" fill="var(--sky3)"/><circle cx="98" cy="34" r="10" fill="#f2a24e"/><path d="M10 70q34-26 66-6t54-8v40H10Z" fill="var(--far)"/><path d="M10 84q50-16 120-2v14H10Z" fill="var(--near)"/><path d="M46 80V62l14-12 14 12v18Z" fill="#a9572b"/><path d="M42 64l18-16 18 16" stroke="#5d351d" stroke-width="4" fill="none" stroke-linecap="round"/><path d="M56 80V69h8v11Z" fill="#ffd58a"/><path d="M10 10h120v86H10Z" fill="none" stroke="#000" stroke-width="3" opacity=".2"/></g>
 <g>${lights}</g>
 <path d="M0 505h1200v135H0Z" fill="var(--floor)"/>${fl}<path d="M0 500h1200v9H0Z" fill="var(--wood-d)"/>
 <ellipse cx="600" cy="596" rx="330" ry="40" fill="var(--rug1)"/><ellipse cx="600" cy="596" rx="288" ry="32" fill="var(--rug2)"/><ellipse cx="600" cy="596" rx="244" ry="25" fill="var(--rug1)"/>
 <path d="M412 0h376l22 196H390Z" fill="var(--st2)"/><path d="M412 0h376l22 196H390Z" fill="url(#wl)" opacity=".3"/>
 <rect x="382" y="194" width="436" height="330" fill="var(--st-sh)"/>${st}
 <path d="M472 524V372a128 110 0 0 1 256 0v152Z" fill="url(#soot)"/>${ar}
 <ellipse class="cast in" cx="600" cy="480" rx="126" ry="120" fill="url(#cast)"/>
 <g><rect x="352" y="176" width="496" height="27" rx="5" fill="var(--wood)"/><path d="M356 180h488" stroke="var(--wood-hi)" stroke-width="3" stroke-linecap="round"/><path d="M366 203h468l-14 15H380Z" fill="var(--wood-d)"/></g>
 <path d="M352 522h496l22 22H330Z" fill="var(--st1)"/><path d="M330 544h540v12H330Z" fill="var(--st-sh)"/>
 <ellipse class="cast" cx="600" cy="470" rx="560" ry="330" fill="url(#cast)"/>
 <g class="gloss">${gloss}</g>
 <path class="rim" d="M474 520V372a126 108 0 0 1 252 0v148" fill="none" stroke-width="5"/><path class="rim" d="M366 201h468M336 542h528" stroke-width="3"/>
 ${chair(262, 1, blanket)}${chair(938, -1, cushion)}
 <g transform="translate(772 584)"><ellipse cx="0" cy="13" rx="58" ry="8" fill="#000" opacity=".25"/><path d="M-50 8q-6-32 30-36t60 18q14 18-6 20Z" fill="var(--cat)"/><circle cx="-38" cy="-4" r="17" fill="var(--cat)"/><path d="M-52-13l1-15 12 9ZM-36-20l10-10 3 14Z" fill="var(--cat)"/><path d="M-48-3q4 4 8 0M-36-3q4 4 8 0" stroke="#24130c" stroke-width="2" fill="none" stroke-linecap="round"/><path class="rim" d="M-54 2q-3-10 3-16l1-13M-34-20l8-8" stroke-width="3" fill="none" stroke-linecap="round"/></g>`
  const front = `<path d="M530 502l128-20 3 17-128 20ZM542 484l122 18-3 17-121-19Z" fill="var(--log)"/><path d="M545 487l116 17M534 505l122-19" stroke="#ff7a2a" stroke-width="3" class="glowline"/><path d="M506 524v-34M694 524v-34M500 512h200" stroke="#15100e" stroke-width="7" stroke-linecap="round"/><rect class="vig" width="1200" height="640" fill="url(#vig)"/>`
  return {
    wall,
    room,
    front,
    snow: [flakes(11), flakes(9)],
    motes: [dots(6, 540, 280, 1.6), dots(6, 540, 280, 1.6), dots(5, 540, 280, 1.6)],
  }
}

export const art = drawRoom()
