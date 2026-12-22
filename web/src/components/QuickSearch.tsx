// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { Boxes, FileText, Folder, PanelsTopLeft, Search, SlidersHorizontal, type LucideIcon } from 'lucide-react'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { fileSearchQuery } from '../api/activity'
import { instancesQuery, templatesQuery } from '../api/instances'
import { pages, serverTabs } from '../lib/nav'
import { can } from '../lib/permissions'
import { score } from '../lib/search'
import { t } from '../lib/i18n'

interface Hit {
  key: string
  label: string
  /** Where it is, such as the server's name. */
  context: string
  icon: LucideIcon
  to: string
  params?: { id: string }
  search?: Record<string, string | undefined>
}

const MAX_HITS = 12

function useDebounced(v: string, ms: number) {
  const [d, setD] = useState(v)
  useEffect(() => {
    const tpl = setTimeout(() => setD(v), ms)
    return () => clearTimeout(tpl)
  }, [v, ms])
  return d
}

/** Everything that can be jumped to without asking the server. */
function useTargets(): Hit[] {
  const { session } = useRouteContext({ from: '/app' })
  const { data: servers } = useQuery(instancesQuery)
  const { data: templates } = useQuery(templatesQuery)
  const isAdmin = session.user.isAdmin
  return useMemo(() => {
    const out: Hit[] = (servers ?? []).map((s) => ({
      key: s.id,
      label: s.name,
      context: s.templateName,
      icon: Boxes,
      to: '/instances/$id',
      params: { id: s.id },
    }))
    for (const p of pages) {
      if (!p.adminOnly || isAdmin)
        out.push({ key: p.to, label: p.label, context: t('quickSearch:page'), icon: p.icon, to: p.to })
    }
    for (const s of servers ?? []) {
      const tpl = templates?.find((x) => x.id === s.templateId)
      for (const tab of serverTabs(s, tpl, isAdmin)) {
        out.push({
          key: `${s.id}${tab.to}`,
          label: tab.label,
          context: s.name,
          icon: PanelsTopLeft,
          to: tab.to,
          params: { id: s.id },
        })
      }
      if (!tpl || !can(s, 'settings')) continue
      for (const f of tpl.settings) {
        out.push({
          key: `${s.id}:${f.key}`,
          label: f.label,
          context: t('quickSearch:setting', { name: s.name }),
          icon: SlidersHorizontal,
          to: '/instances/$id/settings',
          params: { id: s.id },
          search: { find: f.key },
        })
      }
    }
    return out
  }, [servers, templates, isAdmin])
}

/** A search box over the page (Ctrl+K) that jumps to servers, tabs, settings and files. */
export function QuickSearch({ onClose }: { onClose: () => void }) {
  const navigate = useNavigate()
  const listId = useId()
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLUListElement>(null)
  const [text, setText] = useState('')
  const [active, setActive] = useState(0)
  const targets = useTargets()
  const query = text.trim()
  const asked = useDebounced(query, 250)
  const files = useQuery(fileSearchQuery(asked))

  const hits = useMemo(() => {
    if (!query) return targets.slice(0, MAX_HITS)
    return targets
      .map((hit) => ({ hit, n: score(query, hit.label, hit.context) }))
      .filter((x) => x.n > 0)
      .sort((a, b) => b.n - a.n)
      .slice(0, MAX_HITS)
      .map((x) => x.hit)
  }, [targets, query])
  const found: Hit[] = (query.length >= 2 && asked === query ? (files.data ?? []) : []).map((f) => ({
    key: `${f.instanceId}/${f.path}`,
    label: f.path,
    context: f.instance,
    icon: f.isDir ? Folder : FileText,
    to: '/instances/$id/files',
    params: { id: f.instanceId },
    search: f.isDir ? { path: f.path } : { path: f.path.split('/').slice(0, -1).join('/'), edit: f.path },
  }))
  const all = [...hits, ...found]
  const at = Math.min(active, all.length - 1)
  const searching = query.length >= 2 && (asked !== query || files.isFetching)

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    input.current?.focus()
    return () => before?.focus?.()
  }, [])
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' })
  }, [at])

  const go = (h: Hit) => {
    onClose()
    void navigate({ to: h.to, params: h.params, search: h.search ?? {} } as never)
  }
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') onClose()
    else if (e.key === 'ArrowDown' && all.length) setActive((at + 1) % all.length)
    else if (e.key === 'ArrowUp' && all.length) setActive((at - 1 + all.length) % all.length)
    else if (e.key === 'Enter' && !e.nativeEvent.isComposing && all[at]) go(all[at])
    else if (e.key !== 'Tab') return
    e.preventDefault()
  }

  return (
    <div className="fixed inset-0 z-40 flex items-start justify-center sm:p-4 sm:pt-[12vh]">
      <div className="absolute inset-0 bg-black/50" onClick={onClose} />
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t('quickSearch:quickSearch')}
        onKeyDown={onKey}
        className="relative flex max-h-full w-full flex-col border border-border bg-surface shadow-xl sm:max-h-[70vh] sm:max-w-xl sm:rounded-2xl"
      >
        <div className="flex items-center gap-3 border-b border-border px-4">
          <Search className="size-5 shrink-0 text-muted" aria-hidden />
          <input
            ref={input}
            role="combobox"
            aria-label={t('quickSearch:searchServersPagesSettingsAnd')}
            aria-expanded="true"
            aria-controls={listId}
            aria-activedescendant={at >= 0 ? `${listId}-${at}` : undefined}
            autoComplete="off"
            spellCheck={false}
            placeholder={t('quickSearch:serverSettingFile')}
            value={text}
            onChange={(e) => {
              setText(e.target.value)
              setActive(0)
            }}
            className="min-h-14 min-w-0 flex-1 bg-transparent text-base !outline-none placeholder:text-muted"
          />
          <button type="button" onClick={onClose} className="min-h-11 px-2 text-sm text-muted hover:text-fg">
            {t('quickSearch:close')}
          </button>
        </div>
        <ul ref={list} id={listId} role="listbox" aria-label={t('quickSearch:results')} className="overflow-y-auto p-2">
          {all.map((h, i) => (
            <li
              key={h.key}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === at}
              onClick={() => go(h)}
              onMouseMove={() => i !== at && setActive(i)}
              className={clsx(
                'flex min-h-11 cursor-pointer items-center gap-3 rounded-lg px-3 py-1.5 text-sm',
                i === at && 'bg-surface-2',
              )}
            >
              <h.icon className="size-4 shrink-0 text-muted" aria-hidden />
              <span className="min-w-0 flex-1 break-words">{h.label}</span>
              <span className="max-w-[45%] shrink-0 truncate text-xs text-muted">{h.context}</span>
            </li>
          ))}
        </ul>
        <p role="status" className="px-5 pb-3 text-xs text-muted empty:hidden">
          {searching
            ? t('quickSearch:searchingFiles')
            : files.error && query
              ? t('quickSearch:filesCouldNotBeSearched', { message: files.error.message })
              : query && !all.length
                ? t('quickSearch:nothingFound')
                : ''}
        </p>
      </div>
    </div>
  )
}
