// SPDX-License-Identifier: AGPL-3.0-or-later
import createClient, { type Middleware } from 'openapi-fetch'
import { known, t } from '../lib/i18n'
import type { components, paths } from './schema'

export type Schemas = components['schemas']

let csrfToken = ''

/** Remember the session's CSRF token; it is sent on every mutating request. */
export function setCsrfToken(token: string) {
  csrfToken = token
}

/** The CSRF header for requests made without the API client (uploads). */
export function csrfHeader(): Record<string, string> {
  return csrfToken ? { 'X-CSRF-Token': csrfToken } : {}
}

const unauthorizedListeners = new Set<() => void>()

/** Subscribe to 401 responses (the session ended). */
export function onUnauthorized(fn: () => void) {
  unauthorizedListeners.add(fn)
  return () => {
    unauthorizedListeners.delete(fn)
  }
}

const csrfMiddleware: Middleware = {
  onRequest({ request }) {
    if (!['GET', 'HEAD', 'OPTIONS'].includes(request.method) && csrfToken) {
      request.headers.set('X-CSRF-Token', csrfToken)
    }
    return request
  },
  onResponse({ response, schemaPath }) {
    if (response.status === 401 && schemaPath !== '/auth/login' && schemaPath !== '/setup') {
      unauthorizedListeners.forEach((fn) => fn())
    }
    return response
  },
}

export const api = createClient<paths>({
  baseUrl: `${window.location.origin}/api/v1`,
  credentials: 'same-origin',
  // Look fetch up on each call so tests can replace it.
  fetch: (req) => globalThis.fetch(req),
})
api.use(csrfMiddleware)

/** Problem details (RFC 9457) returned by the API on errors. */
export interface Problem {
  title?: string
  status?: number
  detail?: string
  /** Which text detail is, and the values in it (see locales/en/server.json). */
  code?: string
  values?: string[] | null
  errors?: { message?: string; location?: string; value?: unknown }[]
}

export class ApiError extends Error {
  status: number
  problem: Problem
  constructor(status: number, problem: Problem) {
    super(problemMessage(problem, status))
    this.status = status
    this.problem = problem
  }
}

export function problemMessage(p: Problem | undefined, status: number): string {
  if (!p) return t('client:requestFailed', { status })
  const field = p.errors?.find((e) => e.message)
  if (status === 422 && field?.message) {
    const where = field.location?.replace(/^body\./, '')
    return where ? `${where}: ${field.message}` : field.message
  }
  return serverWords(p) ?? p.detail ?? p.title ?? t('client:requestFailed', { status })
}

/** The page's own words for a message of the server, if it has them. */
export function serverWords(p: { code?: string; values?: string[] | null }): string | undefined {
  const key = `server:${p.code}`
  if (!p.code || !known(key)) return undefined
  return t(key, Object.fromEntries((p.values ?? []).map((v, i) => [`v${i}`, v])))
}

/** Unwrap an openapi-fetch result, throwing ApiError on failure. */
export function unwrap<T>(res: { data?: T; error?: unknown; response: Response }): T {
  if (res.error !== undefined || !res.response.ok) {
    throw new ApiError(res.response.status, (res.error ?? {}) as Problem)
  }
  return res.data as T
}
