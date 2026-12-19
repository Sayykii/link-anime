import type { ClassValue } from "clsx"
import { clsx } from "clsx"
import { twMerge } from "tailwind-merge"

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function formatSize(bytes: number): string {
  if (bytes >= 1024 ** 4) return (bytes / 1024 ** 4).toFixed(2) + ' TB'
  if (bytes >= 1073741824) return (bytes / 1073741824).toFixed(2) + ' GB'
  if (bytes >= 1048576) return (bytes / 1048576).toFixed(1) + ' MB'
  if (bytes >= 1024) return (bytes / 1024).toFixed(1) + ' KB'
  return bytes + ' B'
}

// Build a proxied Shoko image URL. Images are served through our backend,
// addressed by their GUID (Shoko 6 uses one image system for every source).
export function shokoImageUrl(uid: string): string {
  return `/api/shoko/image/${uid}`
}

// Get the preferred poster URL for a Shoko series, or null if none.
export function seriesPosterUrl(images: { Posters?: { UID: string; Preferred: boolean }[] }): string | null {
  if (!images.Posters?.length) return null
  const preferred = images.Posters.find(p => p.Preferred) ?? images.Posters[0]
  if (!preferred?.UID) return null
  return shokoImageUrl(preferred.UID)
}

// Get poster URL from a dashboard episode's SeriesPoster field.
export function dashboardPosterUrl(poster?: { UID: string } | null): string | null {
  if (!poster?.UID) return null
  return shokoImageUrl(poster.UID)
}

export function formatSpeed(bytes: number): string {
  if (bytes >= 1048576) return (bytes / 1048576).toFixed(1) + ' MB/s'
  if (bytes >= 1024) return (bytes / 1024).toFixed(1) + ' KB/s'
  return bytes + ' B/s'
}

export function formatEta(seconds: number): string {
  if (seconds <= 0 || seconds >= 8640000) return ''
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = seconds % 60
  if (h > 0) return `${h}h ${m}m`
  if (m > 0) return `${m}m ${s}s`
  return `${s}s`
}
