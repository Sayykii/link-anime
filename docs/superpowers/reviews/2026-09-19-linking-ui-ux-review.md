# link-anime UI/UX Review — Why Linking Feels Unintuitive

**Date:** 2026-09-19
**Scope:** Whole-app UI/UX with a deep dive on the linking workflow (wizard, source selection, naming, confirm, progress, completion, bulk queue, unlink lifecycle).
**Method:** Static reading of the Vue 3 frontend, the Go backend that backs each interaction, and the existing `docs/superpowers` plans/specs. Every finding below is grounded in a file and line reference. No live browser session was available, so findings are code-derived; anything that would need pixel verification is marked as such.

---

## 1. Executive summary

The linking wizard is structurally competent — it has clear steps, a preview, live progress, and a safety-conscious unlink/undo path. The problem is not that it is broken. The problem is that **its mental model is inverted and it hides the two things users actually care about: what the files will be named, and where they will end up.**

Five themes dominate:

1. **The tool links folders, but users think in shows and episodes.** The wizard asks for a Name and Season, creates `Media/<Name>/Season <n>/`, then drops the download's files in **with their original release filenames unchanged** (`internal/linker/linker.go:83-84, 111-112`). Nothing in the UI ever says this. Users who expect "it will organise my episodes as `Show - S01E03.mkv`" will be surprised, and media servers that match on filename may not pick the files up at all.
2. **Selection is ambiguous by design.** In the source list, clicking the row immediately jumps to Step 2 *and* silently selects it (`frontend/src/views/LinkWizardView.vue:169-174`), while clicking the adjacent checkbox does bulk multi-select (`SourceStep.vue:95-101`). Two different actions, one visual unit, no labels.
3. **Several inputs silently override the user.** A source folder containing `Season 1/` and `Season 2/` subfolders ignores the season you chose and links *all* seasons (`linker.go:34-46, 151-188`). A parser failure turns the raw release name into the destination folder (`LinkWizardView.vue:191-193`). Clearing the season field becomes `Season 0` (`DetailsStep.vue:249`).
4. **The user cannot verify the outcome before committing.** The preview knows the exact destination directory, file count, skipped count and file list, but the Confirm screen only renders the directory and three numbers (`ConfirmStep.vue:58-66`). It never lists the files, never names which ones will be skipped, and never previews the final filenames.
5. **Recovery is weak.** There is no Undo at the moment of success (`DoneStep.vue:122-129`), no draft persistence if you leave the page mid-flow, and no cancel once linking starts (`ProgressStep.vue`).

### Top findings by severity

| # | Severity | Finding | Evidence |
|---|----------|---------|----------|
| A1 | High | Files are never renamed; destination keeps raw release filenames, but UI implies naming control | `linker.go:83-84,111-112` |
| F1 | High | Multi-season source folders silently ignore the chosen season and link every detected season | `linker.go:34-46,151-188` |
| D9 | High | `Name` is unsanitised and interpolated into a filesystem path → path traversal / bad folder names | `link_handler.go:22-25`, `linker.go:29-31` |
| B1 | High | Row click = immediate advance + silent select; checkbox = bulk select. Two actions, no labels | `LinkWizardView.vue:169-174`, `SourceStep.vue:95-121` |
| K1 | High | A library-fetch failure makes `onMounted` reject and skips Shoko setup entirely | `LinkWizardView.vue:105-112` |
| K2 | High | Parser failure uses the raw release name as the destination folder | `LinkWizardView.vue:191-193` |
| E1 | Medium | Preview fetches the file list but Confirm never shows it | `ConfirmStep.vue:58-66` |
| B3 | Medium | Two different definitions of "linked" (nlink scan vs DB history) can disagree on screen | `scanner.go:158,171`, `linker.go:524-599` |
| B2 | Medium | `linkedSources` prop passed into SourceStep but never used; Linked badge never shows the target | `SourceStep.vue:19` |
| D3 | Medium | Duplicate-season detection only fires if you *click* an existing show; typing its name bypasses it | `LinkWizardView.vue:95-100,210-214` |
| J2 | Medium | Mobile step indicator shows bare numbers only — no labels | `LinkWizardView.vue:340-341` |
| I1 | Medium | Bulk mode re-asks Type and Details for every item; no "apply to all" | `LinkWizardView.vue:265-279` |
| H1 | Medium | No Undo action on the success screen | `DoneStep.vue:122-129` |
| J1 | Medium | Wizard state is lost on refresh/navigation; no URL or persisted draft | `LinkWizardView.vue` (no persistence) |
| L1 | Medium | Custom checkbox is a plain `<button>` with no `role`/`aria-checked`/label | `SourceStep.vue:95-101` |

### Highest-severity findings outside linking (full list in §7)

- **RSS rule dialog crashes on open (High).** `<SelectItem value="">` at `RSSView.vue:546,614` throws inside reka-ui's `SelectItem` setup (confirmed against `node_modules/reka-ui/dist/Select/SelectItem.js:89`), so the Create/Edit Rule dialog should fail to render. Download's Nyaa filter (`DownloadsView.vue:743`) uses the same pattern.
- **Settings can silently blank saved config (High).** `SettingsView.vue:41-48`: one `Promise.all` couples settings to the API-key fetch; if the key fetch fails, the form renders empty defaults and Save can overwrite real paths/credentials.
- **Library fetch errors masquerade as empty libraries (High).** `LibraryView.vue:84-86,146-147`, `DashboardView.vue:43-48`, `SeriesDetailView.vue:50-51` all swallow the error and render "No shows yet" / "Series not found".
- **Library search silently misses page 2+ (High).** `LibraryView.vue:113-120,363` filters only loaded series while hiding Load More during search.
- **Keyboard dead ends (High).** Library poster cards (`LibraryView.vue:292-296`) and the poster grid generally are mouse-only.

---

## 2. How linking works today

### Entry points

