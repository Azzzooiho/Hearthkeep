// SPDX-License-Identifier: AGPL-3.0-or-later
import { keepPreviousData, queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { gameWords } from '../lib/games'
import { api, ApiError, csrfHeader, type Problem, unwrap, type Schemas } from './client'

export type Template = Schemas['TemplateView']
export type Setting = Schemas['Setting']
export type Instance = Schemas['InstanceView']
export type InstanceState = Instance['state']
export type FileEntry = Schemas['FileView']
export type MetricsRange = '1h' | '6h' | '24h' | '7d' | '30d'

export const templatesQuery = queryOptions({
  queryKey: ['templates'],
  queryFn: async () => gameWords(unwrap(await api.GET('/templates')).templates),
  staleTime: 5 * 60_000,
})

export type GameVersion = Schemas['GameVersion']
export type VersionList = Schemas['VersionList']
export type VersionCheck = Schemas['VersionCheck']
export type ModCheck = Schemas['ModCheck']

export const versionsQuery = (templateId: string, flavor: string) =>
  queryOptions({
    queryKey: ['templates', templateId, 'versions', flavor],
    queryFn: async () =>
      unwrap(await api.GET('/templates/{id}/versions', { params: { path: { id: templateId }, query: { flavor } } })),
    staleTime: 10 * 60_000,
    retry: 1,
  })

/** What installing one version means: the exact build and Java version. */
export const versionDetailsQuery = (templateId: string, flavor: string, version: string) =>
  queryOptions({
    queryKey: ['templates', templateId, 'versions', flavor, version],
    queryFn: async () =>
      unwrap(
        await api.GET('/templates/{id}/versions/{version}', {
          params: { path: { id: templateId, version }, query: { flavor } },
        }),
      ),
    staleTime: 10 * 60_000,
    retry: false,
  })

/** What changing the version would do. Leave out `to` for what the settings ask for. */
export const versionCheckQuery = (id: string, to?: { flavor?: string; version: string }) =>
  queryOptions({
    queryKey: ['version-check', id, to?.flavor ?? '', to?.version ?? ''],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/version-check', { params: { path: { id }, query: to ?? {} } })),
    // Always ask again: plugins and versions change.
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })

export function useChangeVersion(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ check, acceptDowngrade }: { check: VersionCheck; acceptDowngrade: boolean }) =>
      unwrap(
        await api.POST('/instances/{id}/version', {
          params: { path: { id } },
          body: { version: check.asked, flavor: check.to.flavor, confirm: check.confirm, acceptDowngrade },
        }),
      ),
    onSuccess: (inst) => {
      void qc.invalidateQueries({ queryKey: ['instances'] })
      qc.setQueryData(instanceQuery(id).queryKey, inst)
    },
  })
}

/** Instances change state on their own (crashes, installs), so poll gently. */
export const instancesQuery = queryOptions({
  queryKey: ['instances'],
  queryFn: async () => gameWords(unwrap(await api.GET('/instances')).instances),
  refetchInterval: 5_000,
})

export const instanceQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id],
    queryFn: async () => gameWords(unwrap(await api.GET('/instances/{id}', { params: { path: { id } } }))),
    refetchInterval: 5_000,
  })

const liveUsageQuery = queryOptions({
  queryKey: ['usage'],
  queryFn: async () => unwrap(await api.GET('/usage')).servers,
  refetchInterval: 1_000,
  retry: false,
})

/**
 * What a server uses this second. All parts of a page share one small request, and it pauses while the
 * page is in the background. Without an answer, the last known numbers are given with `live: false`.
 */
export function useLiveUsage(inst: Instance) {
  const on = ['starting', 'running', 'stopping'].includes(inst.state)
  const { data, isError } = useQuery({ ...liveUsageQuery, enabled: on })
  const now = on ? data?.[inst.id] : undefined
  return { usage: now ?? (on ? inst.usage : undefined), live: !!now && !isError }
}

export const settingsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'settings'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/settings', { params: { path: { id } } })),
  })

export const networkQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'network'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/network', { params: { path: { id } } })),
  })

export const metricsQuery = (id: string, range: MetricsRange) =>
  queryOptions({
    queryKey: ['instances', id, 'metrics', range],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/metrics', { params: { path: { id }, query: { range } } })),
    refetchInterval: range === '1h' ? 5_000 : 60_000,
    placeholderData: keepPreviousData,
  })

