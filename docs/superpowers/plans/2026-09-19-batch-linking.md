# Batch Destination Linking — Implementation Plan

> **For agentic workers:** implement task-by-task. Each task is independently committable. Verify with the commands listed before moving on.

**Goal:** Replace the per-item link queue with a single editable Destinations table, one shared Confirm/Progress/Done, and supporting backend fields.

**Design:** `docs/superpowers/specs/2026-09-19-batch-linking-design.md`
**Tech:** Go (chi, models, scanner), Vue 3 + TypeScript, Tailwind v4, shadcn-vue (Reka UI)

**Dependency order:** Phase 1 tasks 1–3 (backend/types) → 4 (ShowPicker) → 5 (table) → 6–9 (wizard) → 10–11. Phase 2 is independent.

---

## Phase 1 — Deliver the UX with existing per-item endpoints

### Task 1: Add season-pack detection to DownloadItem

**Files:** `internal/models/models.go`, `internal/scanner/scanner.go`

Today the frontend cannot tell that a source folder contains `Season NN/` subfolders, which is why the season field can be silently overridden (`internal/linker/linker.go:34-46,151-188`).

- [ ] **Step 1:** Add a field to `DownloadItem` (`models.go:29-36`):

```go
Seasons []int `json:"seasons"` // detected season subdirs; empty for flat sources
```

- [ ] **Step 2:** Populate it in `ScanDownloads` for directories (`scanner.go:149-159`), reusing the existing helper:

```go
seasons := FindSeasonDirs(fullPath)
nums := make([]int, 0, len(seasons))
for n := range seasons {
    nums = append(nums, n)
}
sort.Ints(nums)
```

Set `Seasons: nums` on the constructed item. Leave it nil for loose files.

- [ ] **Step 3:** `go build ./...` — expect no errors.

- [ ] **Step 4:** Commit: `feat: expose detected season subdirs on download items`

---

### Task 2: Add a read-only link-dirs endpoint

**Files:** `internal/api/link_handler.go`, `internal/api/router.go`

The Destinations table needs `mediaDir`/`moviesDir` to render destinations. `/settings` returns these plus credentials; expose only paths.

- [ ] **Step 1:** Add the handler to `link_handler.go`:

```go
func (s *Server) handleLinkDirs(w http.ResponseWriter, r *http.Request) {
    jsonOK(w, map[string]string{
        "downloadDir": s.getDownloadDir(),
        "mediaDir":    s.getMediaDir(),
        "moviesDir":   s.getMoviesDir(),
    })
}
```

- [ ] **Step 2:** Register it in `router.go` inside the protected Link block (after line 66):

```go
r.Get("/link/dirs", s.handleLinkDirs)
```

- [ ] **Step 3:** `go build ./...` — expect no errors.

- [ ] **Step 4:** Commit: `feat: add GET /link/dirs for destination previews`

---

### Task 3: Update frontend types and API client

**Files:** `frontend/src/lib/types.ts`, `frontend/src/composables/useApi.ts`

- [ ] **Step 1:** Add to `DownloadItem` (`types.ts:23-30`):

```ts
seasons: number[]
```

- [ ] **Step 2:** Add to the `useApi()` return (`useApi.ts`, Link operations block):

```ts
getLinkDirs: () => request<{ downloadDir: string; mediaDir: string; moviesDir: string }>('GET', '/link/dirs'),
```

