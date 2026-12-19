import type { FileQuality, ShokoReview } from './types'

export const codecs = ['HEVC', 'H.264', 'AV1', 'VP9', 'MPEG-2', 'MPEG-4', 'VC-1', 'VP8']
export const sources = ['Blu-ray', 'WEB', 'WEB-DL', 'WEBRip', 'DVD', 'TV', 'VHS', 'VCD', 'LaserDisc', 'Film', 'Camera']
export type Property = 'resolution' | 'codec' | 'depth' | 'source' | 'group' | 'audio' | 'subtitles' | 'bitrate'

const codecPatterns: [RegExp, string][] = [
  [/\b(?:[hx][. -]?265|hevc|hev1|hvc1|v_mpegh\/iso\/hevc)\b/i, 'HEVC'],
  [/\b(?:[hx][. -]?264|avc1?|v_mpeg4\/iso\/avc)\b/i, 'H.264'],
  [/\b(?:av0?1|aomedia video 1)\b/i, 'AV1'], [/\bvp0?9\b/i, 'VP9'], [/\bvp0?8\b/i, 'VP8'],
  [/\bmpeg[ .-]?2\b/i, 'MPEG-2'], [/\b(?:mpeg[ .-]?4|xvid|divx)\b/i, 'MPEG-4'], [/\bvc[ .-]?1\b/i, 'VC-1'],
]
const sourcePatterns: [RegExp, string][] = [
  [/\b(?:blu[ .-]?ray|bd(?:rip|remux|mv|25|50|720p|1080p|2160p)?)\b/i, 'Blu-ray'],
  [/\bweb[ .-]?dl\b/i, 'WEB-DL'], [/\bweb[ .-]?rip\b/i, 'WEBRip'], [/\bweb\b/i, 'WEB'],
  [/\bdvd(?:rip|5|9)?\b/i, 'DVD'], [/\b(?:hd|sd)?tv\b/i, 'TV'], [/\bvhs\b/i, 'VHS'],
  [/\bvcd\b/i, 'VCD'], [/\b(?:laserdisc|ld)\b/i, 'LaserDisc'],
]
const aliases = new Map(Object.entries({
  jpn: 'Japanese', ja: 'Japanese', jp: 'Japanese', eng: 'English', en: 'English',
  ger: 'German', deu: 'German', de: 'German', es: 'Spanish', spa: 'Spanish', ita: 'Italian', it: 'Italian',
  fra: 'French', fre: 'French', fr: 'French', chi: 'Chinese', zho: 'Chinese', zh: 'Chinese', chs: 'Chinese Simplified',
  cht: 'Chinese Traditional', kor: 'Korean', ko: 'Korean', por: 'Portuguese', pt: 'Portuguese',
  rus: 'Russian', ru: 'Russian', bul: 'Bulgarian', bg: 'Bulgarian', ara: 'Arabic', ar: 'Arabic', hin: 'Hindi',
}))

export function language(term: string) {
  return aliases.get(term.toLowerCase()) ?? term.replace(/([a-z])([A-Z])/g, '$1 $2')
}

function trackNames(languages?: string[]) {
  const names = (languages ?? []).map(language)
  return [...new Map(names.map(name => [name.toLowerCase(), name])).values()]
}

function height(text: string) {
  return Number(text.match(/\b\d{3,5}\s*[x×]\s*(\d{3,4})(?:[pi])?\b/i)?.[1] ??
    text.match(/\b(?:bd)?(360|480|540|576|720|1080|1440|2160|4320)[pi]\b/i)?.[1]) || (/\b4k\b/i.test(text) ? 2160 : undefined)
}

function languageHint(name: string, type: 'audio' | 'subs') {
  const hints = type === 'audio'
    ? name.match(/\b((?:jpn?|ja|eng?|english|japanese)(?:[ +&/,.-]+(?:jpn?|ja|eng?|english|japanese))*)[ .-]+(?:audio|dubs?)\b/i)
    : name.match(/\b((?:jpn?|ja|eng?|english|japanese)(?:[ +&/,.-]+(?:jpn?|ja|eng?|english|japanese))*)[ .-]+(?:subs?|subtitles?)\b/i)
  return trackNames(hints?.[1]?.split(/[ +&/,.-]+/).map(s => s.charAt(0).toUpperCase() + s.slice(1).toLowerCase()))
}

export function basename(path: string) {
  return path.split(/[\\/]/).pop() || path
}

