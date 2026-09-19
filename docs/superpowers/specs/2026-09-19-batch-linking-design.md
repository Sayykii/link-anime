# Batch Destination Linking — Design

**Date:** 2026-09-19
**Status:** Proposed
**Related:** `docs/superpowers/reviews/2026-09-19-linking-ui-ux-review.md` (findings I1, I2, F1, D3, E1–E3)

## Problem

The link wizard's unit of work is **one source**, but a user's unit of work is **a batch of episodes**. Selecting multiple downloads and pressing "Link N selected" builds a queue and then walks the user through Type → Details → Confirm → Progress → Done **once per item** (`LinkWizardView.vue:161-167, 265-279`). The existing-show picker and the season field must be re-answered for every file, even when all files belong to the same show and season. There is no screen that shows the batch, so the user cannot review, edit, or correct it, and the `1 / N` badge (`LinkWizardView.vue:310-315`) is the only feedback.

A second failure compounds it: for a source folder containing `Season NN/` subfolders, `linker.Link` switches to `linkMultiSeason` and **ignores the chosen season entirely** (`linker.go:34-46, 151-188`). The batch UI currently cannot even represent that, so the per-item season the user re-enters can be silently discarded.

## Goal

Replace the per-item queue with a single **Destinations** step: an editable table of the whole batch, pre-filled from release names, with bulk "apply to all" presets, followed by one shared Confirm, one Progress, and one Done.

## Non-goals

- Renaming files to media-server conventions (tracked separately as review finding A1).
- Changing the single-item semantics of linking (hardlink, no rename, history per operation).
- Auto-linking / RSS (separate flow, `internal/rss`).

## UX flow

The wizard becomes five steps: **Source → Destinations → Confirm → Progress → Done**. Type is no longer a standalone step; it becomes a column with a prefilled default.

```
┌ Destinations ────────────────────────────────────────────────────────────┐
│ [ Apply show to all ▾ ] [ Apply season to all ] [ Use detected values ]  │
│                                                                          │
│  Source                        Type     Show                Season  Dest  │
│  ─────────────────────────────────────────────────────────────────────   │
│  [G] Show - 01 [1080p]         Series   My Show ▾           1       ✓     │
│  [G] Show - 02 [1080p]         Series   My Show ▾           1       ✓     │
│  Show S02 (folder)             Series   My Show ▾           S1–S2 ⚠       │
│  Movie.Name.2024.1080p         Movie    Movie Name (2024)   —       ✓     │
│                                                                          │
│  3 series · 1 movie · 18 files · 42.1 GB        [ Preview & confirm → ]   │
└──────────────────────────────────────────────────────────────────────────┘
```

### Row fields

| Column | Source | Behaviour |
|---|---|---|
| Source | `DownloadItem.name` | Read-only, truncated, tooltip full name |
| Type | heuristic, default `series` | Inline segmented Series/Movie; "apply type to all" |
| Show | `parser.ParseReleaseName().name` | Combobox: free text + existing shows (`library.shows`) + Shoko poster. Selecting marks "existing" |
| Season | detected season or `1` | Number input; replaced by a read-only `S1–S2` chip when the source is a multi-season pack |
| Destination | derived client-side | `Media/<Show>/Season <n>` or `Movies/<Name>`, shown inline; red if invalid |
| Status | derived | `ready` / `needs name` / `multi-season` / `already linked` / `duplicate filename` |

### Bulk presets

- **Apply show to all** — opens the show combobox once and sets every row's name.
- **Apply season to all** — sets every non-multi-season row's season.
- **Apply type to all** — sets every row's type.
- **Use detected values** — re-applies parser output for all rows (resets overrides).

Multi-season rows are excluded from "apply season to all" and visibly flagged; their destination is the show root and the season column shows the detected range.

### Type inference