- [ ] **Step 3:** `cd frontend && npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 4:** Commit: `feat: add link dirs API and seasons to DownloadItem type`

---

### Task 4: Extract ShowPicker from DetailsStep

**Files:** create `frontend/src/components/link-wizard/ShowPicker.vue`; modify `DetailsStep.vue` (or delete in Task 10)

The existing-show list, search, poster thumbnails and season pills are good and should be reused by the batch table rather than rebuilt.

- [ ] **Step 1:** Create `ShowPicker.vue` as a popover/combobox. Props:

```ts
defineProps<{
  modelValue: string
  mediaType: 'series' | 'movie'
  shows: Show[]
  existingMovies: string[]
  folderMap: Record<string, { shokoId: number; name: string; posterUrl?: string }>
}>()
defineEmits<{
  'update:modelValue': [value: string]
  'select-show': [show: Show]   // carries seasons for the season hint
}>()
```

Reuse the search input, poster thumbnails, per-show season pills and `findShokoPoster` logic from `DetailsStep.vue:55-72, 110-242`. The trigger is the row's Show cell (a button showing the current name).

- [ ] **Step 2:** `npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 3:** Commit: `refactor: extract ShowPicker from DetailsStep`

---

### Task 5: Create BatchDestinationsStep.vue

**Files:** create `frontend/src/components/link-wizard/BatchDestinationsStep.vue`

This is the core of the change.

- [ ] **Step 1:** Define the row type and props/emits:

```ts
export interface BatchRow {
  source: DownloadItem
  type: 'series' | 'movie'
  name: string
  season: number
  selectedShowId?: number
  detectedName: string
  detectedSeason: number | null
  multiSeasons: number[]
}

defineProps<{
  rows: BatchRow[]
  shows: Show[]
  existingMovies: string[]
  folderMap: Record<string, { shokoId: number; name: string; posterUrl?: string }>
  mediaDir: string
  moviesDir: string
}>()
defineEmits<{
  'update:rows': [rows: BatchRow[]]
  'apply-all': [patch: Partial<Pick<BatchRow, 'name' | 'season' | 'type'>>]
  'use-detected': []
  confirm: []
  back: []
}>()
```

- [ ] **Step 2:** Render the table per the design spec: Source, Type, Show (ShowPicker), Season, Destination, Status. Destination is derived:

```ts
function rowDestination(r: BatchRow): string {
  if (r.type === 'movie') return `${props.moviesDir}/${r.name}`
  if (r.multiSeasons.length) return `${props.mediaDir}/${r.name}`
  return `${props.mediaDir}/${r.name}/Season ${r.season}`
}
```

Status derives `ready | needs name | multi-season | already linked`. Multi-season rows render a read-only `S{min}–S{max}` chip and are excluded from "apply season to all".

- [ ] **Step 3:** Add the bulk action bar: **Apply show to all**, **Apply season to all**, **Apply type to all**, **Use detected values**. Keep edits immutable (`emit('update:rows', next)`), never mutate props.

- [ ] **Step 4:** Disable the confirm CTA and show the reason when any row is `needs name`; show totals (sources, files, size).

- [ ] **Step 5:** `npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 6:** Commit: `feat: add batch destinations step with apply-to-all`

---

### Task 6: Rewrite LinkWizardView state to the batch model

**Files:** `frontend/src/views/LinkWizardView.vue`

- [ ] **Step 1:** Replace the queue state (`LinkWizardView.vue:35-41, 59-66`) with:

```ts
const batch = ref<BatchRow[]>([])
const linkDirs = ref({ downloadDir: '', mediaDir: '', moviesDir: '' })
const step = ref(1) // 1 Source, 2 Destinations, 3 Confirm, 4 Progress, 5 Done
const previewResults = ref<LinkResult[]>([])
const itemResults = ref<(LinkResult | null)[]>([])
```

- [ ] **Step 2:** Replace `startLinking`/`selectSource`/`beginSource`/`nextInQueue` (`161-180, 265-279`) with a single builder that maps selected sources to rows and pre-fills from the parser:

```ts
async function buildBatch(items: DownloadItem[]) {
  const rows = await Promise.all(items.map(async (source) => {
    let name = source.name
    let detectedSeason: number | null = null
    try {
      const p = await api.parseRelease(source.name)
      name = p.name || source.name
      detectedSeason = p.season
    } catch { /* leave name as source name; user must confirm */ }
    const multiSeasons = source.seasons ?? []
    const type = inferType(source, detectedSeason)
    return {
      source, type, name,
      season: detectedSeason ?? 1,
      detectedName: name, detectedSeason, multiSeasons,
    } satisfies BatchRow
  }))
  batch.value = rows
  step.value = 2
}
```

`inferType`: `movie` when `!source.isDir && source.videoCount === 1 && detectedSeason === null && !source.seasons.length`, else `series`.

- [ ] **Step 3:** Fetch `getLinkDirs()` in `onMounted` alongside the existing fetches, and wrap the whole `onMounted` body so a library/Shoko failure cannot abort it (review finding K1).

- [ ] **Step 4:** Update the step indicator to the five steps and route `SourceStep` → `BatchDestinationsStep` → `ConfirmStep` → `ProgressStep` → `DoneStep`. Remove the `TypeStep`/`DetailsStep` blocks (`LinkWizardView.vue:364-390`).

- [ ] **Step 5:** `npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 6:** Commit: `refactor: drive link wizard from a batch draft`

