import { afterEach, expect, test } from 'bun:test'
import { createSSRApp, effectScope } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { useReleaseSearch } from '../src/composables/useReleaseSearch'
import { duration, elapsed, feedLabel, orderedTasks, percent, type Task } from '../src/lib/system'
import { ApiError, read, request, resetReads } from '../src/lib/transport'
import { createPinia, disposePinia, setActivePinia } from 'pinia'
import { useWebSocket } from '../src/composables/useWebSocket'
import { useTransfers } from '../src/stores/transfers'
import { useLibraryStore } from '../src/stores/library'

const originalFetch = globalThis.fetch
afterEach(() => {
  globalThis.fetch = originalFetch
  resetReads()
})

function useFetch(handler: (path: string, init?: RequestInit) => Promise<Response>) {
  globalThis.fetch = handler as typeof fetch
}

test('a year-labeled Shoko search retries only an empty title, keeps the filter and ignores a late season response', async () => {
  const pinia = createPinia()
  const name = 'Rain (2026)'
  const queries: string[] = []
  const calls: string[] = []
  const release = { title: '[Team] Rain S03E01 [1080p]', magnet: 'https://nyaa.si/download/123.torrent', seeders: 4 }
  const episode = {
    IDs: { ID: 77, ParentSeries: 7 }, Size: 0, AniDB: { Type: 'Episode', EpisodeNumber: 1, AirDate: '2002-12-01' },
    TMDB: { Episodes: [{ ShowID: 2, SeasonNumber: 3, EpisodeNumber: 1 }] },
  }
  let exact = false
  const started = Promise.withResolvers<void>()
  const resume = Promise.withResolvers<void>()
  let pause = false
  useFetch(async path => {
    const url = new URL(path, 'http://local.invalid')
    calls.push(url.pathname)
    switch (url.pathname) {
      case '/api/shoko/series/7/episodes': return Response.json([episode])
      case '/api/discovery/inbox': return Response.json({ pending: [] })
      case '/api/library/quality/profiles':
      case '/api/discovery/transfers':
      case '/api/discovery/guides': return Response.json({})
      case '/api/downloads': return Response.json([])
      case '/api/nyaa/search': {
        const q = url.searchParams.get('q')
        queries.push(q + '/' + url.searchParams.get('filter'))
        if (q === 'Rain S03' && pause) {
          started.resolve()
          await resume.promise
        }
        return Response.json(q === 'Rain S03' || (exact && q === name) ? [release] : [])
      }
      default: return Response.json({ error: 'Unexpected request' }, { status: 400 })
    }
  })
  const scope = effectScope()
  let view!: ReturnType<typeof useReleaseSearch>
  const app = createSSRApp({
    setup() {
      const series = { name, id: 7, total: 1, local: 0, missing: 1, watched: 0 }
      view = scope.run(() => useReleaseSearch({ seriesId: 7, series }))!
      return () => null
    },
  })
  try {
    await renderToString(app.use(pinia))
    view.source.value = 'trusted'
    view.query.value = name
    await view.search()
    expect(queries).toEqual(['Rain (2026)/trusted', 'Rain S03/trusted'])
    expect(view.searched.value).toBe('Rain S03')
    expect(view.series.value?.name).toBe(name)
    expect(view.rows.value[0]?.slot?.episode).toBe(77)
    expect(calls.filter(p => p === '/api/shoko/series/7/episodes')).toHaveLength(1)
    exact = true
    view.query.value = name
    await view.search()
    expect(view.searched.value).toBe(name)
    expect(queries).toHaveLength(3)

    exact = false
    pause = true
    const previous = view.search()
    await Promise.race([started.promise, previous])
    expect(view.retryTerm.value).toBe('Rain S03')
    view.query.value = 'Rain custom'
    expect(view.submitting.value).toBe(false)
    await view.search()
    resume.resolve()
    await previous
    expect(queries.slice(3)).toEqual(['Rain (2026)/trusted', 'Rain S03/trusted', 'Rain custom/trusted'])
    expect(view.searched.value).toBe('Rain custom')
    expect(view.results.value).toEqual([])
  } finally {
    resume.resolve()
    scope.stop()
    disposePinia(pinia)
  }
})