export const filesQuery = (id: string, path: string) =>
  queryOptions({
    queryKey: ['instances', id, 'files', path],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/files', { params: { path: { id }, query: { path } } })),
  })

export const textFileQuery = (id: string, path: string) =>
  queryOptions({
    queryKey: ['instances', id, 'text', path],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/files/text', { params: { path: { id }, query: { path } } })),
    // An open editor must not be refreshed under the user's cursor.
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    retry: false,
  })

function useInvalidateInstance(id?: string) {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: ['instances'], exact: true })
    if (id) void qc.invalidateQueries({ queryKey: ['instances', id] })
  }
}

export type CreateInstance = Schemas['CreateInputBody']

export function useCreateInstance() {
  const invalidate = useInvalidateInstance()
  return useMutation({
    mutationFn: async (body: CreateInstance) => unwrap(await api.POST('/instances', { body })),
    onSuccess: invalidate,
  })
}

export type Action = 'start' | 'stop' | 'restart' | 'kill' | 'install'

export function useInstanceAction(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ action, force }: { action: Action; force?: boolean }) =>
      unwrap(
        await api.POST('/instances/{id}/actions/{action}', {
          params: { path: { id, action }, query: force ? { force } : {} },
        }),
      ),
    onSuccess: (inst) => {
      qc.setQueryData(instanceQuery(id).queryKey, inst)
      void qc.invalidateQueries({ queryKey: ['instances'], exact: true })
    },
  })
}

export interface MemoryShortage {
  need: number
  free: number
  total: number
  stoppable: { id: string; name: string; frees: number; enough: boolean; players?: number; canStop: boolean }[]
}

/** The details of a refused start when memory is short, or null for other errors. */
export function memoryShortage(error: unknown): MemoryShortage | null {
  if (!(error instanceof ApiError) || error.status !== 409) return null
  const details = error.problem.errors ?? []
  const main = details.find((d) => d.location === 'memory')?.value as Omit<MemoryShortage, 'stoppable'> | undefined
  if (!main) return null
  return {
    ...main,
    stoppable: details
      .filter((d) => d.location === 'memory.stop')
      .map((d) => d.value as MemoryShortage['stoppable'][0]),
  }
}

export const resourcesQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'resources'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/resources', { params: { path: { id } } })),
    refetchInterval: 60_000,
  })

export function useCountdown(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (minutes: number) =>
      unwrap(await api.POST('/instances/{id}/countdown', { params: { path: { id } }, body: { minutes } })),
    onSuccess: (inst) => qc.setQueryData(instanceQuery(id).queryKey, inst),
  })
}

export function useCancelCountdown(id: string) {
  const invalidate = useInvalidateInstance(id)
  return useMutation({
    mutationFn: async () => {
      const res = await api.DELETE('/instances/{id}/countdown', { params: { path: { id } } })
      if (!res.response.ok) unwrap(res)
    },
    onSettled: invalidate,
  })
}

export function usePatchInstance(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: Schemas['PatchInputBody']) =>
      unwrap(await api.PATCH('/instances/{id}', { params: { path: { id } }, body })),
    onSuccess: (inst) => {
      qc.setQueryData(instanceQuery(id).queryKey, inst)
      void qc.invalidateQueries({ queryKey: ['instances'], exact: true })
    },
  })
}

export function useDeleteInstance(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => {
      const res = await api.DELETE('/instances/{id}', { params: { path: { id } } })
      if (!res.response.ok) unwrap(res)
    },
    onSuccess: () => {
      qc.removeQueries({ queryKey: ['instances', id] })
      void qc.invalidateQueries({ queryKey: ['instances'], exact: true })
    },
  })
}

export function useCloneInstance(id: string) {
  const invalidate = useInvalidateInstance()
  return useMutation({
    mutationFn: async (name: string) =>
      unwrap(await api.POST('/instances/{id}/clone', { params: { path: { id } }, body: { name } })),
    onSuccess: invalidate,
  })
}

export function useSaveSettings(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (values: Record<string, unknown>) =>
      unwrap(await api.PUT('/instances/{id}/settings', { params: { path: { id } }, body: { values } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['instances', id, 'settings'] })
      void qc.invalidateQueries({ queryKey: ['instances', id, 'text'] })
    },
  })
}

