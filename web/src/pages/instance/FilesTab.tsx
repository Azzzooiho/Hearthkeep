// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useParams, useSearch } from '@tanstack/react-router'
import clsx from 'clsx'
import {
  ArrowLeft,
  Archive,
  ChevronRight,
  Download,
  File as FileIcon,
  FileText,
  Folder,
  FolderPlus,
  HardDriveUpload,
  History,
  Link2,
  MoreHorizontal,
  PackageOpen,
  Pencil,
  Trash2,
  Upload,
} from 'lucide-react'
import { useRef, useState } from 'react'
import {
  downloadUrl,
  filesQuery,
  instanceQuery,
  sftpQuery,
  uploadFile,
  useFileOps,
  type FileEntry,
} from '../../api/instances'
import { CopyLine } from '../../components/CopyLine'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { DropZone } from '../../components/DropZone'
import { FileHistory } from '../../components/FileHistory'
import { TextFileEditor } from '../../components/TextFileEditor'
import { Alert, Button, Card, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { isArchive, joinPath, looksLikeText, parentPath } from '../../lib/instances'
import { can } from '../../lib/permissions'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

export function FilesTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { path = '', edit } = useSearch({ from: '/app/instances/$id/files' })
  const { data: inst } = useQuery(instanceQuery(id))
  const writable = can(inst, 'files.write')
  if (edit) return <EditView id={id} path={edit} writable={writable} />
  return (
    <div className="flex flex-col gap-4">
      <Browser id={id} dir={path} writable={writable} />
      {inst && <SFTPCard serverName={inst.name} writable={writable} />}
    </div>
  )
}

/** How to reach these files with an SFTP app such as FileZilla. */
function SFTPCard({ serverName, writable }: { serverName: string; writable: boolean }) {
  const { data } = useQuery(sftpQuery)
  if (!data) return null
  return (
    <Card>
      <details>
        <summary className="flex min-h-11 cursor-pointer items-center gap-2 font-medium">
          <HardDriveUpload className="size-4" aria-hidden /> {t('files:useAnAppLikeFilezilla')}
        </summary>
        {!data.enabled ? (
          <p className="mt-2 text-sm text-muted">{t('files:sftpIsTurnedOffOn')}</p>
        ) : (
          <div className="mt-3 flex flex-col gap-3 text-sm">
            <p>
              <Trans i18nKey="files:handyForBigUploadsSuch" components={{ 1: <strong /> }} />
            </p>
            <dl className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-2">
              <dt className="text-muted">{t('files:host')}</dt>
              <dd>
                <CopyLine text={window.location.hostname} label={t('files:copyHost')} />
              </dd>
              <dt className="text-muted">{t('files:port')}</dt>
              <dd className="font-mono">{data.port}</dd>
              <dt className="text-muted">{t('files:username')}</dt>
              <dd className="font-mono">{data.username}</dd>
              <dt className="text-muted">{t('files:password')}</dt>
              <dd>{t('files:yourPanelPassword')}</dd>
            </dl>
            <p>
              <Trans
                i18nKey="files:youllSeeAFolderCalled"
                values={{ serverName, value: !writable && ' ' + t('files:youCanDownloadFilesHere') }}
                components={{ 1: <strong /> }}
              />
            </p>
            <p className="text-muted">{t('files:theFirstTimeTheApp')}</p>
            <CopyLine text={data.fingerprint} label={t('files:copyFingerprint')} />
          </div>
        )}
      </details>
    </Card>
  )
}

function EditView({ id, path, writable }: { id: string; path: string; writable: boolean }) {
  const navigate = useNavigate()
  const [history, setHistory] = useState(false)
  return (
    <Card>
      <TextFileEditor
        id={id}
        path={path}
        readOnly={!writable}
        toolbar={
          <>
            <Button
              variant="ghost"
              className="px-3"
              icon={<ArrowLeft className="size-4" />}
              onClick={() =>
                void navigate({
                  to: '/instances/$id/files',
                  params: { id },
                  search: parentPath(path) ? { path: parentPath(path) } : {},
                })
              }
            >
              {t('files:back')}
            </Button>
            <span className="min-w-0 truncate font-mono text-sm">{path}</span>
            <Button
              variant="ghost"
              icon={<History className="size-4" />}
              aria-expanded={history}
              onClick={() => setHistory(!history)}
            >
              {t('files:history')}
            </Button>
          </>
        }
      />
      {history && (
        <div className="mt-4">
          <FileHistory id={id} path={path} editable={writable} />
        </div>
      )}
    </Card>
  )
}