test('simultaneous reads share only the current request, including an explicit refresh', async () => {
  let calls = 0
  useFetch(async (url, opts) => {
    expect(opts?.credentials).toBe('include')
    expect(opts?.cache).toBe('no-store')
    expect(opts?.signal).toBeInstanceOf(AbortSignal)
    return Response.json({ url, version: ++calls })
  })
  const a = read('/shows')
  const b = read('/shows')
  const c = read('/shows?refresh=true')
  expect(a).toBe(b)
  expect(a).not.toBe(c)
  expect((await a).data).toEqual({ url: '/api/shows', version: 1 })
  await c
  await read('/shows')
  expect(calls).toBe(3)
})

test('old responses cannot displace reads started after a write', async () => {
  const finishes: Array<() => void> = []
  useFetch(async (_, init) => {
    if (init?.method !== 'GET') return Response.json(true)
    const version = finishes.length
    await new Promise<void>(resolve => finishes.push(resolve))
    return Response.json(version)
  })
  const before = read('/files')
  await request('PUT', '/choice', { keep: 3 })
  const after = read('/files')
  expect(after).not.toBe(before)
  finishes[0]!()
  expect((await before).data).toBe(0)
  expect(read('/files')).toBe(after)
  finishes[1]!()
  expect((await after).data).toBe(1)
})

test('a stale snapshot can be browsed but cannot serve as verification', async () => {
  useFetch(async () => Response.json(['one'], { headers: { 'X-Library-Stale': 'shows, movies', 'X-Shoko-Stale': 'true' } }))
  expect(await read('/library')).toEqual({ data: ['one'], stale: ['shows', 'movies', 'shoko'] })
  await expect(request('GET', '/library')).rejects.toMatchObject({ status: 503 })
})

test('a transient proxy failure gets one retry, structured server failures do not', async () => {
  let calls = 0
  useFetch(async () => ++calls === 1 ? new Response('Bad gateway', { status: 502 }) : Response.json('ok'))
  expect(await request('GET', '/tasks')).toBe('ok')
  expect(calls).toBe(2)
  useFetch(async () => {
    calls++
    return Response.json({ error: 'Check the mount' }, { status: 503 })
  })
  await expect(request('GET', '/files')).rejects.toMatchObject({ status: 503, message: 'Check the mount' })
  expect(calls).toBe(3)
})

test('never replay a write when the response is lost', async () => {
  let calls = 0
  useFetch(async () => {
    calls++
    throw new TypeError('network')
  })
  for (const method of ['POST', 'DELETE', 'PUT']) {
    await expect(request(method, '/apply')).rejects.toBeInstanceOf(ApiError)
  }
  expect(calls).toBe(3)
})

test('recovery pause takes priority over enabled rules in every status label', () => {
  const feed = { status: 'ok' as const, rules: 3, enabled: 1, paused: false }
  expect(feedLabel(feed)).toBe('1 active rule')
  expect(feedLabel({ ...feed, enabled: 2 })).toBe('2 active rules')
  expect(feedLabel({ ...feed, paused: true })).toBe('Paused after recovery')
  expect(feedLabel({ ...feed, status: 'overdue' })).toBe('Check overdue')
  expect(feedLabel({ ...feed, status: 'waiting' })).toBe('Awaiting first check')
})

test('running work comes before pending work in FIFO order, independent of server update order', () => {
  function item(id: string, status: Task['status'], second: number): Task {
    return { id, status, kind: 'scan', created: new Date(second * 1000).toISOString(), stage: '', done: 0, total: 0, cancellable: false, retryable: false }
  }
  const input = [item('later', 'queued', 30), item('next', 'queued', 20), item('done', 'completed', 10), item('now', 'running', 15)]
  expect(orderedTasks(input).map(t => t.id)).toEqual(['now', 'next', 'later'])
  expect(input[0]?.id).toBe('later')
  expect(elapsed(input[3]!, 18000)).toBe('3s')
  expect(elapsed({ ...input[3]!, finished: new Date(17000).toISOString() }, 50000)).toBe('2s')
  expect(duration(0.54)).toBe('<1s')
  expect(duration(44 * 3600)).toBe('1d 20h')
  expect(duration(-10)).toBe('0s')
  expect(percent(140, 50)).toBe(100)
  expect(percent(1, 0)).toBe(0)
  expect(percent(6300, 12000)).toBe(53)
})