| Entry point | Label | Target |
|---|---|---|
| Sidebar | "Link" | `/link` |
| Command palette | "Link Wizard" | `/link` |
| Dashboard empty state | "Link New Content" | `/link` |
| Library empty states (×4) | "Link New Content" | `/link` |
| History empty state | "Link New Content" | `/link` |
| Downloads row action | "Link" / "Re-link" | `/link?source=<name>` → auto-selects and jumps to Step 2 |
| Page heading | "Link Wizard" | — |

That is **four different names for one destination** ("Link", "Link Wizard", "Link New Content", "Link/Re-link"). None of them states the goal in the user's terms (e.g. "Add to library").

### The six steps

1. **Source** (`SourceStep.vue`) — list downloads, optional text filter (only shown when >5 items), toggle to show already-linked items, checkbox multi-select, row click to proceed.
2. **Type** (`TypeStep.vue`) — Series or Movie, as a full step.
3. **Details** (`DetailsStep.vue`) — name, suggested name, existing-show/movie picker with search, season number, duplicate warning, poster.
4. **Confirm** (`ConfirmStep.vue`) — source/type/name/season recap, `destDir`, linked/skipped/size, "Link Now".
5. **Progress** (`ProgressStep.vue`) — WebSocket-driven progress bar + per-file status log.
6. **Done** (`DoneStep.vue`) — linked/skipped/failed counts, expandable failure/skip lists, Link Next / Link Another / View Library.

### Bulk queue

Selecting ≥2 checkboxes and pressing "Link N selected" builds a queue; the user then walks Type→Details→Confirm→Progress→Done once per item, with a `1 / N` badge at the top (`LinkWizardView.vue:310-315`).

---

## 3. Findings

### A. Mental model and expectation gaps

**A1 — Files are never renamed, but the UI implies they are. (High)**
The wizard's Step 3 is titled "Series Details" / "Movie Details" and asks you to "Confirm the name and season" (`DetailsStep.vue:78-82`). The backend uses that name only for the *folder*: `destDir = mediaDir/<Name>/Season <n>` and `destFile = destDir/<original filename>` (`linker.go:31, 84`). The actual `.mkv` keeps the release name verbatim. A user who links `[Group] Show - 03 [1080p].mkv` into "My Show / Season 1" gets `My Show/Season 1/[Group] Show - 03 [1080p].mkv`, not `My Show/Season 1/My Show - S01E03.mkv`. This is the single largest gap between what the UI promises and what it does — and it directly determines whether Jellyfin/Shoko recognise the result.
*Fix direction:* either rename on link (with a template), or make the no-rename behaviour explicit and show the resulting filename in Confirm.

**A2 — The destination path is invisible until the last step. (Medium)**
Step 3 gives no live feedback about where files will land. You only see `destDir` on the Confirm screen (`ConfirmStep.vue:61`). A live "Destination: `Media/My Show/Season 1/`" preview under the name field would remove most of the uncertainty.

**A3 — "Hardlink" jargon is used without explanation at the decision point. (Low)**
The page subtitle says "Hardlink anime from downloads to your media library" (`LinkWizardView.vue:306`), and the Confirm CTA is "Link Now". There is no reassurance that linking uses no extra disk space and leaves originals in place — the two concerns a homelab user actually has. The README explains it; the UI does not.

**A4 — Nothing sets expectations about the Shoko scan afterwards. (Low)**
The backend fires an async Shoko import after a successful link (`link_handler.go:61-70`). The Done screen never mentions it, so a user who opens their media server and sees nothing yet may assume the link failed.

### B. Source selection (Step 1)

**B1 — Two competing actions in one row, unlabelled. (High)**
The checkbox `<button>` toggles bulk selection (`SourceStep.vue:95-101`). The rest of the row is a separate `<button>` that calls `selectSource`, which *also* mutates the selection to just that item and jumps to Step 2 (`LinkWizardView.vue:169-174`). So:
- Clicking a row to inspect it silently starts a link flow.
- Clicking a row discards a multi-selection you were building.
- Nothing tells the user the checkbox is for "link several" while the row is for "link this one".

**B2 — `linkedSources` is passed to SourceStep but never used. (Medium)**
`SourceStep.vue:19` declares the `linkedSources` prop; the template never references it. The "Linked" badge is driven only by `item.linked` (`SourceStep.vue:111`), so unlike Downloads (`DownloadsView.vue:524-526`) the wizard never tells you *which show/season* an already-linked item points to. Dead prop + missing information.

**B3 — Two definitions of "linked" that can disagree. (Medium)**
`DownloadItem.linked` is computed from hardlink count >1 on disk (`scanner.go:158,171`), which is true for *any* hardlink, not just this app's. The linked-label comes from the `linked_files`/`history` tables (`linker.go:524-599`). An item hardlinked by some other tool shows a green "Linked" badge with no target; an item whose library copy was deleted may show no badge while history still claims it. The two notions are shown side by side in Downloads (`DownloadsView.vue:509-526`).

**B4 — The filter input appears/disappears at an arbitrary threshold. (Low)**
The search box only renders when `downloads.length > 5` (`SourceStep.vue:57`), while the show/hide-linked toggle always renders. The layout shifts and small libraries lose the affordance for no stated reason.

**B5 — The linked toggle label describes state, not action. (Low)**
"Showing linked" / "Hiding linked" (`SourceStep.vue:76`) is ambiguous about what clicking will do. "Show already-linked" with a check state would be clearer.

**B6 — A fetch error looks identical to an empty folder. (Medium)**
`loadDownloads` reports failure with a toast only (`LinkWizardView.vue:144-146`); the card then renders "No downloads found in the download directory" (`SourceStep.vue:52-54`). If the toast is missed, the user concludes there is nothing to link. There is no inline error state and no retry button in the card.

**B7 — Already-linked items are hidden by default, with no count of what is hidden. (Low)**
Default `showLinked = false` (`LinkWizardView.vue:33`). A user who just linked something and returns to the wizard sees an empty-ish list with no hint that items were filtered out. The toggle's icon-only label on mobile makes this worse.

**B8 — No sort, no grouping, no "newest first". (Low)**
The list is alphabetical (`scanner.go:176-178`). After a batch of downloads, the newest — the ones you most likely want — are buried. Downloads has sort controls (`DownloadsView.vue:410-437`); the wizard does not.