type Pending =
  | { kind: 'mkdir' }
  | { kind: 'rename'; entry: FileEntry }
  | { kind: 'delete'; paths: string[] }
  | { kind: 'compress'; paths: string[] }
  | { kind: 'extract'; entry: FileEntry }

interface UploadState {
  name: string
  sent: number
  total: number
}

function Browser({ id, dir, writable }: { id: string; dir: string; writable: boolean }) {
  const navigate = useNavigate()
  const list = useQuery(filesQuery(id, dir))
  const ops = useFileOps(id)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [pending, setPending] = useState<Pending | null>(null)
  const [input, setInput] = useState('')
  const [opError, setOpError] = useState('')
  const [notice, setNotice] = useState('')
  const [upload, setUpload] = useState<UploadState | null>(null)
  const [menu, setMenu] = useState<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const abort = useRef<AbortController | null>(null)

  const go = (p: string) => {
    setSelected(new Set())
    void navigate({ to: '/instances/$id/files', params: { id }, search: p ? { path: p } : {} })
  }
  const open = (e: FileEntry) =>
    void navigate({ to: '/instances/$id/files', params: { id }, search: { path: dir || undefined, edit: e.path } })

  const entries = [...(list.data?.entries ?? [])].sort((a, b) =>
    a.isDir === b.isDir ? a.name.localeCompare(b.name) : a.isDir ? -1 : 1,
  )
  const crumbs = dir ? dir.split('/') : []

  const start = (p: Pending, initial = '') => {
    setOpError('')
    setNotice('')
    setInput(initial)
    setPending(p)
    setMenu(null)
  }
  const fail = (e: Error) => setOpError(e.message)
  const done = (msg = '') => {
    setPending(null)
    setSelected(new Set())
    setNotice(msg)
  }

  const onUpload = async (files: FileList | null) => {
    if (!files?.length) return
    setOpError('')
    setNotice('')
    const ctl = new AbortController()
    abort.current = ctl
    try {
      for (const f of Array.from(files)) {
        setUpload({ name: f.name, sent: 0, total: f.size })
        await uploadFile(
          id,
          joinPath(dir, f.name),
          f,
          (sent) => setUpload({ name: f.name, sent, total: f.size }),
          ctl.signal,
        )
      }
      setNotice(
        files.length === 1
          ? t('files:uploaded', { name: files[0]!.name })
          : t('files:uploadedFiles', { number: files.length }),
      )
    } catch (e) {
      setOpError(ctl.signal.aborted ? t('files:uploadCancelled') : (e as Error).message)
    } finally {
      setUpload(null)
      abort.current = null
      if (fileInput.current) fileInput.current.value = ''
      void list.refetch()
    }
  }

  const toggle = (p: string) =>
    setSelected((s) => {
      const n = new Set(s)
      if (n.has(p)) n.delete(p)
      else n.add(p)
      return n
    })
  const allSelected = entries.length > 0 && entries.every((e) => selected.has(e.path))

  const busy =
    ops.mkdir.isPending || ops.move.isPending || ops.remove.isPending || ops.extract.isPending || ops.compress.isPending

  return (
    <DropZone onFiles={(f) => void onUpload(f)} disabled={!writable || !!upload}>
      <Card className="!p-0">
        {/* Toolbar */}
        <div className="flex flex-wrap items-center gap-2 border-b border-border p-3">
          <nav aria-label={t('files:folder')} className="flex min-w-0 flex-1 flex-wrap items-center gap-0.5 text-sm">
            <button
              type="button"
              onClick={() => go('')}
              className="min-h-9 rounded px-1.5 font-medium hover:bg-surface-2"
            >
              {t('files:data')}
            </button>
            {crumbs.map((c, i) => (
              <span key={i} className="flex items-center gap-0.5">
                <ChevronRight className="size-3.5 text-muted" aria-hidden />
                <button
                  type="button"
                  onClick={() => go(crumbs.slice(0, i + 1).join('/'))}
                  className="min-h-9 max-w-40 truncate rounded px-1.5 hover:bg-surface-2"
                  aria-current={i === crumbs.length - 1 ? 'page' : undefined}
                >
                  {c}
                </button>
              </span>
            ))}
          </nav>
          <div className="flex flex-wrap gap-2">
            {!writable ? null : selected.size > 0 ? (
              <>
                <Button
                  variant="secondary"
                  icon={<Archive className="size-4" />}
                  onClick={() => start({ kind: 'compress', paths: [...selected] }, 'archive.zip')}
                >
                  {t('files:zip', { size: selected.size })}
                </Button>
                <Button
                  variant="danger"
                  icon={<Trash2 className="size-4" />}
                  onClick={() => start({ kind: 'delete', paths: [...selected] })}
                >
                  {t('files:delete', { size: selected.size })}
                </Button>
              </>
            ) : (
              <>
                <Button
                  variant="secondary"
                  icon={<FolderPlus className="size-4" />}
                  onClick={() => start({ kind: 'mkdir' })}
                >
                  {t('files:newFolder')}
                </Button>
                <Button
                  icon={<Upload className="size-4" />}
                  onClick={() => fileInput.current?.click()}
                  disabled={!!upload}
                >
                  {t('files:upload')}
                </Button>
              </>
            )}
            <input ref={fileInput} type="file" multiple hidden onChange={(e) => void onUpload(e.target.files)} />
          </div>
        </div>

        {upload && (
          <div className="flex items-center gap-3 border-b border-border p-3 text-sm">
            <div className="min-w-0 flex-1">
              <p className="truncate">{t('files:uploading', { name: upload.name })}</p>
              <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-surface-2">
                <div
                  className="h-full bg-accent transition-all"
                  style={{ width: `${upload.total ? (upload.sent / upload.total) * 100 : 100}%` }}
                />
              </div>
            </div>
            <span className="text-muted tabular-nums">
              {formatBytes(upload.sent)} / {formatBytes(upload.total)}
            </span>
            <Button variant="ghost" onClick={() => abort.current?.abort()}>
              {t('files:cancel')}
            </Button>
          </div>
        )}
        {(opError || notice) && !pending && (
          <div className="border-b border-border p-3">
            <Alert tone={opError ? 'critical' : 'info'}>{opError || notice}</Alert>
          </div>
        )}

        {/* Listing */}
        {list.isPending ? (
          <Spinner label={t('files:listingFiles')} />
        ) : list.error ? (
          <div className="p-3">
            <Alert tone="critical" title={t('files:couldNotListThisFolder')}>
              {list.error.message}
            </Alert>
          </div>
        ) : (
          <table className="w-full table-fixed text-sm">
            <thead className="sr-only sm:not-sr-only">
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="w-12 p-2 pl-3">
                  {writable && (
                    <input
                      type="checkbox"
                      aria-label={t('files:selectAll')}
                      checked={allSelected}
                      onChange={() => setSelected(allSelected ? new Set() : new Set(entries.map((e) => e.path)))}
                      className="size-4 accent-[var(--hk-accent)]"
                    />
                  )}
                </th>
                <th className="p-2 font-medium">{t('files:name')}</th>
                <th className="hidden w-28 p-2 text-right font-medium sm:table-cell">{t('files:size')}</th>
                <th className="hidden w-44 p-2 font-medium md:table-cell">{t('files:changed')}</th>
                <th className="w-14 p-2">
                  <span className="sr-only">{t('files:actions')}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {dir && (
                <tr className="border-b border-border/60">
                  <td />
                  <td colSpan={4} className="p-0">
                    <button
                      type="button"
                      onClick={() => go(parentPath(dir))}
                      className="flex min-h-11 w-full items-center gap-2 px-2 text-muted hover:text-fg"
                    >
                      <ArrowLeft className="size-4" aria-hidden /> {t('files:upOneFolder')}
                    </button>
                  </td>
                </tr>
              )}
              {entries.length === 0 && (
                <tr>
                  <td colSpan={5} className="p-6 text-center text-muted">
                    {t('files:thisFolderIsEmpty', { writable: writable && ' ' + t('files:dropFilesHereToUpload') })}
                  </td>
                </tr>
              )}
              {entries.map((e) => {
                const Icon = e.symlink ? Link2 : e.isDir ? Folder : looksLikeText(e.name) ? FileText : FileIcon
                const canOpen = !e.symlink && (e.isDir || looksLikeText(e.name))
                return (
                  <tr key={e.path} className={clsx('border-b border-border/60', selected.has(e.path) && 'bg-accent/5')}>
                    <td className="p-2 pl-3">
                      {writable && (
                        <input
                          type="checkbox"
                          aria-label={t('files:select', { name: e.name })}
                          checked={selected.has(e.path)}
                          onChange={() => toggle(e.path)}
                          className="size-4 accent-[var(--hk-accent)]"
                        />
                      )}
                    </td>
                    <td className="p-0">
                      <button
                        type="button"
                        disabled={!canOpen}
                        onClick={() => (e.isDir ? go(e.path) : open(e))}
                        className="flex min-h-11 w-full min-w-0 items-center gap-2 px-2 text-left enabled:hover:text-accent disabled:cursor-default"
                        title={e.symlink ? t('files:symbolicLinksAreNotFollowed') : undefined}
                      >
                        <Icon className={clsx('size-4 shrink-0', e.isDir ? 'text-accent' : 'text-muted')} aria-hidden />
                        <span className="truncate">{e.name}</span>
                        <span className="ml-auto pl-2 text-xs text-muted tabular-nums sm:hidden">
                          {e.isDir ? '' : formatBytes(e.size)}
                        </span>
                      </button>
                    </td>
                    <td className="hidden p-2 text-right text-muted tabular-nums sm:table-cell">
                      {e.isDir ? '' : formatBytes(e.size)}
                    </td>
                    <td className="hidden p-2 text-muted md:table-cell">{new Date(e.modifiedAt).toLocaleString()}</td>
                    <td className="relative p-1 text-right">
                      <Button
                        variant="ghost"
                        className="px-3"
                        aria-label={t('files:actionsFor', { name: e.name })}
                        aria-expanded={menu === e.path}
                        onClick={() => setMenu(menu === e.path ? null : e.path)}
                      >
                        <MoreHorizontal className="size-4" />
                      </Button>
                      {menu === e.path && (
                        <RowMenu
                          onClose={() => setMenu(null)}
                          items={[
                            !e.isDir &&
                              canOpen && {
                                label: writable ? t('files:edit') : t('files:view'),
                                icon: Pencil,
                                onClick: () => open(e),
                              },
                            !e.isDir && { label: t('files:download'), icon: Download, href: downloadUrl(id, e.path) },
                            writable &&
                              isArchive(e.name) && {
                                label: t('files:extractHere'),
                                icon: PackageOpen,
                                onClick: () => start({ kind: 'extract', entry: e }, dir),
                              },
                            writable && {
                              label: t('files:renameOrMove'),
                              icon: Pencil,
                              onClick: () => start({ kind: 'rename', entry: e }, e.path),
                            },
                            writable && {
                              label: t('files:zip2'),
                              icon: Archive,
                              onClick: () => start({ kind: 'compress', paths: [e.path] }, `${e.name}.zip`),
                            },
                            writable && {
                              label: t('files:delete2'),
                              icon: Trash2,
                              danger: true,
                              onClick: () => start({ kind: 'delete', paths: [e.path] }),
                            },
                          ]}
                        />
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}

        {/* Dialogs */}
        <Dialog
          open={
            pending?.kind === 'mkdir' ||
            pending?.kind === 'rename' ||
            pending?.kind === 'compress' ||
            pending?.kind === 'extract'
          }
          onClose={() => setPending(null)}
          title={
            pending?.kind === 'mkdir'
              ? t('files:newFolder')
              : pending?.kind === 'rename'
                ? t('files:renameOrMove2', { name: pending.entry.name })
                : pending?.kind === 'compress'
                  ? t('files:zipItems', { number: pending.paths.length, count: pending.paths.length })
                  : pending?.kind === 'extract'
                    ? t('files:extract', { name: pending.entry.name })
                    : ''
          }
          footer={
            <>
              <Button variant="secondary" onClick={() => setPending(null)}>
                {t('files:cancel')}
              </Button>
              <Button
                loading={busy}
                disabled={pending?.kind !== 'extract' && !input.trim()}
                onClick={() => {
                  if (!pending) return
                  const v = input.trim().replace(/^\/+/, '')
                  if (pending.kind === 'mkdir')
                    ops.mkdir.mutate(joinPath(dir, v), { onSuccess: () => done(), onError: fail })
                  if (pending.kind === 'rename')
                    ops.move.mutate({ from: pending.entry.path, to: v }, { onSuccess: () => done(), onError: fail })
                  if (pending.kind === 'compress')
                    ops.compress.mutate(
                      { paths: pending.paths, destination: joinPath(dir, v.endsWith('.zip') ? v : `${v}.zip`) },
                      {
                        onSuccess: (r) => done(t('files:zippedFiles', { files: r.files, bytes: formatBytes(r.bytes) })),
                        onError: fail,
                      },
                    )
                  if (pending.kind === 'extract')
                    ops.extract.mutate(
                      { path: pending.entry.path, destination: v },
                      {
                        onSuccess: (r) =>
                          done(t('files:extractedFiles', { files: r.files, bytes: formatBytes(r.bytes) })),
                        onError: fail,
                      },
                    )
                }}
              >
                {pending?.kind === 'mkdir'
                  ? t('files:create')
                  : pending?.kind === 'rename'
                    ? t('files:save')
                    : pending?.kind === 'compress'
                      ? t('files:zip2')
                      : t('files:extract2')}
              </Button>
            </>
          }
        >
          <div className="flex flex-col gap-3">
            <Field
              label={
                pending?.kind === 'mkdir'
                  ? t('files:folderName')
                  : pending?.kind === 'rename'
                    ? t('files:newPathFromTheData')
                    : pending?.kind === 'compress'
                      ? t('files:zipFileName')
                      : t('files:extractIntoEmptyIsThe')
              }
              value={input}
              onChange={(e) => setInput(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              hint={pending?.kind === 'extract' ? t('files:existingFilesWithTheSame') : undefined}
            />
            {opError && <Alert tone="critical">{opError}</Alert>}
          </div>
        </Dialog>
        <ConfirmDialog
          open={pending?.kind === 'delete'}
          onClose={() => setPending(null)}
          onConfirm={() =>
            pending?.kind === 'delete' && ops.remove.mutate(pending.paths, { onSuccess: () => done(), onError: fail })
          }
          title={t('files:delete3')}
          confirmLabel={t('files:delete2')}
          danger
          pending={ops.remove.isPending}
          error={opError}
        >
          {pending?.kind === 'delete' && (
            <>
              <p>
                {pending.paths.length === 1 ? (
                  <>
                    <Trans
                      i18nKey="files:isDeleted"
                      values={{ value: pending.paths[0] }}
                      components={{ 1: <span className="font-mono" /> }}
                    />
                  </>
                ) : (
                  t('files:itemsAreDeleted', { number: pending.paths.length })
                )}
                {t('files:foldersWithEverythingInThem')}
              </p>
            </>
          )}
        </ConfirmDialog>
      </Card>
    </DropZone>
  )
}

type MenuItem = {
  label: string
  icon: typeof Pencil
  onClick?: () => void
  href?: string
  danger?: boolean
}

function RowMenu({ items, onClose }: { items: (MenuItem | false | '')[]; onClose: () => void }) {
  return (
    <>
      <div className="fixed inset-0 z-10" onClick={onClose} aria-hidden />
      <ul
        role="menu"
        className="absolute right-2 z-20 mt-1 w-52 rounded-lg border border-border bg-surface p-1 text-left shadow-lg"
      >
        {items
          .filter((i): i is MenuItem => !!i)
          .map(({ label, icon: Icon, onClick, href, danger }) => (
            <li key={label} role="none">
              {href ? (
                <a
                  role="menuitem"
                  href={href}
                  download
                  onClick={onClose}
                  className="flex min-h-11 items-center gap-2 rounded-md px-3 hover:bg-surface-2"
                >
                  <Icon className="size-4" aria-hidden /> {label}
                </a>
              ) : (
                <button
                  type="button"
                  role="menuitem"
                  onClick={onClick}
                  className={clsx(
                    'flex min-h-11 w-full items-center gap-2 rounded-md px-3 hover:bg-surface-2',
                    danger && 'text-danger',
                  )}
                >
                  <Icon className="size-4" aria-hidden /> {label}
                </button>
              )}
            </li>
          ))}
      </ul>
    </>
  )
}
