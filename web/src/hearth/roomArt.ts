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
function drawRoom(): [string, string] {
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
  const chair = (x: number, f: number) =>
    `<g transform="translate(${x} 0) scale(${f} 1)"><ellipse cx="10" cy="596" rx="120" ry="13" fill="#000" opacity=".28"/><path d="M-78 580v16M84 580v16" stroke="var(--wood-d)" stroke-width="11" stroke-linecap="round"/><path d="M-92 430q0-62 52-62 34 0 40 40l14 92h-96Z" fill="var(--ch2)"/><path d="M-84 436q2-54 44-56 26 0 30 34l10 80h-80Z" fill="var(--ch1)"/><path d="M-100 500q-6-34 22-36 24 0 26 30v24h140q0-34 24-32 22 4 18 36l-10 62h-206Z" fill="var(--ch2)"/><path d="M-50 508h136q8 0 8 10v16h-150v-16q0-10 6-10Z" fill="var(--ch1)"/><path d="M-50 511h134" stroke="var(--ch-hi)" stroke-width="3" stroke-linecap="round"/><path d="M-66 392q18 24 10 62" stroke="var(--ch2)" stroke-width="3" fill="none"/></g>`
  return [
    `<defs>
 <radialGradient id="lg"><stop offset="0" stop-color="#ffc56a" stop-opacity=".75"/><stop offset="1" stop-color="#ff9b3d" stop-opacity="0"/></radialGradient>
 <radialGradient id="cast"><stop offset="0" stop-color="#ff9a45" stop-opacity=".8"/><stop offset=".45" stop-color="#f2782e" stop-opacity=".32"/><stop offset="1" stop-color="#e4682b" stop-opacity="0"/></radialGradient>
 <linearGradient id="wl" x2="0" y2="1"><stop stop-color="var(--wall1)"/><stop offset="1" stop-color="var(--wall2)"/></linearGradient>
 <linearGradient id="sky1" x2="0" y2="1"><stop stop-color="var(--sky1)"/><stop offset="1" stop-color="var(--sky2)"/></linearGradient>
 <linearGradient id="soot" x2="0" y2="1"><stop stop-color="#0b0605"/><stop offset="1" stop-color="#2b120a"/></linearGradient></defs>
 <rect width="1200" height="520" fill="url(#wl)"/>${planks}
 <path d="M0 0h1200v34H0Z" fill="var(--wood-d)"/><path d="M0 34h1200v7H0Z" fill="#000" opacity=".25"/>
 <g transform="translate(905 96)"><rect x="-14" y="-14" width="228" height="246" rx="6" fill="var(--wood)"/><rect width="200" height="218" fill="url(#sky1)"/><circle cx="146" cy="56" r="21" fill="var(--moon)"/><path d="M0 164q42-40 84-14t116-20v88H0Z" fill="var(--far)"/><path d="M0 188q60-26 110-6t90-8v44H0Z" fill="var(--near)"/><path d="M28 186l13-42 13 42ZM52 192l10-30 10 30Z" fill="var(--pine)"/><g class="snow" fill="#fff">${Array.from({ length: 26 }, () => `<circle cx="${r() * 200}" cy="${r() * 218}" r="${1 + r() * 1.7}" opacity="${0.5 + r() * 0.5}"/>`).join('')}</g><path d="M100 0v218M0 104h200" stroke="var(--wood)" stroke-width="9"/><rect x="-24" y="218" width="248" height="17" rx="4" fill="var(--wood)"/><path d="M-24 233h248" stroke="#000" stroke-width="4" opacity=".25"/></g>
 <g><rect x="46" y="336" width="222" height="13" rx="3" fill="var(--wood)"/><path d="M48 350h218" stroke="#000" stroke-width="5" opacity=".22"/><path d="M76 349v26M238 349v26" stroke="var(--wood-d)" stroke-width="8"/>${books}</g>
 <path d="M0 505h1200v135H0Z" fill="var(--floor)"/>${fl}<path d="M0 500h1200v9H0Z" fill="var(--wood-d)"/>
 <ellipse cx="600" cy="596" rx="330" ry="40" fill="var(--rug1)"/><ellipse cx="600" cy="596" rx="288" ry="32" fill="var(--rug2)"/><ellipse cx="600" cy="596" rx="244" ry="25" fill="var(--rug1)"/>
 <path d="M412 0h376l22 196H390Z" fill="var(--st2)"/><path d="M412 0h376l22 196H390Z" fill="url(#wl)" opacity=".3"/>
 <rect x="382" y="194" width="436" height="330" fill="var(--st-sh)"/>${st}
 <path d="M472 524V372a128 110 0 0 1 256 0v152Z" fill="url(#soot)"/>${ar}
 <ellipse class="cast in" cx="600" cy="480" rx="126" ry="120" fill="url(#cast)"/>
 <g><rect x="352" y="176" width="496" height="27" rx="5" fill="var(--wood)"/><path d="M356 180h488" stroke="var(--wood-hi)" stroke-width="3" stroke-linecap="round"/><path d="M366 203h468l-14 15H380Z" fill="var(--wood-d)"/></g>
 <path d="M352 522h496l22 22H330Z" fill="var(--st1)"/><path d="M330 544h540v12H330Z" fill="var(--st-sh)"/>
 <ellipse class="cast" cx="600" cy="470" rx="560" ry="330" fill="url(#cast)"/>
 ${chair(262, 1)}${chair(938, -1)}
 <g transform="translate(772 584)"><ellipse cx="0" cy="13" rx="58" ry="8" fill="#000" opacity=".25"/><path d="M-50 8q-6-32 30-36t60 18q14 18-6 20Z" fill="var(--cat)"/><path d="M36 9q24 0 18-15" stroke="var(--cat)" stroke-width="9" fill="none" stroke-linecap="round"/><circle cx="-38" cy="-4" r="17" fill="var(--cat)"/><path d="M-52-13l1-15 12 9ZM-36-20l10-10 3 14Z" fill="var(--cat)"/><path d="M-48-3q4 4 8 0M-36-3q4 4 8 0" stroke="#24130c" stroke-width="2" fill="none" stroke-linecap="round"/><path class="breath" d="M-14-22q22-10 44 8" stroke="var(--cat-hi)" stroke-width="4" fill="none" stroke-linecap="round"/></g>`,
    `<path d="M530 502l128-20 3 17-128 20ZM542 484l122 18-3 17-121-19Z" fill="var(--log)"/><path d="M545 487l116 17M534 505l122-19" stroke="#ff7a2a" stroke-width="3" class="glowline"/><path d="M506 524v-34M694 524v-34M500 512h200" stroke="#15100e" stroke-width="7" stroke-linecap="round"/>`,
  ]
}

export const [roomBack, roomFront] = drawRoom()