test('local titles appear before metadata and returning to the shelf reuses a complete read', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const library = useLibraryStore()
  const calls: string[] = []
  let offline = false
  let release!: () => void
  const paused = new Promise<void>(resolve => { release = resolve })
  useFetch(async url => {
    calls.push(url)
    if (url.startsWith('/api/library/shows?summary=true')) return Response.json([{ name: 'Rain', path: '/shows/Rain', seasons: [] }])
    if (url.startsWith('/api/library/movies?summary=true')) return Response.json([])
    if (url.startsWith('/api/shoko/catalog?')) {
      await paused
      return Response.json([{ name: 'Rain', id: 7 }], offline ? { headers: { 'X-Shoko-Stale': 'true' } } : {})
    }
    if (url.startsWith('/api/shoko/folder-map?')) return Response.json({ matches: {}, fileLookupFailed: false })
    if (url.startsWith('/api/library/inspection?')) return Response.json([{ id: 42, matches: [] }])
    return Response.json({ error: 'Unexpected request' }, { status: 400 })
  })
  try {
    const loading = library.load()
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(library.shows[0]?.name).toBe('Rain')
    expect(library.loading).toBe(false)
    expect(library.readingCatalog).toBe(true)
    release()
    await loading
    expect(library.shoko).toBe('ready')
    await library.load()
    expect(calls).toHaveLength(4)
    await library.inspect(false, 7)
    await library.inspect(false, 7)
    expect(library.filesFor(7)[0]?.id).toBe(42)
    await library.folderChanged()
    expect(library.filesFor(7)[0]?.id).toBe(42)
    const inspections = calls.filter(path => path.includes('/inspection'))
    expect(inspections).toHaveLength(2)
    expect(inspections.every(path => path.endsWith('&series=7'))).toBe(true)
    offline = true
    await library.load(true)
    expect(library.shoko).toBe('offline')
    expect(library.catalog[0]?.name).toBe('Rain')
    expect(library.filesFor(7)).toEqual([])
    expect(calls.filter(path => path.includes('folder-map'))).toHaveLength(2)
  } finally {
    release()
    disposePinia(pinia)
  }
})

test('reconnection stays on a snapshot until a new progress frame arrives', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const transfers = useTransfers()
  const socket = useWebSocket()
  const connections: FakeSocket[] = []
  class FakeSocket {
    constructor() { connections.push(this) }
    onopen?: () => void
    onmessage?: (event: { data: string }) => void
    onclose?: () => void
    close() { this.onclose?.() }
    frame(type: string, value: number) {
      this.onmessage?.({ data: JSON.stringify({ type, data: { torrents: [{ progress: value }] } }) })
    }
  }
  const browser = Object.assign(new EventTarget(), { location: { protocol: 'https:', host: 'local.invalid' } })
  const replace = (key: string, value: unknown) => {
    const previous = Object.getOwnPropertyDescriptor(globalThis, key)
    Object.defineProperty(globalThis, key, { value, configurable: true })
    return () => {
      if (previous) Object.defineProperty(globalThis, key, previous)
      else Reflect.deleteProperty(globalThis, key)
    }
  }
  const restore = [
    replace('WebSocket', FakeSocket), replace('window', browser),
    replace('document', Object.assign(new EventTarget(), { hidden: false })),
  ]
  useFetch(async () => Response.json([{ progress: 0.3 }]))
  try {
    socket.connect()
    const first = connections[0]!
    first.onopen!()
    expect(transfers.live).toBe(false)
    first.frame('torrent_progress', 0.25)
    expect(transfers.live).toBe(true)
    first.close()
    expect(transfers.live).toBe(false)
    expect(transfers.torrents[0]?.progress).toBe(0.25)
    browser.dispatchEvent(new Event('online'))
    const second = connections[1]!
    second.onopen!()
    first.frame('torrent_progress', 0.9)
    second.frame('heartbeat', 0)
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(transfers.torrents[0]?.progress).toBe(0.3)
    expect(transfers.live).toBe(false)
    second.frame('torrent_progress', 0.45)
    expect(transfers.live).toBe(true)
    second.frame('torrent_error', 0)
    expect(transfers.live).toBe(false)
    expect(transfers.status).toBe('offline')
    expect(transfers.torrents[0]?.progress).toBe(0.45)
  } finally {
    transfers.stop()
    for (const reset of restore) reset()
    disposePinia(pinia)
  }
})
