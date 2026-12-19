import { expect, test } from 'bun:test'
import { assess, canUnlink, defaultProfile, preferences, qualityEpisodes, releaseQuery } from '../src/lib/quality'
import { detectRelease, detectTitle, fileRelease } from '../src/lib/release'
import type { QualityProfile, ShokoReview } from '../src/lib/types'

const ref = { series: 2, episode: 11, number: 42, name: 'Rain', type: 'Episode', title: 'Aftermath' }
const first: ShokoReview = {
  status: 'recognized', path: '/shows/Rain/[Team] Rain - 42 [720p].mkv', source: '/downloads/42.mkv',
  id: 1, revision: 'a', locations: 1, linkId: 7, linkStatus: 'linked', matches: [ref],
}
const second: ShokoReview = { ...first, id: 2, path: '1080p.mkv', quality: { height: 1080, codec: 'H265', audio: ['jpn', 'eng'] } }

test('measured data beats filename, including release group and language', () => {
  const local = detectRelease('[Wrong] Rain - 42 [2160p BluRay x264 8bit Dual Audio ENG subs].mkv', {
    height: 720, width: 1280, codec: 'V_MPEGH/ISO/HEVC', group: 'Team', bitDepth: 10, source: 'DVD',
    audio: ['Japanese', 'jpn'], audioTracks: 2, subtitles: ['Spanish'], bitRate: 4200000,
  })
  expect([local.lines, local.codec, local.group, local.depth, local.source]).toEqual([720, 'HEVC', 'Team', 10, 'DVD'])
  expect(local.audio).toEqual(['Japanese'])
  expect(local.dual).toBe(false)
  expect(local.subtitles).toEqual(['Spanish'])
  expect(local.bitrate).toBe(4200000)
  expect(local.inferred.size).toBe(0)
})

test('inference stays per field, including audio without invented languages', () => {
  const local = detectRelease('[Group] Rain S02E03 (1920x1080 WEB-DL 10-bit x265) [Dual Audio] [ENG Subs].mkv', {source:'Web'})
  expect(local.lines).toBe(1080)
  expect(local.source).toBe('WEB-DL')
  expect(local.codec).toBe('HEVC')
  expect(local.group).toBe('Group')
  expect(local.depth).toBe(10)
  expect(local.audio).toEqual([])
  expect(local.subtitles).toEqual(['English'])
  expect(local.dual).toBe(true)
  expect(local.inferred.has('audio')).toBe(true)
  expect(local.inferred.has('source')).toBe(true)
  const fromOriginal = detectRelease('show.mkv', {originalName:'[Team] Name [BDRip 720p][AVC][JPN+ENG Audio].mkv'})
  expect(fromOriginal.audio).toEqual(['Japanese','English'])
  expect(fromOriginal.source).toBe('Blu-ray')
  expect(fromOriginal.codec).toBe('H.264')
  expect(detectRelease('[1080p] Rain.mkv').group).toBeUndefined()
  expect(detectRelease('Title 2025 - 1080.mkv').lines).toBeUndefined()
  expect(detectRelease('Name [4K WEBRip] [AV1].mkv').lines).toBe(2160)
  expect(detectRelease('Name [4K WEBRip] [AV1].mkv').codec).toBe('AV1')
})

test('preserve torrent titles with slashes and use original filename hints before renamed copies', () => {
  const release = detectTitle('[Team] Rain - 42 [BD1080p x264] [JPN/ENG audio]')
  expect(release.lines).toBe(1080)
  expect(release.audio).toEqual(['Japanese', 'English'])
  expect(release.group).toBe('Team')
  expect(release.source).toBe('Blu-ray')
  expect(detectTitle('[WEB-DL] Rain - 42').source).toBe('WEB-DL')
  const renamed = detectRelease('Rain [1920x1080 HEVC BluRay].mkv', { originalName: 'Rain [720p x264 WEB-DL].mkv' })
  expect([renamed.lines, renamed.codec, renamed.source]).toEqual([720, 'H.264', 'WEB-DL'])
  expect(detectRelease('Rain.mkv', { audio: ['English', 'english'] }).dual).toBe(false)
})