export function detectRelease(path: string, media: FileQuality = {}, sourcePath?: string) {
  const names = [media.originalName, sourcePath, path].filter((v): v is string => !!v).map(basename)
  return parseRelease(names, media)
}

// A torrent title can contain slashes, e.g. "JPN/ENG audio".
export function detectTitle(title: string) {
  return parseRelease([title], {})
}

function groupLabel(name: string) {
  const leading = name.match(/^\s*\[([^\]]{1,72})\]/)?.[1]?.trim()
  if (leading) return leading
  // Only accept a trailing group immediately after an explicit media tag.
  // Capturing the whole suffix avoids matching a shorter group by mistake.
  const stem = name.trim().replace(/\.(?:mkv|mp4|avi|m4v|ts|webm)$/i, '')
  return stem.match(/\b(?:[hx][. ]?26[45]|hevc|avc|av1|web[. -]?dl|webrip|bluray|bdrip|flac|aac|\d{3,4}p)-([a-z\d][a-z\d_-]{0,71})$/i)?.[1]
}

// Inference is field-specific. Never let a label like "Dual Audio" invent
// two language names or a title tag overwrite measured media information.
function parseRelease(names: string[], media: FileQuality) {
  const labels = names.map(n => n.replace(/_/g, ' '))
  const tags = labels.join(' ')
  const inferred = new Set<Property>()
  function fromName<T>(field: Property, guess?: T) {
    if (guess !== undefined) inferred.add(field)
    return guess
  }
  const lines = media.height || height(media.resolution ?? '') || fromName('resolution', labels.map(height).find(Boolean))
  const codec = media.codec ? codecPatterns.find(([pattern]) => pattern.test(media.codec!))?.[1] ?? media.codec
    : fromName('codec', labels.map(n => codecPatterns.find(([pattern]) => pattern.test(n))?.[1]).find(Boolean))
  const depth = media.bitDepth || fromName('depth', Number(tags.match(/\b(8|10|12)[ .-]?bits?\b/i)?.[1]) || (/\bhi10p\b/i.test(tags) ? 10 : undefined))
  const sourceTag = labels.map(n => sourcePatterns.find(([pattern]) => pattern.test(n))?.[1]).find(Boolean)
  const reported = media.source && media.source !== 'Other' ? sourcePatterns.find(([pattern]) => pattern.test(media.source!))?.[1] ?? media.source : undefined
  const source = reported === 'WEB' && (sourceTag === 'WEB-DL' || sourceTag === 'WEBRip')
    ? fromName('source', sourceTag) : reported || fromName('source', sourceTag)
  const group = media.group || media.groupName || fromName('group', names.map(groupLabel)
    .find(v => v && !height(v) && !/^(?:[a-f0-9]{8}|dual audio|movie|batch|complete|\d+|\d+[ -]?bit)$/i.test(v)
      && ![...sourcePatterns, ...codecPatterns].some(([re]) => re.test(v))))
  const audio = trackNames(media.audio)
  const subtitles = trackNames(media.subtitles)
  if (!audio.length) audio.push(...languageHint(tags, 'audio'))
  if (!subtitles.length) subtitles.push(...languageHint(tags, 'subs'))
  const dualHint = /\b(?:dual|multi)[ .-]?audio\b/i.test(tags)
  if (!media.audio?.length && (audio.length || dualHint)) inferred.add('audio')
  if (!media.subtitles?.length && subtitles.length) inferred.add('subtitles')
  const dual = audio.length > 1 || (!media.audio?.length && dualHint) ? true
    : media.audio?.length && !media.unknownAudio ? false : undefined
  const rate = tags.match(/\b(\d+(?:\.\d+)?)\s*([mk])(?:b(?:it)?(?:ps|\/s))\b/i)
  const bitrate = media.bitRate || fromName('bitrate', rate ? Number(rate[1]) * (rate[2]?.toLowerCase() === 'm' ? 1000000 : 1000) : undefined)
  return { lines, codec, depth, source, group, audio, subtitles, dual, bitrate, inferred, media }
}

export type Release = ReturnType<typeof detectRelease>
export function fileRelease(file: ShokoReview) {
  return detectRelease(file.path, file.quality, file.source)
}

export function audioLabel(r: Release) {
  const dual = r.dual ? r.audio.length > 2 ? 'Multi audio' : 'Dual audio' : ''
  return [dual, r.audio.join(', '), r.media.unknownAudio ? 'Untagged track' : ''].filter(Boolean).join(' · ')
}
