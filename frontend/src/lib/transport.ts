import { backupFileKind } from './backups'

export class ApiError extends Error {
  readonly status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

export interface Snapshot<T> {
  data: T
  stale: string[]
}

const pending = new Map<string, Promise<Snapshot<unknown>>>()

function timeLimit(method: string, path: string) {
  if (path.startsWith('/recovery/') || path.startsWith('/library/quality/') || path.startsWith('/link')) return 180_000
  if (path.startsWith('/library/inspection') || path.startsWith('/shoko/review') ||
    path.startsWith('/shoko/folder-map') || path.startsWith('/library/health') || path.startsWith('/shoko/gaps')) return 120_000
  if (path.startsWith('/tasks')) return 10_000
  return method === 'GET' ? 25_000 : 60_000
}

// A dropped response to a write can mean it already succeeded. Only retry
// transient read failures, once. Never replay a mutation or a JSON API error.
async function send<T>(method: string, path: string, body?: unknown, retry = true): Promise<Snapshot<T>> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeLimit(method, path))
  const options: RequestInit = {
    method, signal: controller.signal, credentials: 'include', cache: 'no-store',
    headers: { 'Content-Type': 'application/json' },
  }
  if (typeof File !== 'undefined' && body instanceof File) {
    options.headers = { 'Content-Type': backupFileKind(body.name) === 'configuration' ? 'application/json' : 'application/zip' }
    options.body = body
  } else if (body !== undefined) options.body = JSON.stringify(body)

  try {
    const response = await fetch('/api' + path, options)
    if (response.status === 401) {
      if (window.location.pathname !== '/login') window.location.href = '/login'
      throw new ApiError('Unauthorized', 401)
    }
    if (response.status === 413) throw new ApiError('File too large. Check the upload limit on the server and proxy.', 413)
    let data
    try {
      data = await response.json()
    } catch (error) {
      if ([502, 503, 504].includes(response.status) || controller.signal.aborted) throw error
      throw new ApiError('Unexpected server response. Refresh to try again.', response.status)
    }
    if (!response.ok) throw new ApiError(data?.error || 'Request failed', response.status)
    const stale = response.headers.get('X-Library-Stale')?.split(',').map(s => s.trim()) ?? []
    if (response.headers.get('X-Shoko-Stale')) stale.push('shoko')
    return { data, stale }
  } catch (error) {
    if (error instanceof ApiError) throw error
    if (method === 'GET' && retry && !controller.signal.aborted && globalThis.navigator?.onLine !== false) {
      await new Promise(resolve => setTimeout(resolve, 450))
      return send<T>(method, path, body, false)
    }
    const reason = controller.signal.aborted ? 'The request timed out.' : 'Lost contact with the server.'
    throw new ApiError(reason + (method === 'GET' ? ' Refresh to retry.' : ' Check the result before trying again.'), 0)
  } finally {
    clearTimeout(timer)
  }
}

// Share simultaneous reads only. A later refresh, sign-out or write must not
// pick up the result of a request started against a previous configuration.
export function resetReads() {
  pending.clear()
}

export function read<T>(path: string): Promise<Snapshot<T>> {
  const existing = pending.get(path)
  if (existing) return existing as Promise<Snapshot<T>>
  const promise = send<T>('GET', path).finally(() => {
    if (pending.get(path) === promise) pending.delete(path)
  })
  pending.set(path, promise)
  return promise
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  if (method === 'GET') {
    const result = await read<T>(path)
    if (result.stale.length) {
      const problem = result.stale.includes('shoko') ? 'Shoko unavailable.' : 'Storage unavailable.'
      throw new ApiError(problem + ' Check System health before continuing.', 503)
    }
    return result.data
  }
  resetReads()
  try {
    return (await send<T>(method, path, body)).data
  } finally {
    resetReads()
  }
}