export function useSetPorts(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (ports: Record<string, number>) =>
      unwrap(await api.PUT('/instances/{id}/ports', { params: { path: { id } }, body: { ports } })),
    onSuccess: (inst) => {
      qc.setQueryData(instanceQuery(id).queryKey, inst)
      void qc.invalidateQueries({ queryKey: ['instances', id, 'network'] })
    },
  })
}

export function useSaveTextFile(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { path: string; content: string; hash?: string }) =>
      unwrap(await api.PUT('/instances/{id}/files/text', { params: { path: { id } }, body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['instances', id, 'settings'] })
      void qc.invalidateQueries({ queryKey: ['instances', id, 'history'] })
      void qc.invalidateQueries({ queryKey: ['instances', id, 'files'] })
    },
  })
}

/** File operations that change a directory listing. */
export function useFileOps(id: string) {
  const qc = useQueryClient()
  const onSuccess = () => {
    void qc.invalidateQueries({ queryKey: ['instances', id, 'files'] })
    void qc.invalidateQueries({ queryKey: ['instances', id, 'text'] })
  }
  const p = { params: { path: { id } } }
  return {
    mkdir: useMutation({
      mutationFn: async (path: string) => {
        const r = await api.POST('/instances/{id}/files/mkdir', { ...p, body: { path } })
        if (!r.response.ok) unwrap(r)
      },
      onSuccess,
    }),
    move: useMutation({
      mutationFn: async (body: { from: string; to: string }) => {
        const r = await api.POST('/instances/{id}/files/move', { ...p, body })
        if (!r.response.ok) unwrap(r)
      },
      onSuccess,
    }),
    remove: useMutation({
      mutationFn: async (paths: string[]) => {
        const r = await api.POST('/instances/{id}/files/delete', { ...p, body: { paths } })
        if (!r.response.ok) unwrap(r)
      },
      onSuccess,
    }),
    extract: useMutation({
      mutationFn: async (body: { path: string; destination: string }) =>
        unwrap(await api.POST('/instances/{id}/files/extract', { ...p, body })),
      onSuccess,
    }),
    compress: useMutation({
      mutationFn: async (body: { paths: string[]; destination: string }) =>
        unwrap(await api.POST('/instances/{id}/files/compress', { ...p, body })),
      onSuccess,
    }),
  }
}

/** The server accepts upload chunks up to 8 MiB; stay below it. */
export const UPLOAD_CHUNK = 4 << 20

/**
 * Upload a file in chunks. The file only appears under its name once the
 * last chunk arrives, so an interrupted upload never leaves half a file.
 */
export const uploadFile = (
  id: string,
  path: string,
  file: Blob,
  onProgress?: (sent: number) => void,
  signal?: AbortSignal,
): Promise<void> => sendChunks(`/instances/${encodeURIComponent(id)}/files/upload`, { path }, file, onProgress, signal)

/** Sends one part of a file. */
export async function putChunk(endpoint: string, query: Record<string, string>, body: Blob, signal?: AbortSignal) {
  const res = await globalThis.fetch(`${window.location.origin}/api/v1${endpoint}?${new URLSearchParams(query)}`, {
    method: 'PUT',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/octet-stream', ...csrfHeader() },
    body,
    signal,
  })
  if (!res.ok) throw new ApiError(res.status, (await res.json().catch(() => ({}))) as Problem)
  return res
}

/** Send a file to an endpoint that takes chunks with an offset. */
export async function sendChunks(
  endpoint: string,
  query: Record<string, string>,
  file: Blob,
  onProgress?: (sent: number) => void,
  signal?: AbortSignal,
): Promise<void> {
  let offset = 0
  do {
    const chunk = file.slice(offset, offset + UPLOAD_CHUNK)
    const final = offset + chunk.size >= file.size
    await putChunk(endpoint, { ...query, offset: String(offset), final: String(final) }, chunk, signal)
    offset += chunk.size
    onProgress?.(offset)
  } while (offset < file.size)
}

export function downloadUrl(id: string, path: string): string {
  return `/api/v1/instances/${encodeURIComponent(id)}/files/download?${new URLSearchParams({ path })}`
}

export const sftpQuery = queryOptions({
  queryKey: ['sftp'],
  queryFn: async () => unwrap(await api.GET('/sftp')),
  staleTime: 10 * 60_000,
})