### C. Type step (Step 2)

**C1 — A full step for a binary choice. (Medium)**
Type is one bit of information but consumes an entire screen and a click (`TypeStep.vue`). Since the Common case is overwhelmingly "series", and the parser already tells us whether a season was detected, this could be a defaulted segmented control on the Details step, with the step removed.

**C2 — No inference or pre-selection. (Medium)**
The parse result includes season but not type. However, heuristics are cheap: a source with a detected season, multiple episodes, or a `Season NN` subfolder is almost certainly a series; a single loose video with no season is likely a movie. None of this is used — the user always answers the same question from scratch.

**C3 — The two options are visually identical, so neither reads as the default. (Low)**
Both are `variant="outline"` (`TypeStep.vue:24-39`). A default/primary treatment on the likely choice would speed the flow.

### D. Details step (Step 3)

**D1 — The "Suggested: … Use this" affordance is effectively unreachable. (Medium)**
`parseName` sets `showName = result.name` (`LinkWizardView.vue:186-187`), and the suggestion UI only renders when `suggestedName !== showName` (`DetailsStep.vue:100`). They start equal, so the suggestion row never appears on the happy path. The only way to see it is to edit the name away and back. The intent — "here is the cleaned-up name, accept it" — is lost.

**D2 — No live destination preview. (Medium)** — see A2.

**D3 — Duplicate detection depends on clicking, not on the value. (Medium)**
`duplicateSeasonWarning` only computes when `selectedShow` is set (`LinkWizardView.vue:95-100`), and `selectedShow` is cleared the moment the typed name diverges (`LinkWizardView.vue:210-214`). So typing the exact name of an existing show produces **no** duplicate warning and no confirmation that you are adding to it. Conversely, if you select a show and then tweak the name, the warning silently disappears. Validation should be derived from the name value against the shows list, not from a separate selection object.

**D4 — Auto-picking `maxSeason + 1` is a guess presented as a default. (Low)**
`selectExistingShow` jumps the season to `Math.max(...seasons) + 1` (`LinkWizardView.vue:204-207`). For a show whose latest season folder is empty or for a special/recap, this is wrong, and the "Next available" hint (`DetailsStep.vue:255`) presents the guess with more confidence than it deserves. A dropdown of existing seasons + "new season" would be safer.

**D5 — Season 0 is allowed but labelled "Season 0". (Low)**
`min="0"` (`DetailsStep.vue:251`) and the backend writes `Season 0` (`linker.go:31`). Jellyfin/Shoko expect "Specials". Either map 0→"Specials" or prevent it.

**D6 — Clearing the season number silently becomes 0. (Low)**
`@update:model-value="$emit('update:seasonNumber', Number($event))"` (`DetailsStep.vue:249`); an empty input yields `Number('') === 0`. Combined with D5, an accidental clear produces a "Specials" folder.

**D7 — The duplicate warning is advisory, never a gate. (Low)**
It renders amber text (`DetailsStep.vue:259-261`) but does not change the Preview button or require acknowledgement. Because the copy says "already exists (N episodes)" but not *what will happen* (files will be skipped), it is easy to proceed into a no-op link.

**D8 — Movie naming does not follow media-server conventions. (Medium)**
Movies land at `moviesDir/<Name>/<original filename>` (`linker.go:29, 84`). The parser preserves years as `Name (2025)` (`parser.go:188-191`), so the folder may be fine, but the *file* keeps its release name. Jellyfin's movie matcher generally wants `<Name> (<Year>)/<Name> (<Year>).ext`. Same root cause as A1.

**D9 — `Name` is not sanitised before becoming a path. (High — correctness/security)**
`handleLink` validates only non-empty and type (`link_handler.go:22-30`), then `linker.Link` does `filepath.Join(mediaDir, req.Name, ...)` (`linker.go:29-31`). `filepath.Join` cleans `..`, so a name like `../../somewhere` escapes the media root. A name containing `/` silently creates nested folders; trailing spaces / dots / reserved characters produce folders that are hard to remove on some platforms. There is no client-side validation either. At minimum this needs server-side sanitisation and a clear client-side error.
*(Note: the most recent commit "fix: issue on trailing spaces in folders" suggests this class of bug has already bitten in practice.)*

**D10 — Movie "existing item" picker and series picker share one search box. (Low)**
`showSearch` is reused for both lists (`DetailsStep.vue:38, 116, 205`), but only one list renders at a time, so it is harmless — worth noting only because it hints the step is doing too much at once.

### E. Confirm and preview (Step 4)

**E1 — The file list is fetched but not shown. (Medium)**
The dry-run response includes `result.Files` (`linker.go:131`, populated on dry run too), but `ConfirmStep` renders only `destDir`, `linked`, `skipped`, `size` (`ConfirmStep.vue:58-66`). The user cannot see which files will be linked, so "linked: 12, skipped: 3" is an unexplained arithmetic problem rather than information.

**E2 — Skipped files are not identified. (Medium)**
`skipped` is a bare number (`ConfirmStep.vue:63`). "Already exists: 3" does not say which three, nor whether they are identical hardlinks (harmless, `linker.go:198-212`) or same-name-different-content collisions (potentially losing an episode). These are very different situations rendered identically.

**E3 — No warning that linking merges into an existing folder. (Medium)**
If `Media/My Show/Season 1/` already exists, files are added and same-name files skipped. The Confirm screen says nothing about merging, and combined with D3 there is no reliable duplicate signal. A user can believe they are creating something new when they are mutating an existing season.

**E4 — No disk-space reassurance at the commit point. (Low)**
See A3. The Confirm screen is the right place for "no extra disk space used — originals stay in downloads."

**E5 — `previewResult.size` is labelled "Total size" with no unit context beyond `formatSize`. (Low)**
Fine functionally, but it is the *linked* size, which for a partial skip is not the season's size. Minor copy ambiguity.

### F. Multi-season silent override

