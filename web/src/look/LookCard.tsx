// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { ImagePlus, Palette } from 'lucide-react'
import { useId, useRef, useState, type ReactNode } from 'react'
import type { Instance } from '../api/instances'
import { serverListQuery, useSetLook } from '../api/look'
import { Dialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Alert, Button, Card, CardTitle, Field } from '../components/ui'
import { t } from '../lib/i18n'
import { can } from '../lib/permissions'
import { accentFor, contrast } from './accent'
import { Banner, ServerIcon } from './Pictures'
import { defaultTagline, icons, pictureBase, taglineOf, useAccent, type Look } from './look'
import { base64, cropFile, cropTo } from './pictures'
import { banners, sceneUrl } from './scenes'

const swatches = [
  '#b84f17',
  '#a3420f',
  '#b4232f',
  '#b0357c',
  '#6d4bd1',
  '#1d6fb8',
  '#0f766e',
  '#3f7d2c',
  '#8a6a12',
  '#5b6472',
]

export function LookCard({ inst }: { inst: Instance }) {
  const [open, setOpen] = useState(false)
  const base = pictureBase(inst.id)
  if (!can(inst, 'settings')) return null
  return (
    <Card>
      <CardTitle>{t('look:title')}</CardTitle>
      <div className="flex items-center gap-3">
        <ServerIcon look={inst.look} base={base} />
        <p className="min-w-0 flex-1 text-sm text-muted">{taglineOf(inst.look)}</p>
        <Button variant="secondary" icon={<Palette className="size-4" />} onClick={() => setOpen(true)}>
          {t('look:change')}
        </Button>
      </div>
      {open && <LookDialog inst={inst} onClose={() => setOpen(false)} />}
    </Card>
  )
}

/** The icon as a 64x64 picture for the game's server list. */
async function listIcon(look: Look, holder: HTMLElement | null, own?: string) {
  if (look.icon === 'own') return base64(await cropTo(own ?? '', 64, 64, 'image/png'))
  const svg = holder?.querySelector('svg')
  if (!svg) throw new Error(t('look:cannotRead'))
  const fg = contrast(look.accent, '#ffffff') >= contrast(look.accent, '#1a0e0a') ? '#ffffff' : '#1a0e0a'
  const glyph = svg.cloneNode(true) as SVGElement
  for (const [k, v] of Object.entries({ x: 11, y: 11, width: 42, height: 42, stroke: fg }))
    glyph.setAttribute(k, String(v))
  const drawn = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" rx="12" fill="${look.accent}"/>${new XMLSerializer().serializeToString(glyph)}</svg>`
  return base64(await cropTo(`data:image/svg+xml,${encodeURIComponent(drawn)}`, 64, 64, 'image/png'))
}

