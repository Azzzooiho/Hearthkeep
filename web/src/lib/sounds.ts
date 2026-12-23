// SPDX-License-Identifier: AGPL-3.0-or-later
import { useSyncExternalStore } from 'react'
import type { Instance } from '../api/instances'

// All sounds are made here, from numbers: nothing is recorded or taken from
// elsewhere, so there is no other licence to respect. Off until turned on,
// and kept on this device.

export interface Sounds {
  on: boolean
  /** 0 to 1 */
  volume: number
}
export type Sound = 'ready' | 'trouble'

const KEY = 'hearthkeep.sounds'
const listeners = new Set<() => void>()
let prefs = read()

function read(): Sounds {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<Sounds>
    const volume = typeof v.volume === 'number' && v.volume >= 0 && v.volume <= 1 ? v.volume : 0.4
    return { on: v.on === true, volume }
  } catch {
    return { on: false, volume: 0.4 }
  }
}

export function setSounds(change: Partial<Sounds>) {
  prefs = { ...prefs, ...change }
  try {
    localStorage.setItem(KEY, JSON.stringify(prefs))
  } catch {
    // Storage is off: the choice lasts until the page is closed.
  }
  if (prefs.on) wake()
  tune()
  listeners.forEach((f) => f())
}

export const getSounds = () => prefs
export const useSounds = () =>
  useSyncExternalStore((f) => {
    listeners.add(f)
    return () => listeners.delete(f)
  }, getSounds)

let audio: { ctx: AudioContext; master: GainNode; fire?: GainNode } | null = null
let burning = 0

/** Starts the sound system. Browsers only allow it after a click or a key. */
function wake() {
  if (!audio) {
    if (typeof AudioContext === 'undefined') return
    const ctx = new AudioContext()
    const master = ctx.createGain()
    master.gain.value = prefs.volume
    master.connect(ctx.destination)
    audio = { ctx, master }
  }
  if (audio.ctx.state === 'suspended') void audio.ctx.resume().catch(() => {})
}

/** Lets sounds that were turned on earlier start with the first click or key. */
export function setUpSounds() {
  const first = () => {
    if (prefs.on) {
      wake()
      tune()
    }
  }
  window.addEventListener('pointerdown', first)
  window.addEventListener('keydown', first)
  document.addEventListener('visibilitychange', tune)
}

/** A bell-like note, or a dull one for trouble. */
function note(at: number, hz: number, seconds: number, loud: number, dull: boolean) {
  if (!audio) return
  const { ctx, master } = audio
  for (const [times, share] of dull
    ? ([
        [1, 1],
        [2, 0.18],
      ] as const)
    : ([
        [1, 1],
        [2.01, 0.35],
        [3.98, 0.12],
      ] as const)) {
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.frequency.value = hz * times
    gain.gain.setValueAtTime(0.0001, at)
    gain.gain.exponentialRampToValueAtTime(loud * share, at + (dull ? 0.05 : 0.012))
    gain.gain.exponentialRampToValueAtTime(0.0001, at + seconds / Math.sqrt(times))
    osc.connect(gain).connect(master)
    osc.start(at)
    osc.stop(at + seconds)
  }
}

/** Plays a sound, if they are on. */
export function play(sound: Sound) {
  if (!prefs.on) return
  wake()
  if (!audio) return
  const t = audio.ctx.currentTime + 0.03
  if (sound === 'ready') [523.25, 659.25, 783.99].forEach((hz, i) => note(t + i * 0.13, hz, 1.5, 0.22, false))
  else [196, 155.56].forEach((hz, i) => note(t + i * 0.28, hz, 0.9, 0.4, true))
}

/** How strongly the fire can be heard, 0 to 1. Silent in a hidden tab. */
export function crackle(strength: number) {
  burning = strength
  tune()
}

function tune() {
  if (!audio) return
  const { ctx, master } = audio
  const now = ctx.currentTime
  master.gain.setTargetAtTime(prefs.on ? prefs.volume : 0, now, 0.05)
  const want = prefs.on && !document.hidden && burning > 0 ? 0.25 + burning * 0.6 : 0
  if (want > 0 && !audio.fire) {
    const rate = 22050
    const data = fireNoise(rate, 9)
    const buffer = ctx.createBuffer(1, data.length, rate)
    buffer.copyToChannel(data, 0)
    const source = ctx.createBufferSource()
    source.buffer = buffer
    source.loop = true
    audio.fire = ctx.createGain()
    audio.fire.gain.value = 0
    source.connect(audio.fire).connect(master)
    source.start()
  }
  audio.fire?.gain.setTargetAtTime(want, now, 0.6)
}

/** A few seconds of a small fire that can be repeated without a click. */
export function fireNoise(rate: number, seconds: number): Float32Array<ArrayBuffer> {
  let s = 7
  const rnd = () => {
    s = (Math.imul(s ^ (s >>> 15), 1 | s) + 0x6d2b79f5) | 0
    return ((s ^ (s >>> 14)) >>> 0) / 4294967296
  }
  const n = Math.floor(rate * seconds)
  const tail = Math.floor(rate * 0.5)
  const raw = new Float32Array(n + tail)
  // The low breath of the flames.
  let low = 0
  let soft = 0
  for (let i = 0; i < raw.length; i++) {
    low = low * 0.996 + (rnd() * 2 - 1) * 0.02
    soft = soft * 0.7 + (rnd() * 2 - 1) * 0.3
    raw[i] = low * 0.55 + soft * 0.012
  }
  // The end runs into the start, so the loop has no seam.
  const out = new Float32Array(n)
  for (let i = 0; i < n; i++) {
    const k = i < tail ? i / tail : 1
    out[i] = raw[i]! * k + (i < tail ? raw[n + i]! * (1 - k) : 0)
  }
  // Pops and snaps, now and then a few together.
  for (let at = 0.2; at < seconds - 0.2; at += 0.05 + rnd() ** 2 * 0.75) {
    const loud = 0.05 + rnd() ** 3 * 0.5
    const hz = 900 + rnd() * 2600
    const fade = 0.002 + rnd() * 0.012
    const from = Math.floor(at * rate)
    for (let i = 0; i < fade * 6 * rate && from + i < n; i++) {
      const t = i / rate
      out[from + i]! += loud * Math.exp(-t / fade) * (Math.sin(2 * Math.PI * hz * t) * 0.5 + (rnd() - 0.5))
    }
  }
  return out
}

const bad = new Set<Instance['state']>(['crashed', 'install_failed'])

/** What changed between two looks at the servers, as a sound. Trouble comes first. */
export function soundFor(before: Map<string, Instance['state']>, now: Instance[]): Sound | null {
  const changed = now.filter((s) => before.has(s.id) && before.get(s.id) !== s.state)
  if (changed.some((s) => bad.has(s.state))) return 'trouble'
  return changed.some((s) => s.state === 'running') ? 'ready' : null
}