**F1 — The chosen season is ignored for multi-season source folders. (High)**
When the source is a directory containing `Season NN` subfolders, `linker.Link` short-circuits to `linkMultiSeason`, which derives seasons from the directory names and ignores `req.Season` entirely (`linker.go:34-46, 151-188`). The user selected "Season 3" and gets whichever seasons the folder happens to contain. The UI never detects or announces this. `FindSeasonDirs` uses a `Season\s*\d+` / `S\d+` match (`scanner.go:227-269`), so this triggers on any folder that looks like a season pack.
*Fix direction:* detect this at preview time, show "This folder contains Seasons 1–2; all will be linked" and disable/ignore the season field.

### G. Progress (Step 5)

**G1 — No cancel. (Medium)**
Once `executeLink` runs, the only control is to wait (`ProgressStep.vue`). For a large folder this can be a long, opaque wait. The backend is a synchronous loop (`linker.go:82-102`); cancelling would need either a context or at least a "you can leave this page" note.

**G2 — Progress silently degrades without WebSocket. (Low)**
`linkProgress` is fed exclusively by `link:progress` events (`LinkWizardView.vue:124-128`). If the socket is down, the bar sits at 0% with an empty log until the awaited HTTP response resolves. There is no "reconnecting / progress unavailable" state.

**G3 — Per-file status vocabulary is unglossed. (Low)**
Badges read `linked` / `skipped` / `failed` (`ProgressStep.vue:26-31`). "skipped" is the one that needs clarity ("already linked").

### H. Done and recovery (Step 6)

**H1 — No Undo at the point of success. (Medium)**
`DoneStep` offers "Link Next", "Link Another", "View Library" (`DoneStep.vue:122-129`). The undo machinery exists (`HistoryView` "Undo Last", `api.undo`) but is two navigations away. Most users want to reverse a mistake immediately, while they still remember what they did.

**H2 — "Link Another" resets everything including the queue context. (Low)**
`reset()` (`LinkWizardView.vue:283-299`) clears the queue and selection and re-fetches. Reasonable, but there is no distinction between "link another like this one" and "start over".

**H3 — Skipped files during a real (non-preview) link are easy to miss. (Medium)**
The Done screen shows the skipped count prominently but only list details behind an expandable disclosure that is conditional on `hasIssues` (`DoneStep.vue:80-119`). If the user does not expand it, they never learn which files did not link. For a batch where 3 of 12 silently collided, this is a silent partial failure.

**H4 — Failure reasons are absent. (Low)**
`failed` files are listed by name only (`DoneStep.vue:91-103`); the backend increments `Failed` without capturing an error (`linker.go:191-195, 220-223`). The user knows *that* it failed, never *why*.

### I. Bulk mode

> **Resolved by design.** The batch queue is to be replaced by an editable Destinations table with "apply to all" presets. See `docs/superpowers/specs/2026-09-19-batch-linking-design.md` and `docs/superpowers/plans/2026-09-19-batch-linking.md`. Findings I1–I5 below document the current behaviour that the redesign replaces.

**I1 — Type and Details are re-asked per item, with no "apply to all". (Medium)**
`nextInQueue` resets `mediaType='series'`, blanks the name, and resets the season (`LinkWizardView.vue:265-279`). For a queue of episodes that all belong to one show/season, the user repeats Steps 2–4 N times. This is the most tedious part of the tool.

**I2 — The queue cannot be reviewed, reordered, or pruned. (Medium)**
Once "Link N selected" is pressed, there is no screen showing the queue. You cannot remove an item or see what is left beyond a `1 / N` badge (`LinkWizardView.vue:310-315`).

**I3 — Default type is always series in bulk. (Low)**
`mediaType.value = 'series'` on each queue advance (`LinkWizardView.vue:269`). Correct for anime, but it means a mixed selection needs manual correction every time with no visual cue that it changed.

**I4 — The queue badge disappears between steps. (Low)**
`v-if="isBulkMode && step > 1"` — so on Step 1 after finishing (before reset) it is hidden; during progress it is shown. Minor continuity gap.

**I5 — No way to skip an item mid-queue. (Low)**
Only "Back" and forward flow; no "skip this one".

### J. Wizard shell and state

**J1 — No draft persistence; refresh or navigation loses everything. (Medium)**
All state is component-local refs (`LinkWizardView.vue:26-79`). Leaving `/link` unmounts and resets. There is no URL step state, no Pinia draft, no sessionStorage. A user who navigates to check the library and comes back starts from zero — including a multi-item queue.

**J2 — Mobile step indicator loses its labels. (Medium)**
`<span class="hidden sm:inline">{{ s.num }}. {{ s.label }}</span>` / `<span class="sm:hidden">{{ s.num }}</span>` (`LinkWizardView.vue:340-341`). On phones the user sees `1 2 3 4` with no idea what they mean, on a page whose heading is "Link Wizard". Either keep short labels or show the current step's name.

**J3 — No focus management between steps. (Medium — accessibility)**
Steps swap via `v-if` (`LinkWizardView.vue:349-424`) with no focus move or live-region announcement. Keyboard/screen-reader users are not told the step changed and must re-tab from the top. There is no `<h2>` per step either, so heading navigation is unhelpful.

**J4 — Steps 5 and 6 are invisible in the indicator. (Low)**
The indicator lists only Source/Type/Details/Confirm (`LinkWizardView.vue:320-325`). During Progress/Done all four render as completed, which is slightly misleading — it looks like a finished 4-step task while work is still running or after it finished.

**J5 — Step buttons go backwards only, with no tooltip. (Low)**
`@click="s.num < step && step < 5 ? step = s.num : null"` (`LinkWizardView.vue:330`). Backward navigation is a nice touch, but the disabled-forward behaviour is unexplained; a user may click "3. Details" and nothing happens with no feedback.

### K. Robustness and error handling

**K1 — A failed library fetch aborts Shoko setup and throws. (High)**
`await Promise.all([library.fetchShows(), library.fetchMovies()])` (`LinkWizardView.vue:105`) is not wrapped in try/catch. `fetchShows`/`fetchMovies` have no internal catch (`stores/library.ts:15-31`). One failure rejects the whole `onMounted`, so `folderMap` is never loaded, `shokoAvailable` stays false, and the deep-link `?source=` handling is skipped. The user sees a wizard with no posters and no auto-selection, plus an unhandled rejection in the console.