function LookDialog({ inst, onClose }: { inst: Instance; onClose: () => void }) {
  const base = pictureBase(inst.id)
  const save = useSetLook(inst.id)
  const list = useQuery(serverListQuery(inst.id))
  const [look, setLook] = useState<Look>(inst.look)
  const [ownBanner, setOwnBanner] = useState<string>()
  const [ownIcon, setOwnIcon] = useState<string>()
  const [useIcon, setUseIcon] = useState(false)
  const [useText, setUseText] = useState(false)
  const [problem, setProblem] = useState('')
  const preview = useRef<HTMLDivElement>(null)
  const set = (over: Partial<Look>) => setLook((old) => ({ ...old, ...over }))
  const accent = useAccent(look)
  const shade = (dark: boolean) => accentFor(look.accent, dark).accent
  const adjusted = shade(false) !== look.accent || shade(true) !== look.accent

  const upload = async (file: File | undefined, kind: 'banner' | 'icon') => {
    if (!file) return
    setProblem('')
    try {
      if (kind === 'banner') {
        setOwnBanner(await cropFile(file, 1200, 300, 'image/jpeg'))
        set({ banner: 'own' })
      } else {
        setOwnIcon(await cropFile(file, 192, 192, 'image/png'))
        set({ icon: 'own' })
      }
    } catch (e) {
      setProblem(e instanceof Error ? e.message : t('look:cannotRead'))
    }
  }
  const submit = async () => {
    setProblem('')
    try {
      const body = {
        tagline: look.tagline.trim(),
        accent: look.accent,
        banner: look.banner,
        icon: look.icon,
        bannerImage: look.banner === 'own' && ownBanner ? base64(ownBanner) : undefined,
        iconImage: look.icon === 'own' && ownIcon ? base64(ownIcon) : undefined,
        listIcon: useIcon
          ? await listIcon(look, preview.current, ownIcon ?? `${base}/icon?v=${look.version}`)
          : undefined,
        listMessage: useText ? taglineOf(look) : undefined,
      }
      await save.mutateAsync(body)
      onClose()
    } catch (e) {
      setProblem(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <Dialog
      open
      title={t('look:dialogTitle', { name: inst.name })}
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('dialog:cancel')}
          </Button>
          <Button onClick={() => void submit()} loading={save.isPending}>
            {t('look:save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        <div ref={preview} style={accent} className="overflow-hidden rounded-xl border border-border bg-surface">
          <Banner look={look} base={base} src={ownBanner} className="h-24" />
          <div className="flex items-center gap-3 p-3">
            <ServerIcon look={look} base={base} src={ownIcon} />
            <div className="min-w-0">
              <p className="truncate font-medium">{inst.name}</p>
              <p className="text-sm text-accent">{taglineOf(look)}</p>
            </div>
          </div>
        </div>

        <Field
          label={t('look:tagline')}
          value={look.tagline}
          maxLength={80}
          placeholder={defaultTagline(look.game)}
          onChange={(e) => set({ tagline: e.target.value })}
        />

        <Choices label={t('look:banner')} className="grid-cols-3 sm:grid-cols-4">
          {banners.map((b) => (
            <Choice key={b} name={t(`look:banner_${b}`)} on={look.banner === b} onPick={() => set({ banner: b })}>
              <img src={sceneUrl(b)} alt="" className="h-12 w-full object-cover" />
            </Choice>
          ))}
          <Upload label={t('look:ownBanner')} on={look.banner === 'own'} onFile={(f) => void upload(f, 'banner')} />
        </Choices>

        <Choices label={t('look:icon')} className="grid-cols-5 sm:grid-cols-7">
          {Object.entries(icons).map(([key, Icon]) => (
            <Choice key={key} name={t(`look:icon_${key}`)} on={look.icon === key} onPick={() => set({ icon: key })}>
              <span className="flex h-12 items-center justify-center">
                <Icon className="size-6" aria-hidden />
              </span>
            </Choice>
          ))}
          <Upload label={t('look:ownIcon')} on={look.icon === 'own'} onFile={(f) => void upload(f, 'icon')} />
        </Choices>

        <div>
          <Choices label={t('look:color')} className="grid-cols-5 sm:grid-cols-10">
            {swatches.map((c) => (
              <Choice key={c} name={c} on={look.accent === c} onPick={() => set({ accent: c })}>
                <span className="block h-11" style={{ background: c }} />
              </Choice>
            ))}
          </Choices>
          <label className="mt-2 flex min-h-11 items-center gap-3 text-sm">
            <input
              type="color"
              value={look.accent}
              onChange={(e) => set({ accent: e.target.value })}
              className="h-9 w-14 rounded border border-border bg-surface"
            />
            {t('look:otherColor')}
          </label>
          {adjusted && <p className="text-sm text-muted">{t('look:adjusted')}</p>}
        </div>

        {(list.data?.icon || list.data?.message) && (
          <div className="flex flex-col gap-3 border-t border-border pt-4">
            <p className="text-sm font-medium">{t('look:serverList')}</p>
            {list.data.icon && (
              <Toggle
                label={t('look:useIcon')}
                hint={list.data.hasIcon ? t('look:useIconReplaces') : t('look:useIconHint')}
                checked={useIcon}
                onChange={setUseIcon}
              />
            )}
            {list.data.message && (
              <Toggle
                label={t('look:useText')}
                hint={
                  list.data.current ? t('look:useTextReplaces', { current: list.data.current }) : t('look:useTextHint')
                }
                checked={useText}
                onChange={setUseText}
              />
            )}
          </div>
        )}
        {problem && <Alert tone="critical">{problem}</Alert>}
      </div>
    </Dialog>
  )
}

function Choices({ label, className, children }: { label: string; className: string; children: ReactNode }) {
  return (
    <fieldset>
      <legend className="mb-1.5 text-sm font-medium">{label}</legend>
      <div className={`grid gap-2 ${className}`}>{children}</div>
    </fieldset>
  )
}

const frame = (on: boolean) =>
  `block min-h-11 w-full overflow-hidden rounded-lg border-2 ${on ? 'border-fg' : 'border-border hover:border-muted'}`

function Choice({
  name,
  on,
  onPick,
  children,
}: {
  name: string
  on: boolean
  onPick: () => void
  children: ReactNode
}) {
  return (
    <button type="button" aria-pressed={on} aria-label={name} title={name} onClick={onPick} className={frame(on)}>
      {children}
    </button>
  )
}

function Upload({ label, on, onFile }: { label: string; on: boolean; onFile: (f?: File) => void }) {
  const id = useId()
  return (
    <div className="relative">
      <input
        id={id}
        type="file"
        accept="image/png,image/jpeg,image/webp"
        className="peer absolute inset-0 cursor-pointer opacity-0"
        onChange={(e) => {
          onFile(e.target.files?.[0])
          e.target.value = ''
        }}
      />
      <label
        htmlFor={id}
        title={label}
        className={`${frame(on)} flex h-[3.25rem] cursor-pointer items-center justify-center peer-focus-visible:outline-2 peer-focus-visible:outline-accent`}
      >
        <ImagePlus className="size-5" aria-hidden />
        <span className="sr-only">{label}</span>
      </label>
    </div>
  )
}