test('unknowns cannot fail rules, generic WEB does not imply a specific source', () => {
  const profile: QualityProfile = {minimum:1080, groups:['Team'], codecs:['HEVC'], audio:['Japanese','English'], sources:['WEB-DL'], dual:true}
  const partial = assess(detectRelease('file.mkv', {source:'Web',audio:['Japanese'],unknownAudio:true}),profile)
  expect(partial.reasons).toEqual([])
  expect(partial.unknown.sort()).toEqual(['audio','codec','group','resolution','source'])
  const mismatch = assess(detectRelease('[Other] Rain - 42 [720p WEBRip x264]', {audio:['Japanese']}),profile)
  expect(mismatch.reasons.length).toBe(6)
  expect(mismatch.inferred).toBe(true)
  const ok = assess(detectRelease('[Team] Rain 1080p WEB-DL x265', {audio:['jpn','eng']}),profile)
  expect(ok.reasons).toEqual([])
  expect(ok.unknown).toEqual([])
  expect(assess(detectRelease('m', {source:'Web',groupName:'Group',group:'g',height:1080}), {
    ...defaultProfile, sources:['WEB'], groups:['Group'],
  }).reasons).toEqual([])
})

test('compare exact Shoko references, never double-count locations, ignore unsafe links for unlinking', () => {
  const alternate = { ...second, matches: [ref, {...ref,episode:12,number:43}] }
  const episodes = qualityEpisodes([first, { ...first, path: 'same.mkv' }, alternate,
    { ...first, id: 5, status: 'unverified' }, { ...first, id: 6, status: 'different' }], [], {})
  expect(episodes).toHaveLength(2)
  expect(episodes[0]!.versions).toHaveLength(2)
  expect(episodes[0]!.best.file.id).toBe(2)
  expect(episodes[0]!.upgrade).toBe(false)
  expect(episodes[1]!.versions).toHaveLength(1)
  expect(canUnlink(episodes[0]!.best)).toBe(false)
  const version = episodes[0]!.versions[1]!
  expect(canUnlink(version)).toBe(true)
  expect(canUnlink({ ...version, file: { ...first, locations: 2 } })).toBe(false)
  expect(canUnlink({ ...version, file: { ...first, linkStatus: 'untracked' } })).toBe(false)
  expect(fileRelease(first).inferred.has('resolution')).toBe(true)
})

test('preferences, rankings, manual decisions and recommendations remain independent', () => {
  const profiles = {0: { ...defaultProfile, minimum:2160 }, 2:{...defaultProfile, minimum:720}}
  expect(preferences({},2)).toBe(defaultProfile)
  expect(preferences(profiles,1).minimum).toBe(2160)
  expect(preferences(profiles,2).minimum).toBe(720)
  expect(qualityEpisodes([first],[],profiles)[0]!.upgrade).toBe(false)
  expect(qualityEpisodes([first],[],{})[0]!.upgrade).toBe(true)
  expect(qualityEpisodes([first,second],[],{0:profiles[0]})[0]!.upgrade).toBe(true)
  expect(qualityEpisodes([{...first,matches:[{...ref,keep:1}]},second],[],{})[0]!.best.file.id).toBe(1)
  expect(qualityEpisodes([first,{...second,quality:{},path:'unknown'}],[],{})[0]!.upgrade).toBe(false)
  expect(qualityEpisodes([{...second,quality:{height:2160,deprecated:true}}],[],{})[0]!.upgrade).toBe(true)
})

test('search suggestions respect specials, movies, seasonal and absolute numbering', () => {
  const placement = {ShowID:8, SeasonNumber:2, EpisodeNumber:1}
  expect(releaseQuery('Rain',ref,false).query).toBe('Rain 42')
  expect(releaseQuery('Rain',{...ref,placements:[placement]},false).query).toBe('Rain S02E01')
  expect(releaseQuery('Rain',{...ref,placements:[placement,{...placement,EpisodeNumber:2}]},false).query).toBe('Rain 42')
  expect(releaseQuery('Rain',{...ref,type:'Special',number:1},true).query).toBe('Rain Special 1')
  expect(releaseQuery('Rain',ref,true).query).toBe('Rain')
})