**K2 — Parser failure becomes the folder name. (High)**
`catch { showName.value = name }` (`LinkWizardView.vue:191-193`) uses the entire release string, e.g. `[Group] Show - 03v2 [1080p][AAC].mkv`. The Details input then contains that, and unless the user notices and edits it, that string becomes the library folder. A safer fallback is to leave the field empty (forcing a choice) or strip the extension only.

**K3 — No retry affordance on load errors. (Medium)**
Covered in B6. Applies to `loadDownloads`, `goToConfirm` preview failures (toast + stay, `LinkWizardView.vue:229-231`), and `executeLink` (toast + back to Step 4, `LinkWizardView.vue:259-262`). All are toast-only, transient, and non-actionable.

**K4 — WebSocket `link:complete` and the HTTP response race. (Low)**
Both set `finalResult`/step 6 (`LinkWizardView.vue:130-133, 253-256`), guarded by `if (!finalResult.value)`. Functionally OK, but `link:progress` events are not scoped to the current operation, so a second concurrent link (e.g. auto-link from RSS) could inject events into this wizard's log.

**K5 — `goToLink` relies on exact name match. (Low)**
`downloads.value.find(d => d.name === sourceParam)` (`LinkWizardView.vue:116`). If the download was renamed between the list render and the click, nothing happens and no message is shown; the query is also stripped immediately with `router.replace('/link')` (`LinkWizardView.vue:119`), so the link is not refreshable/shareable.

### L. Accessibility (cross-cutting)

- **L1 — Custom checkbox is not a checkbox. (Medium)** `SourceStep.vue:95-101`: a `<button>` with a `Check` icon, no `role="checkbox"`, no `aria-checked`, no accessible name. Screen readers announce a nameless button.
- **L2 — Icon-only buttons lack `aria-label`. (Medium)** e.g. the mobile menu (`App.vue:84-86`), the filter-clear `X` (`SourceStep.vue:60-66`, `DetailsStep.vue:117-123`), sort/refresh icons. Titles exist only on some.
- **L3 — No `aria-current` on the step indicator. (Low)** `LinkWizardView.vue:328-343` uses a `disabled` attribute for "not yet", which screen readers read as unavailable rather than "current".
- **L4 — Color-only signalling. (Low)** Amber duplicate warning (`DetailsStep.vue:259`) and green "Linked" tint rely on colour, though the linked badge does include text.
- **L5 — No live region for progress. (Low)** Progress percent and step changes are not announced.
- **L6 — `prefers-reduced-motion` not honoured for animations. (Low)** `frontend/src/assets/index.css` defines transitions/animations (page transitions, `menacing-overlay`, pulse) — see §M for the CSS findings.

### M. Cross-screen consistency and the rest of the app

The link experience does not exist in isolation; it inherits inconsistencies from the shell. Full per-file findings from the parallel screen audit are incorporated below. The most relevant for linking:

- **M1 — Heading style drift. (Medium)** The convention is `font-display text-3xl tracking-wider uppercase` (e.g. `DownloadsView.vue:363`, `LinkWizardView.vue:305`). `HistoryView.vue:142` still uses `text-3xl font-bold`, and the subtitle lacks the `text-sm mt-1` pattern. The earlier UI/UX plan fixed Downloads but not History (`docs/superpowers/plans/2026-03-23-ui-ux-improvements.md:13-42`).
- **M2 — "Link" terminology is inconsistent** across entry points (see §2) and between pages.
- **M3 — Status color semantics drift** — green is used for both "linked" and "seeding/complete", amber for both "skipped" and "warning".

**See §7 (Appendix) for the complete per-screen findings**, including a confirmed functional crash in the RSS rule dialog and a high-severity Settings bug that can blank saved config.

---

## 4. Prioritized recommendations

### P0 — Trust: the tool must not surprise or silently override

1. **Sanitise `Name` server-side** and validate client-side (reject `/`, `..`, control chars; trim trailing dots/spaces; cap length). Return a clear error. *(D9)*
2. **Surface multi-season detection in the UI.** At preview time, if the source contains season subfolders, show exactly which seasons will be linked, make it read-only, and stop pretending the season field applies. *(F1)*
3. **Fix the parser-failure fallback** so the raw release name never silently becomes a folder. Leave the field empty or use a conservative cleaned string and flag it. *(K2)*
4. **Wrap the library fetch in try/catch** so a Shoko/library outage degrades gracefully instead of aborting the wizard. *(K1)*
5. **Make the no-rename behaviour explicit**, and show the resulting destination filenames in Confirm. If renaming is out of scope, say so; if it is in scope, add a naming template. *(A1, D8, E1)*

### P1 — Make the common path obvious

6. **Redesign source selection:** separate "select" (checkbox) from "open/proceed" (row), label the multi-select affordance, show the linked target on the badge, and add a visible "Link selected" action next to the list. *(B1, B2)*
7. **Remove the Type step** (or default it): pre-select based on season/episode heuristics and let the user override inline. *(C1, C2)*
8. **Add a live destination preview** under the name/season fields. *(A2, D2)*
9. **Derive duplicate/target detection from the typed name**, not from a clicked selection; show "will add to existing show — Season N already has M episodes" and what will be skipped. *(D3, D7, E2, E3)*
10. **Show the file list in Confirm**, with skipped files explained (identical hardlink vs name collision). *(E1, E2)*
11. **Add Undo to the Done screen.** *(H1)*
12. **Bulk mode: add "apply these details to all remaining"** and a queue review screen. *(I1, I2)*

### P2 — Polish, resilience, accessibility