---

### Task 7: Batch Confirm

**Files:** `frontend/src/components/link-wizard/ConfirmStep.vue`

- [ ] **Step 1:** Change props to `rows: BatchRow[]` and `previews: (LinkResult | null)[]` plus `collisions: string[]`. Fetch previews in the wizard when entering step 3:

```ts
previewResults.value = await Promise.all(batch.value.map(r =>
  api.linkPreview({
    source: r.source.name,
    type: r.type,
    name: r.name,
    season: r.type === 'series' && !r.multiSeasons.length ? r.season : 0,
    dryRun: true,
  }).catch(() => null)
))
```

- [ ] **Step 2:** Render one row per source with destination, linked/skipped counts, and a warning when `skipped > 0`. Show batch totals across all previews.

- [ ] **Step 3:** Add intra-batch collision detection in the wizard and display it here: group rows by `(destDir, basename(source files))`; if two rows share a destination and any source basename collides, list it.

- [ ] **Step 4:** `npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 5:** Commit: `feat: batch confirm with per-row preview and collision warnings`

---

### Task 8: Batch Progress and execution

**Files:** `frontend/src/views/LinkWizardView.vue`, `frontend/src/components/link-wizard/ProgressStep.vue`

- [ ] **Step 1:** Replace `executeLink` (`236-263`) with a sequential loop:

```ts
async function executeBatch() {
  step.value = 4
  itemResults.value = batch.value.map(() => null)
  for (let i = 0; i < batch.value.length; i++) {
    const r = batch.value[i]
    activeIndex.value = i
    try {
      itemResults.value[i] = await api.link({
        source: r.source.name, type: r.type, name: r.name,
        season: r.type === 'series' && !r.multiSeasons.length ? r.season : 0,
        dryRun: false,
      })
    } catch { itemResults.value[i] = null }
  }
  step.value = 5
}
```

- [ ] **Step 2:** In `ProgressStep.vue`, show an overall bar (`completed / total`) plus the active item's file progress from `link:progress`. Scope the progress log by resetting `linkProgress` at the start of each item.

- [ ] **Step 3:** Keep the existing `link:complete` handler but treat it as advisory; the loop is the source of truth for batch completion.

- [ ] **Step 4:** `npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 5:** Commit: `feat: execute link batches sequentially with aggregate progress`

---

### Task 9: Batch Done and retry

**Files:** `frontend/src/components/link-wizard/DoneStep.vue`

- [ ] **Step 1:** Change props to `rows: BatchRow[]` and `results: (LinkResult | null)[]`. Compute aggregate linked/skipped/failed and render a per-item table.

- [ ] **Step 2:** Add a **Retry failed** action that re-runs only the rows whose result is null or has `failed > 0`, by emitting `retry: [indices: number[]]`.

- [ ] **Step 3:** Keep "View Library" and "Link another batch" (reset to step 1).

