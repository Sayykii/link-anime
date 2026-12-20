import { releaseHash } from './discovery'
import { identify, parseIdentity } from './identity'
import type { EpisodeSlot } from './season'
import type { NyaaResult } from './types'

// Keep the original Nyaa ordering and the exact candidates already checked.
// Only append relevant singles. Lookups must fit the server's guide limit.
export function mergeResults(current: NyaaResult[], hits: NyaaResult[], slots: EpisodeSlot[]) {
  const merged = current.slice()
  const seen = new Set(current.map((r) => (releaseHash(r) || r.magnet) + '\n' + r.title))
  for (const hit of hits) {
    const key = (releaseHash(hit) || hit.magnet) + '\n' + hit.title
    if (!hit.magnet || seen.has(key)) continue
    const { number } = parseIdentity(hit.title)
    if (
      !number ||
      !slots.some(
        (slot) =>
          (number === slot.number || number === slot.target.number) &&
          ['match', 'ambiguous'].includes(identify(hit.title, slot.target).kind)
      )
    )
      continue
    if (merged.length >= 500) throw new Error('Reached 500 releases. Narrow your search to a smaller range.')
    seen.add(key)
    merged.push(hit)
  }
  return merged
}

function pause(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    function finish() {
      clearTimeout(timer)
      signal.removeEventListener('abort', finish)
      resolve()
    }
    const timer = setTimeout(finish, ms)
    signal.addEventListener('abort', finish, { once: true })
  })
}

// Nyaa may return several missing episodes for one query. Recompute gaps
// before each request. Never loop on a failed or empty result.
export async function fillGaps(
  queries: () => string[],
  seen: Set<string>,
  load: (term: string) => Promise<void>,
  signal: AbortSignal,
  interval = 1500
) {
  for (let i = 0; i < 24 && !signal.aborted; i++) {
    if (i && interval) await pause(interval, signal)
    if (signal.aborted) return
    const term = queries().find((q) => !seen.has(q))
    if (!term) return
    await load(term)
    if (signal.aborted) return
    seen.add(term)
    if (!queries().some((q) => !seen.has(q))) return
  }
}