13. Persist wizard draft in Pinia/sessionStorage; encode step in the URL. *(J1)*
14. Keep step labels on mobile; add `aria-current`. *(J2, L3)*
15. Focus management + live region on step change. *(J3, L5)*
16. Proper semantics for the custom checkbox and icon-only buttons. *(L1, L2)*
17. Inline error states with Retry for downloads and preview. *(B6, K3)*
18. Add a cancel/leave affordance to Progress, or an explicit "safe to leave" note. *(G1)*
19. Treat 0 as Specials (or disallow); prevent empty season from silently becoming 0. *(D5, D6)*
20. Add newest-first sort and a "hidden N linked" count to Step 1. *(B7, B8)*
21. Fix `HistoryView` heading to match the design system. *(M1)*
22. Reassure about hardlinks/no extra disk use and the post-link Shoko scan. *(A3, A4)*

---

## 5. Suggested phasing

| Phase | Goal | Items | Rough size |
|-------|------|-------|-----------|
| 1 | Stop silent surprises | D9, F1, K2, K1 | Small backend + small frontend |
| 2 | Make the common path obvious | B1, C1/C2, D2, D3, E1/E2/E3 | Medium, mostly wizard |
| 3 | Recovery & bulk ergonomics | H1, I1, I2, G1 | Medium |
| 4 | State, a11y, polish | J1–J5, L1–L6, P2 list | Medium |

Phases 1 and 2 deliver most of the perceived improvement; phases 3–4 are quality work.

---

## 6. Appendix — severity rubric

- **High:** causes wrong results, data loss/escape, or blocks the flow; users cannot tell something went wrong.
- **Medium:** causes confusion, extra work, or missed information on a common path.
- **Low:** polish, consistency, or edge cases.

## 7. Appendix — full cross-screen audit

These findings cover the screens outside the link wizard. All were verified by reading the files. The RSS `SelectItem` crash was independently confirmed against reka-ui's source.

### DashboardView.vue
- [high] (43-48) `catch {}` swallows the Shoko dashboard error with no message, retry, or "Shoko unavailable" notice — a server error and "not configured" are indistinguishable.
- [medium] (37, 294-328) `library.fetchStats()` is fire-and-forget while `loading` tracks only the Shoko call, so the fallback can paint `0` for every stat before stats arrive.
- [medium] (297 vs 125) fallback labels the first stat "Shows" while the Shoko branch says "Series" — terminology flips by backend availability.
- [medium] (253-270) Airing-calendar rows are inert `<div>`s — unlike Continue Watching (175) and Recently Added (215) they don't navigate, so the block is a dead end.
- [medium] (259-264) calendar poster `<img>` has no `alt` (the other grids at 185/225 do) and no fallback icon.
- [medium] (278-289 vs 329-343) `glass` "Quick Actions" is rendered two different ways (headerless Card with `pt-6` vs `CardTitle`).
- [medium] (139) "Episodes" is populated from `stats.FileCount` while LibraryView (318) and SeriesDetailView (141) use Shoko episode counts — same label, different metric.
- [medium] (91-117) skeleton hardcodes 4 stat cards + 2×4 posters; layout jumps for different response shapes.
- [medium] No error/retry UI anywhere (Retry exists only on LibraryView 223).
- [low] (78-80) `truncate()` is dead code. [low] (6, 24) unused imports `seriesPosterUrl`, `Loader2`.
- [low] (159-161) "Missing" card uses `MissingEpisodesCollecting` with the help text "episodes to collect" — jargon with no link to the affected series.
- [low] (126, 136, 146, 156, 309, 322) decorative `.gradient-icon` icons are not `aria-hidden`.

### LibraryView.vue
- [high] (89-90) `library.fetchShows()` / `fetchMovies()` are called un-awaited and without `.catch`; the store rethrows (`stores/library.ts:18-30`) → unhandled rejections.
- [high] (146-147) `Promise.all(...).finally(...)` has no `.catch`, and (84-86) the Shoko fetch error is swallowed — any backend failure renders "No shows yet / No movies yet" (492, 536) instead of an error.
- [high] (113-120 with 363) search filters only the ≤50 series loaded client-side, and Load More is hidden while `searchQuery` is set, so a title on page 2+ is unreachable and looks nonexistent.
- [high] (292-296) series cards are `<div @click>` — no `role="link"`, `tabindex`, or keydown; the whole poster grid is keyboard-unreachable.
- [medium] (334) unlink context menu is `opacity-0 group-hover:opacity-100` — invisible/unusable on touch and when tabbing.
- [medium] (464-473) season badges are click-to-unlink `<span>`s (reka-ui Primitive): not focusable, no role, no keyboard handler, only a `title`.
- [medium] (223-226) Refresh sets `loading` but the button is never disabled and shows no spinner; the grid is replaced by skeletons mid-interaction.
- [medium] (232-239) clear-search icon button lacks `aria-label` (same in HistoryView 222-228, RSSView 436-442).
- [medium] (258 vs 434) duplicate Tabs blocks use "Series (n)" vs "Shows (n)" while binding the same `library:tab` key.
- [medium] (417-425 vs 334) movie unlink is an always-visible trash button; series unlink is a hover-only dropdown — two destructive affordances for one operation.
- [medium] (200-205) when `linked === 0 && skipped === 0` unlink succeeds with no toast at all.
- [low] (63, 165-168) movie posters resolve only via `shokoFolderMap`; a folder-name mismatch silently loses poster and unlink menu.
- [low] (232) clear button at `top-2.5` vs search icon `top-1/2` — inconsistent alignment, small hit area.
- [low] (134-148) `refresh()` doesn't reset `searchQuery`/`unlinkPreview`, and is invoked from `executeUnlink` (207), so an unlink reloads the whole grid.