- [ ] **Step 4:** `npx vue-tsc --noEmit` — expect no errors.

- [ ] **Step 5:** Commit: `feat: batch results screen with retry`

---

### Task 10: Retire TypeStep and DetailsStep

**Files:** delete `frontend/src/components/link-wizard/TypeStep.vue`, `DetailsStep.vue`; update imports

- [ ] **Step 1:** Confirm neither component is referenced anywhere (`grep -r "TypeStep\|DetailsStep" frontend/src`).
- [ ] **Step 2:** Delete both; remove now-unused imports in `LinkWizardView.vue`.
- [ ] **Step 3:** `npx vue-tsc --noEmit` — expect no errors.
- [ ] **Step 4:** Commit: `refactor: remove per-item type/details steps`

---

### Task 11: Persist the batch draft

**Files:** `frontend/src/views/LinkWizardView.vue`

- [ ] **Step 1:** Persist `batch` + `step` to `sessionStorage` on change and restore on mount (skip restore when a `?source=` deep link is present).
- [ ] **Step 2:** Clear on successful completion and on `reset()`.
- [ ] **Step 3:** `npx vue-tsc --noEmit` — expect no errors.
- [ ] **Step 4:** Commit: `feat: persist link batch draft across navigation`

---

### Task 12: Manual smoke test

- [ ] **Step 1:** Start backend + frontend dev servers.
- [ ] **Step 2:** Select 3 episode files of one show → set show/season once via "Apply show/season to all" → Confirm shows 3 destinations → link → Done lists 3.
- [ ] **Step 3:** Select a folder containing `Season 1/` and `Season 2/` → row shows `S1–S2`, season input is read-only, Confirm reports both seasons.
- [ ] **Step 4:** Select 2 sources that would land on the same destination with the same filename → Confirm flags the collision.
- [ ] **Step 5:** Refresh mid-batch → draft is restored.
- [ ] **Step 6:** Link a batch, then check History shows one entry per item and the Library reflects all of them.

---

## Phase 2 — Backend batch endpoints and batch undo

### Task 13: Batch link endpoints

**Files:** `internal/api/link_handler.go`, `internal/api/router.go`, `internal/linker/linker.go`

- [ ] **Step 1:** Add `POST /link/batch` accepting `{ items: LinkRequest[] }`. Execute sequentially, calling `linker.Link` per item, broadcasting `link:progress` with `{ itemIndex, itemTotal, file, status, current, total }`.
- [ ] **Step 2:** Return `{ results: LinkResult[], linked, skipped, failed, size }`.
- [ ] **Step 3:** Add `POST /link/batch/preview` (same shape, `DryRun: true`, no hub).
- [ ] **Step 4:** Point the frontend at the batch endpoints.
- [ ] **Step 5:** `go build ./...`; commit: `feat: batch link and preview endpoints`

### Task 14: Batch undo

**Files:** `internal/database/database.go`, `internal/linker/linker.go`, `internal/api/link_handler.go`

Per-item history means "Undo Last" only reverses the final item of a batch (see design spec).

- [ ] **Step 1:** Add a `batch_id` column to `history` (default empty) via migration.
- [ ] **Step 2:** `POST /link/batch` generates one `batch_id`, writes it on each item's history row, and returns it.
- [ ] **Step 3:** Add `POST /link/undo/batch` accepting `{ batchId }` that removes all files for that batch and deletes the rows, reusing the safety checks in `linker.Undo`.
- [ ] **Step 4:** Surface "Undo this batch" on the Done screen.
- [ ] **Step 5:** `go build ./...`; commit: `feat: reversible link batches`

---

## Open follow-ups (not in this plan)

- File renaming to media-server conventions (review finding A1) — the largest remaining expectation gap.
- Sanitising `Name` against path traversal (review finding D9).
- Per-item Cancel in Progress (review finding G1).
- Accessibility of the selection checkbox and step indicator (review findings L1–L3).