Default to `series` (anime bias, matches today's `mediaType` default at `LinkWizardView.vue:269`) except when a row has **no detected season**, **one video file**, and **no season subdirectories** — then default to `movie`. Always overridable; the bulk preset makes correcting a whole batch one click.

### Confirm (one screen, batch-wide)

- One row per source: destination path, `linked` / `skipped` counts from `POST /link/preview`, and a warning when files will be skipped.
- **Intra-batch collision detection:** if two rows resolve to the same `destDir` and share a source basename, flag it before linking (today this silently produces a skip).
- Batch totals: sources, files, size, existing folders that will be merged.
- Blocked if any row is invalid (`needs name`); the CTA is disabled with the reason.

### Progress (batch-wide)

- Overall bar = items completed / total, with the current item's file progress nested.
- Per-item status list: pending / linking / done (linked, skipped, failed) / failed.
- Leave/abort affordance deferred (review finding G1); for now show "you can leave this page — linking continues" only if the backend supports it, otherwise omit.

### Done (batch-wide)

- Summary counts plus a per-item table with its own linked/skipped/failed and expandable file lists.
- Retry for failed rows; "Link another batch" resets to Step 1.
- Each item still writes its own `history` row (unchanged backend), so **Undo Last reverts only the final item of the batch**. This is a UX regression for batches; see "Undo" below.

## State model

Replace `bulkQueue` / `bulkIndex` / `isBulkMode` / `mediaType` / `showName` / `seasonNumber` / `selectedShow` with a single ordered draft:

```ts
interface BatchRow {
  source: DownloadItem
  type: 'series' | 'movie'
  name: string
  season: number
  selectedShowId?: number      // set when chosen from the existing-show list
  detectedName: string         // parser output, for "use detected values"
  detectedSeason: number | null
  multiSeasons: number[]       // empty unless the source is a season pack
}
const batch = ref<BatchRow[]>([])
```

Derived: `rowDestination(row)`, `rowStatus(row)`, `batchTotals`, `blockedReason`, `collisions`.

Draft persistence (review finding J1) becomes natural once the batch is a single object: persist to `sessionStorage` and/or the router query.

## Backend changes

1. **`models.DownloadItem.Seasons []int`** (json `seasons`) — populated in `scanner.ScanDownloads` from `FindSeasonDirs` for directories. Lets the UI show the season range and disable the season field instead of silently overriding. Also improves SourceStep.
2. **`GET /api/link/dirs`** → `{ downloadDir, mediaDir, moviesDir }` — lets the client render destination paths without pulling credentials from `/settings` into the wizard.
3. **(Phase 2, recommended) `POST /api/link/batch/preview` and `POST /api/link/batch`** — server executes the batch sequentially, emitting `link:progress` with `{ itemIndex, itemTotal, file, status, current, total }`, and returns per-item + aggregate results. Phase 1 can instead loop the existing per-item endpoints; the batch endpoint removes N round-trips and gives a stable item index for progress.
4. **(Phase 2, optional) batch undo** — add a `batch_id` to `history`, return it from the batch call, and add `POST /api/link/undo/batch` so a whole batch is reversible in one action. Without it, batch linking makes "Undo Last" misleading.

## Edge cases

- **Single selection** — the table renders one row; no special-casing.
- **Duplicate filename across sources into one destination** — flagged in Confirm; user must resolve or accept skips.
- **Already-linked sources** — row status shows the existing target; bulk action "skip already-linked".
- **Empty name / unsafe characters** — the review's D9 sanitisation applies here too; the row shows `needs name` and Confirm blocks.
- **Source renamed between selection and confirm** — `linkPreview` fails for that row; mark it `source missing` without failing the batch.
- **Mixed series + movies in one batch** — supported; destinations resolve to the correct root per row.

## Rollout

- The Destinations step is frontend-first and can ship behind the existing route; `TypeStep.vue` is retired, `DetailsStep.vue`'s show picker is extracted into a reusable `ShowPicker.vue`.
- Phase 1 (frontend + `Seasons` + `/link/dirs`) delivers the whole UX with per-item API calls.
- Phase 2 (batch endpoints + batch undo) is an optimisation and a correctness fix for undo; it does not change the UI contract.

## Open questions

- Should "apply show to all" also apply the selected existing-show's next season, or only the name?
- Should the batch be capped (e.g. warn above 50 rows) to protect the sequential backend loop?