### SeriesDetailView.vue
- [high] (50-51) empty `catch (err: any) {}` — 404, 500, Shoko down and bad ID all degrade to the same "Series not found" panel (217-220); no detail, no retry.
- [medium] (38, 53-54, 166-168) `episodesLoading` spinner branch is unreachable dead code.
- [medium] (200-203) Watched column is an icon-only `Eye`/`EyeOff` differentiated by color/opacity, no text or `aria-label`.
- [medium] (86-89) "Back to Library" pushes `/library`, discarding persisted tab/search/scroll position.
- [medium] (169-211) 5-column episode table has no responsive stack or `hidden md:` fallback (contrast LibraryView's dual layouts).
- [medium] No way to unlink/remove the series from its detail page — an action dead end.
- [low] (154-156) synopsis is regex-stripped and `line-clamp-4`d with no "show more".
- [low] (186) episode number falls back to Shoko's internal `IDs.ID` while the column header is "#".
- [low] (69-74 vs 197-198 vs LibraryView 318) local-episode counts are computed differently across screens and can disagree.

### HistoryView.vue
- [medium] (290) `loading` only suppresses the empty state — no spinner/skeleton; a slow load looks like an empty page.
- [medium] (258-313) 7-column table with no mobile fallback; phones get a horizontally scrolling table of timestamps.
- [medium] (288) `Source` is truncated with no `title`, so paths can never be read.
- [medium] (232 vs 279) filter labelled "Shows" while the row badge renders "Series"; the same screen uses both.
- [medium] (73) `getHistory(100)` caps silently with no "showing last 100" note.
- [medium] (71-78) load failure surfaces only as a toast, then the "No link history yet" empty state (292-298) — wrong for a fetch error.
- [low] (142) heading uses `text-3xl font-bold` vs the `font-display tracking-wider uppercase` convention (see M1).
- [low] (144) "Recent link operations" is undefined and the list is capped at 100.
- [low] (308) "Clear filters" doesn't reset `sortOrder`.
- [low] (231-253) filter/sort toggles have no `role="radiogroup"`/`aria-pressed`; active state is visual-only.
- [low] (271-289) no per-row action (undo this entry / jump to series) — only a global "Undo Last".

### RSSView.vue
- [high] (546, 614) **`<SelectItem value="">` — confirmed functional crash.** reka-ui throws `A <SelectItem /> must have a value prop that is not an empty string` during setup (verified at `node_modules/reka-ui/dist/Select/SelectItem.js:89`). Both selects are unconditional in the Create/Edit Rule dialog, so the dialog is expected to throw and fail to render. The Nyaa Filter "All" is also duplicated in DownloadsView 743 with the same pattern.
- [medium] (341-343, 472-474) raw `Loader2` spinners vs skeleton grids elsewhere; no error state, so empty states (345, 476) also show on fetch errors.
- [medium] (345-353, 476-480) inline empty-state markup instead of shared `EmptyState.vue`; matches empty state has no action.
- [medium] (262-273) `pollNow` toasts then hard-codes `setTimeout(loadData, 3000)`; `polling` clears in `finally` before the poll finishes → stale results, button re-enables immediately.
- [medium] (693-707) "Clear Matches" confirm uses a default (non-destructive) action, inconsistent with the delete dialog (685).
- [medium] (233-260) `deleteRule`/`clearMatches` have no in-flight state → double-click fires duplicates.
- [medium] (176-179) validation is toast-only; no inline field errors or required markers.
- [medium] (372-387) four icon-only rule actions rely on `title` only; Power/PowerOff conveys state by icon alone.
- [medium] (355-426) Rules tab has no search/filter (Matches does, 432-469).
- [low] (55) `activeTab` is a plain ref, not `usePersistedRef` like Library/History → resets on reload.
- [low] (418 vs 589-590) rule cards print raw `mediaType` while the form shows "Series"/"Movie".
- [low] (282-290) `statusColor` defaults unknown statuses to "default", rendering as "downloaded".
- [low] (444-453) `v-model="filterRuleId as any"` / `:value="null as any"` type escape hatch; `if (filterRuleId.value)` would also treat id 0 as "all".
- [low] (276-280, 506) `formatDate(undefined)` → literal "Never", also used for `match.matched`.

### SettingsView.vue
- [high] (41-48) settings and API key share one `Promise.all`; if `getAPIKey()` fails, settings are never assigned, `loading` becomes false, and the form renders empty defaults (14-25). Saving (237) can then overwrite real paths/credentials with empty strings.
- [high] (152-161, 174-190, 207-212, 230-231, 294-299) no `<Label>` is associated with its input (no `for`/`id`, unlike RSSView 527-528) — labels don't focus fields and AT hears unlabeled edit boxes.
- [medium] (63-85) "Test Connection" posts nothing from the form and tests the server's *saved* config; after editing, the toast reports on old values with no indication.
- [medium] (100-108) `revokeAPIKey` deletes the key (breaking the userscript) with no confirmation; regenerate (264) likewise silent.
- [medium] (110-113) `copyAPIKey` doesn't await/catch `navigator.clipboard.writeText`, which rejects on non-secure origins — a typical `http://` homelab shows "Copied" while nothing copied.
- [medium] (115-128, 293-300) password change has no confirmation field or strength feedback; silently returns on empty fields (116).
- [medium] (237-240) single global "Save Settings" sits between cards, not sticky, no dirty-state indicator or leave warning.
- [medium] (138-141) `loading` starts false → empty form paints for a frame before the spinner.
- [medium] (191-195, 214-218) Test results are toast-only; no persistent connected/failed status.
- [low] (184, 212, 295, 299) password fields lack `autocomplete` hints; no reveal toggles.
- [low] (134) heading diverges from the display-font convention.

### LoginView.vue
- [medium] (23-26) failure feedback is a transient toast only; no inline error, `aria-live`, or invalid marking.
- [medium] (33 vs index.css 173) `menacing-animated` lacks `position: relative`, so its absolute pseudo-elements anchor to the initial containing block instead of the panel.
- [low] (22) `router.push('/')` ignores the original destination; deep links bounced to login land on the dashboard.
- [low] (46-53) no `autocomplete="current-password"`, no reveal toggle, no lockout/throttle feedback.
- [low] (33-39) only screen with no sidebar/theme toggle.

### EmptyState.vue
- [medium] (23) heading is a `<p>`, not a heading, and no `role="status"`/`aria-live` — empty states aren't announced or heading-navigable.
- [low] (20-22) decorative icon not `aria-hidden`; `animate-float` runs unconditionally.
- [low] (10) `actionVariant` limited to default/outline/secondary.
- [low] (19) fixed `py-12` stacks with table-cell padding when used inside tables.

### FileSafetyWarning.vue
- [medium] (19-21, 48-50) the zero-file case only explains itself when `showZeroNote` is passed; in the Library dialog with `totalFiles === 0` it reads "0 video files will be removed" with a "Remove" button — no clue it's a no-op.
- [medium] (19-45) only counts are shown — no file names, paths, or sizes, so the user cannot verify what is about to be irreversibly deleted.
- [low] (34-37) wording assumes a single "original in downloads"; no per-file breakdown for mixed safe/unsafe.
- [low] (19-20) plural handling is count-only and reads awkwardly in edge cases.

### AppSidebar.vue
- [medium] (48) "Link" vs CommandPalette "Link Wizard" (34) vs Dashboard "Link New Content" (282) — three names, one route.
- [medium] (86-93) the logo is a clickable `<div>` that does not navigate yet looks like a home link; only behavior is a hidden 3-click easter egg, with no keyboard access or accessible name.
- [medium] (70-73, 168-175) Logout has no confirmation and sits directly under the theme toggle.
- [low] (54-58 vs App.vue 28-30) theme state initialized in two places; the desktop sidebar and mobile Sheet each hold their own `isDark`, so the label goes stale across instances.
- [low] (92) decorative `ゴ` glyph with no `aria-hidden`.
- [low] (45-52) no nav grouping and no backend-availability indicator, though most screens silently change behavior on it.
- [low] (112-121) "Search..." is styled like an input but opens only the command palette, not library search.

### App.vue
- [medium] (82-86) mobile Sheet trigger is icon-only with no `aria-label`/`sr-only` text.
- [medium] (61-63) auth-check screen is bare "Loading..." text, inconsistent with other loading states.
- [medium] (66-71) public/unauthenticated branch renders without global chrome.
- [medium] (40-50) two overlapping watchers both redirect to `/login`; auth is enforced in watchers rather than a router guard, so protected content can mount before redirect.
- [low] (96) `p-6` at all breakpoints, no smaller mobile padding.
- [low] (99) `:key="route.path"` forces full remount/refetch on every navigation; no keep-alive.
- [low] (107) one global Toaster is the only app-wide error channel; no persistent banner when the backend is down.

### src/assets/index.css
- [medium] (391-399) `.sticky-filter { position: sticky; top: 0; z-index: 10 }` collides with the mobile header (`App.vue:81` `sticky top-0 z-20`), so History/RSS filter bars stick under/behind the header on mobile.
- [medium] (152-156) global `h1 { text-transform: uppercase; font-family: var(--font-display) }` uppercases every heading regardless of per-view classes, including `SeriesDetailView` names (123); per-view `tracking-wider/uppercase` become partly redundant.
- [medium] No `prefers-reduced-motion` block for `page-*` (239-252), `animate-float` (346-357), `stagger-fade-in` (298-311), `skeleton-shimmer` (316-334) or `menacing-*` (202-234, 404-424).
- [medium] (213-234) `.menacing-animated` never sets `position: relative` (only `.menacing`, 173-175).
- [low] Dead CSS: `.menacing` (173-199), `.tab-fade-*` (362-370), `.count-up` (339-341), `.glow-primary` (291-293).
- [low] (260-430) `oklch(from ...)` relative colors are silently dropped where unsupported (transparent cards, no shimmer).
- [low] (143-146) app-wide `outline-ring/50` with no local `:focus-visible` styling.

### src/lib/utils.ts
- [medium] (9-14) `formatSize` has no TB tier: ≥ 1 TiB prints as e.g. "2048.00 GB" (used for the library total on Dashboard 325 and History 287).
- [low] (9-14) no guard for negative/NaN/undefined → "NaN B".
- [low] (17-19) `shokoImageUrl` doesn't `encodeURIComponent` its segments, unlike the API layer.
- [low] (22-26) `seriesPosterUrl` falls back to `Posters[0]` with no validation.

### Cross-cutting themes
1. **Error handling is the weakest area.** Shoko/file failures are swallowed in DashboardView (43-45), LibraryView (84-86), SeriesDetailView (50-51) and unhandled in LibraryView's store calls; RSSView/SettingsView rely on transient toasts. The UI then renders an *empty* state ("No shows yet", "No link history yet", "Series not found"), misrepresenting an infrastructure failure as user data. Only LibraryView has a manual Refresh; no screen has retry inside an error panel.
2. **Loading states are inconsistent:** skeletons in Dashboard/Library, raw spinners in RSS/Settings, a bare "Loading..." in App.vue, and *no* loading state in HistoryView or SeriesDetailView's episodes card.
3. **Terminology drifts** between "Series" and "Shows" (Dashboard 125/297, Library 263/439, History 232/279, RSS 418/589) and between "Link"/"Link Wizard"/"Link New Content" for one route.
4. **Mobile is only partially handled.** Table screens (History 258, RSS 483, SeriesDetail 169, Library filesystem fallback 450) have no stacked fallback; `.sticky-filter` fights the sticky header.
5. **Keyboard/screen-reader support is thin.** Zero `aria-label` occurrences across the audited views/layout; icon-only buttons rely on `title` at best; clickable `div`/`span` (Library cards 292, season badges 464, sidebar logo 87) are mouse-only; Settings labels are unassociated.
6. **Destructive actions are inconsistently guarded:** strong AlertDialog + FileSafetyWarning for unlink/undo, but no confirmation for API-key revoke or password change, and no in-flight disabling for RSS delete/clear.
7. **Heading/typography and card composition are duplicated** per view (three h1 recipes; "Quick Actions" twice in one file; hand-rolled empty states in RSS vs shared `EmptyState`).
8. **Confirmed dead code:** Dashboard unused imports and `truncate()`; SeriesDetailView unreachable spinner; unused CSS above; stray whitespace in HistoryView 134-135.
9. **One confirmed functional blocker:** RSSView's `SelectItem value=""` (546, 614) throws in reka-ui's `SelectItem` setup, so the Create/Edit Rule dialog should fail to render. Fix first.