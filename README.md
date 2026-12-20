# link-anime

A web app for hardlinking anime from a download directory into a Jellyfin-style media library. Replaces a 2800-line bash script with a proper UI.

Built with Go + Vue 3, Dockerized, designed for a single-user homelab setup. Integrates with qBittorrent, Shoko Server, and Nyaa RSS for a complete anime download-to-library workflow.

> This project was written almost entirely by AI (Claude) and is mostly for personal use. Your mileage may vary.

## What it does

- **Hardlinks** anime files from a downloads directory into organized show/season folders (same filesystem, no extra disk usage)
- **Dashboard** shows pending links, active downloads, service status and recent activity
- **Downloads** groups loose episodes by title and shows which releases are partially linked
- **Link wizard** suggests existing folders, previews a batch of downloads and lets you correct each destination
- **Library** lets you browse posters or a list, search alternate titles, compare season coverage and inspect the files behind an episode
- **Release quality** compares alternate versions, saves your preferences and suggests upgrades for manual review
- **Release discovery** ranks Nyaa results using your preferences, SeaDex picks and TRaSH group tiers, with checks for existing copies
- **Smart season** finds individual releases for missing episodes, lets you change picks and sends your selection to qBittorrent in one go
- **Hardlink safety** — warns before removing files that are the last remaining copy (nlink=1)
- **History** groups links by batch and lets you undo a whole batch or individual files
- **Repair center** compares local hardlinks and Shoko matches, previews individual repairs and lets you undo local changes
- **Missing episodes** separates aired episodes from upcoming and undated ones, with transfer progress and editable Nyaa searches
- **qBittorrent integration** shows live progress, pause and resume controls, stalled downloads and errors
- **RSS Watch** previews ranked releases and supports approval before downloading, automatic linking and retries
- **Shoko review** tracks imports, checks file recognition and lets you correct single-episode assignments
- **Activity** combines a review inbox with a timeline of downloads, RSS decisions, links and Shoko jobs
- **Tasks** tracks scans, Shoko syncs, backups and checks even when you close the browser
- **System health** checks integrations, storage, RSS and recovery status and offers a diagnostic report
- **Backups** saves verified SQLite copies, exports portable preferences and lets you preview, restore and roll back from a phone
- **Notifications** — Discord webhooks, ntfy, or generic webhook on link/download events
- **Download monitor** — polls qBit every 5s, broadcasts live progress via WebSocket, notifies on completion
- **Dark mode** with a Steel Ball Run (JoJo) inspired theme

## Linking and correcting files

1. In **Link**, open one download or select several to review together.
2. Check each folder, media type and season. Choose an existing folder or type a new name. For a season pack, you can redirect each season separately. **Use filename** resets one row to the values parsed from the download.
3. Optionally select **Remember** to suggest your choice for future releases with the same parsed title, original season and release type. **Saved destinations → Forget** removes a suggestion without changing existing links.
4. Expand the file counts to inspect the paths. The wizard skips identical hardlinks and blocks conflicting destinations. Confirm the batch when the preview looks right.

To correct a completed link, expand its batch in **History**, check the files and choose **Undo selected**. You can also choose **Undo batch** and review the selection before removal. Undo checks that the original download and library file are still hardlinked. It keeps files it cannot verify. Earlier history entries remain separate.

After undoing a whole batch, choose **Review again** to reopen its downloads in the wizard. For a partial undo, select the affected download in **Link**. Turn on linked downloads if the source is hidden.

### Repair center

Open **Repair center** from the sidebar, Library or History. **Scan again** checks the current owner of each recorded path, looks for matching hardlinks on disk and checks Shoko separately. The scan is read-only. Local checks work without Shoko.

- **Reconnect source** updates the saved download path only when the replacement and library video are the same physical file. A similar name or size is insufficient.
- **Restore link** recreates a missing library link from its recorded download. Check the source carefully when an older record has no saved file identity. If the file already exists elsewhere in the library, inspect that path first.
- **Archive record** retires a missing library path without deleting any files. Check that the library and download mounts are online first.
- **Move link** changes the folder or season of one verified hardlink. Use **All links** to correct a file even if the scan did not flag it. History retains the original batch details.
- **Untracked** lists videos without active history, including intentional imports. **Review match** opens the separate Shoko editor. Duplicate episode warnings can represent alternate releases.

Choose **Preview changes** and verify both paths before confirming. The app rechecks the files and refuses occupied destinations. **Undo** lets you review the most recent local repair for each file and step back in order while the paths are still safe. Local repairs leave Shoko alone. After moving or restoring a link, use **Shoko import** to queue a scan when ready.

## Browsing the Library

Use the menu on a poster or list row to open episodes, inspect files, manage a folder or search Nyaa. Filter by **Incomplete** for titles with missing episodes, **Needs review** for file issues or **Unidentified files** for files without a verified episode. Local folders remain available if Shoko is offline.

Open a title to see its alternate names, dates, studios, genres, rating and related titles when the metadata is available. Related titles open in the Library when Shoko has the series, or on AniDB otherwise. If the Shoko API runs behind a Docker gateway, set **Settings → Shoko Server → Shoko browser URL** to the address you open in a browser. This optional setting only affects outbound links.

- Choose **Grid** or **Titles** and select an episode to see its status, files, download paths and hardlink checks. Regular episodes, specials and credits have separate totals. An unambiguous TMDB placement supplies the season number. The episode dialog also shows the original AniDB number. Ambiguous placements keep the AniDB number.
- **Files and matches** lists files linked to the series or its local folders. **Review link** opens that file in the Repair center. Files outside link-anime history have no recorded download to check. Several files for one episode can be intentional alternate releases.
- **Identify file** or **Review match** opens the current Shoko assignment. Search for a series, choose an episode or special, then review and confirm the proposed assignment. **Rescan file** also requires confirmation. These operations affect Shoko and all locations of the Shoko file. Only a verified file reference can be edited. Use Shoko's own editor to replace a multi-episode mapping.

**Manage folder** checks the live files before unlinking. If a folder
contains the last copy of a video, **Remove safe only** keeps that copy.
The app checks your selection again after the safety backup. Review it
again if the files, hardlink counts or storage changed. API clients that
request last-copy deletion must send the `revision` from the current
`GET /api/link/unlink/preview` with `DELETE /api/link/unlink`.

## Comparing releases and finding upgrades

Open **Release quality** in the sidebar or from a Library title. **All** groups verified Shoko files by series and episode. Multiple locations for one Shoko file count as one version. **Details** shows resolution, codec, bit depth, group, source, audio languages, subtitles, bitrate and size. An asterisk marks a filename or release title estimate. Unknown fields alone never trigger upgrade suggestions.

1. **Global preferences** starts with a 1080p minimum and accepts any group, codec, source or language. Choose **Any resolution** to disable the minimum. List preferred groups in order, choose any acceptable codecs and sources, and enter every required audio language. The dual audio setting requires at least two languages.
2. Select an anime and edit its preferences to save a separate profile. **Use global preferences** removes that override. Changing profiles leaves RSS rules, downloads and library files untouched.
3. **Duplicates → Compare** shows two versions side by side. Pick A or B, or keep all versions. A saved choice clears the duplicate reminder for that set of releases. Clear the choice to review it again. A new version also reopens the review.
4. **Upgrades** explains why every known version of an episode falls short. **Find upgrade** opens an editable search. Compare the result against your current copy and verify the episode and any batch contents. Only **Confirm download** submits a search result to qBittorrent. Use **Link** to review its destination separately after completion.

Choosing a preferred version keeps all files. **Review unlink** is a separate, optional action for two tracked hardlinks, each assigned to one episode at a single location. Check the paths before confirming. The app verifies the saved choice, Shoko assignments and both links again. It removes only the selected library link and keeps both downloads. Shoko may still list the old path until its next scan. Use **Link** to add the download back.

### Searching and ranking releases

Start with **Library → Find releases**, **Missing episodes → Find episode**, **Release quality → Find upgrade** or **Downloads → Nyaa**. A search opened from an episode keeps the selected Shoko episode as you edit the query. Use the suggested searches to try the series title or an alternate episode number. Clear the selection in Downloads to start a different search.

For a Shoko title like `Oshi no Ko (2026)`, link-anime tries the exact title first. If it finds nothing and Shoko’s episode placements confirm season 3, it tries `Oshi no Ko S03` once with the same upload filter. You can also try **3rd Season**, **Season 3** or **Title only**. Episode searches and Smart season use the mapped episode code, such as `Oshi no Ko S03E01`. The library name, preferences and Shoko IDs stay the same.

If the placements are missing or disagree, use **Search season** on the empty results screen or edit the query. A year or a typed season number alone cannot verify which Shoko episode to download. Check uncertain matches in **Review**.

1. Check the series and profile above the results. An exact series match can use its saved preferences. If several Shoko entries share a title, choose the correct one to rerank the existing results without repeating the search. A search with no catalog match uses global preferences. When the supplied season and absolute episode numbers differ, link-anime checks each against the corresponding Shoko data and never guesses a season offset.
2. **Best match** requires a matching title and episode or series, reported seeders, satisfied preferences and no unresolved duplicate or identity warnings. For an existing verified episode it also requires a known improvement. If multiple results qualify, your ordered groups come first, followed by SeaDex Best and Alternative, source-specific group tiers, seeders and original Nyaa order. The winning row explains the deciding factor. You can also sort by seeders or Nyaa order.
3. Use the filter button to narrow results by group, quality text, packs, SeaDex picks or releases that need review. The Nyaa upload filter takes effect on the next search. Results with unknown groups remain available.
4. **Review** or **Compare** shows measured and estimated details, missing information and any trade-offs. Use **View on Nyaa** to check the file list when available. Confirming a pack submits the entire torrent. Search leaves current files, links, preferred versions and RSS settings in place.

An exact torrent hash already in qBittorrent blocks another submission across categories. A pending RSS match opens its approval dialog. Similar episode names, local downloads awaiting a link and uncertain Shoko copies produce warnings you can review manually. If qBittorrent is offline you can browse and compare while the download button is disabled.

### Downloading individual episodes together

Open **Downloads → Nyaa** and search for the show. For a season without a batch, choose **Smart season**. You can also open it directly from a show in **Missing episodes**.

1. Choose the season. The grid uses Shoko's visible regular episodes and marks owned, active, pending and upcoming episodes separately. With no catalog match, enter a range yourself and check your library first. Season 0 in the range form means absolute numbering.
2. Let the picker look for gaps or press **Stop** to use the current results. Nyaa receives extra searches for the missing episodes, using the upload filter from the original search. The picker tries verified alternative numbers where available, spaces requests out and pauses after 24 lookups. **Continue search** runs another pass. Changing the search stops the current pass.
3. **Best per episode** respects your preferences, exact SeaDex picks and TRaSH tiers. Between equivalent releases it favors groups covering more of the season, then compares their seed counts. Choose a group to keep the selection consistent. If that leaves a gap, you can allow a different group just for that episode.
4. Tap a number to include or exclude it. Tap a warning to check an uncertain match individually. **View or change releases** shows the exact choices. Check the estimated total and press **Queue** once to submit the selected episodes. Long seasons are split into pages of up to 100 episodes.

Two shortcuts work directly in search results.

- **+ Download** sends an eligible single episode immediately and keeps you on the list. Packs, upgrades, unverified numbers, missed preferences and possible duplicates still use **Review** or **Compare**.
- **Select** lets you tick releases individually. **Select range** replaces the selection with one eligible release per episode from the filtered results. Choosing another version of an episode replaces its previous pick. Sorting and filtering preserve selections. **Download** opens one confirmation with the exact releases and combined size, including picks hidden by filters. Unknown sizes are listed separately.

After the server accepts your selection you can leave the page or lock your phone. The server checks Shoko again for matched series, checks RSS approvals and checks qBittorrent before adding each torrent. Open **Downloads → Queue** for submission results, or **Torrents** for transfer progress. **Retry failed** rechecks only confirmed failures. If qBittorrent lost the connection before confirming an add, check Torrents yourself before trying again.

The queue keeps the last 50 submissions in memory. Restarting link-anime clears the queue and stops any outstanding submissions. It never replays them on startup. Completed decisions remain in Activity. Existing files, links, watch rules and quality preferences stay unchanged.

### Release guides

Open **Release guides** in Release quality or Nyaa. Select a series to see available picks and use **Browse group tiers** to look up groups by source. Each source shows its own update time and availability.

- [SeaDex](https://seadex.moe/about/) provides title-specific release choices. A **SeaDex Best** or **SeaDex Alternative** badge on a result requires an exact public Nyaa torrent hash. A group name alone cannot identify a release. Check the listed tags and episode coverage, particularly for packs, incomplete entries and releases that need assembly.
- [Fribb anime-lists](https://github.com/Fribb/anime-lists) maps Shoko's AniDB ID to SeaDex's AniList ID locally. Conflicting mappings are skipped. Some titles have no public entry. An exact, unique torrent match can still show its SeaDex source.
- [TRaSH Guides](https://trash-guides.info/Sonarr/sonarr-setup-quality-profiles-anime/) supplies the group names in eight disc tiers and six web tiers. Tier 1 is highest within each source. The app matches literal names and a known source, using the BD list for Blu-ray and DVD and the WEB list for web releases. It does not execute remote matching expressions.
- [The Wiki's quality guide](https://thewiki.moe/guides/quality/) offers additional context for airing releases and subtitle choices.

The server reads public metadata in bulk from `seadex.moe` and `raw.githubusercontent.com`. It checks for missing or day-old data at startup and hourly. **Refresh guides** requests an early update. A failed provider keeps its last successful copy in `guides-v1-*.json` in the data directory. These files are disposable caches outside the SQLite backup. A new installation can search while the first update runs.

Your library, chosen groups and torrent hashes stay out of requests to these guide providers. Nyaa receives your search query when you search. The configured qBittorrent server receives candidate hashes for duplicate checks. External links open in your browser. Guide refreshes never submit downloads or modify RSS rules. To test the three public data sources during development, run `LA_TEST_PUBLIC_GUIDES=1 go test -count=1 -run TestLiveSources ./internal/rankings`.

## Finding and tracking episodes

Open **Missing episodes** to see regular episodes without a local file in Shoko. The Missing tab requires a full air date on or before today. Future dates appear under Upcoming. Missing or incomplete dates appear under Undated. **Downloading** groups likely qBittorrent matches by title and episode number, with separate progress, paused, stalled and completed labels. A match is a hint. Check Downloads if a release has an unusual name. **Unidentified** lists files to check before getting another copy, including files with no known series.

**Find episode** opens the same ranked search with the episode selected. Review the results before choosing **Confirm download**. Use the torrent menu in Downloads to pause or resume a transfer.

### RSS Watch

New rules created in the app require approval by default. Existing rules keep their automatic download setting. Enter accepted groups and resolutions as comma-separated lists in order of preference. For example, `1080p, 720p` prefers 1080p and accepts 720p. Leaving a list empty accepts any value. Group priority comes first, then quality, then seeders.

Use **Test Query** to preview decisions without submitting a torrent. **Poll Now** runs enabled rules and can start downloads. Review or dismiss pending releases under **Matches**. Releases without a clear episode number require review and manual linking. Approving a download and enabling automatic linking are separate choices.

An unavailable or unexpectedly replaced library root stops the duplicate check. A new season folder under a healthy root is allowed. RSS checks storage again before submission, including approvals and retries. When configured, qBittorrent must respond to the transfer check. Ambiguous episode numbers, previews and multi-episode releases go to review. Check **System health** if a feed cannot verify storage or downloads.

The app follows the configured qBittorrent category and tracks a release by torrent hash, using a submission tag when the feed provides no hash. It checks unfinished transfers after restart. A successful submission is marked queued until qBittorrent reports progress. Earlier submissions without reliable IDs remain available for manual review and are never replayed on upgrade.

### Activity and Shoko review

Open **Review inbox** on the Dashboard or choose **Activity → Inbox** for pending RSS approvals, ambiguous matches, local videos awaiting links and possible quality upgrades. Open a row to review the next action. **Snooze** hides a reminder for 24 hours. **Dismiss** hides it until restored under **Hidden** or until the underlying evidence changes. Both actions leave RSS decisions, files and transfers unchanged. Use **RSS Watch → Matches** to decline a release.

Use **Activity → Timeline** for alerts and retries. Dismissing an alert leaves the underlying match or transfer unchanged. Use **Activity → Shoko review** to check import progress and episode matches. An idle job alone does not establish that a file was recognized.

Shoko review compares active History entries by relative path and size, then checks the linked episode IDs against Shoko's series and local episodes. The app checks recent links again while identification is pending. A timeout or failed lookup appears in Activity. Use **Refresh** after long imports.

A **Check season** hint compares an explicit `S02E01` filename with its library folder. AniDB can number episodes continuously across seasons, so its episode number is shown for comparison only. A verified season match or an unambiguous placement in that season clears the filename hint. Other warnings remain visible. Review the file, current assignment and affected locations before confirming a rescan or correction. These actions change Shoko and may require admin permissions. Use Shoko's editor for multi-episode assignments. History undo only removes library links.

## Tasks and system health

Open **Tasks → Start task** to start a scan, sync metadata, back up the
database or check its integrity. Work runs on the server. You can leave
the page or close the browser and return to check progress. On a phone,
tap the active task count in the header to reopen the queue.

- **Scan for changes** checks the shows, movies and downloads folders and
  reuses unchanged entries. The app checks at startup, after downloads or
  link changes, and every five minutes. It also rereads files every six
  hours to catch in-place edits and hardlink count changes.
- **Force full rescan** reads every file again. If System health reports
  a changed mount, verify that the expected host storage is mounted first.
  A missing directory or an empty replacement for a populated volume
  keeps the previous index available for read-only browsing.
- **Sync Shoko metadata** reads the catalog, releases and local episodes.
  It never starts an import or changes episode assignments.
- Queued work can be cancelled. Once running, only scans and Shoko syncs
  support cancellation. Completed steps stay in place. After a server
  restart, interrupted jobs appear as failed. Check the result before
  retrying, especially if a backup was in progress.

The index files (`index-shows.json`, `index-movies.json` and
`index-downloads.json`) and up to 60 finished tasks (`tasks.json`)
stay in `LA_DATA_DIR`. Repeated automatic tasks with the same result
share one history entry. These files are separate from SQLite backups.
The indexes contain local paths, so keep the data directory private.

**System health → Check now** shows server uptime and version, Shoko and
qBittorrent response times, SQLite health, free space, RSS status and
backup availability. A storage warning appears below 5% free space.
**Download diagnostics** saves a JSON report with check results, capacities
and timestamps. It excludes credentials, URLs, paths, titles and logs.
Both screens require a signed-in browser session.

After a disconnect, Downloads shows a snapshot until fresh torrent progress
arrives. Returning to the app refreshes the current status. If a change
times out, check the result before submitting it again. The app only
retries transient reads automatically.

## Backups and recovery

Open **Backups** from the sidebar or Settings. Choose **Back up now** for a
verified SQLite snapshot. The list shows the time, reason, size and image
version. Use the download icon to save a ZIP elsewhere. **Check database**
checks the running database and **More actions → Verify backup** checks an
archive. Backup access requires a signed-in browser session.

**Keep full ZIPs private.** They include the app database with any saved
credentials and paths, unencrypted. They exclude media files, the Compose
environment, qBittorrent's state and Shoko's own database. Keep those backed
up separately. A checksum detects corruption. Only restore trusted files.

### Schedule and storage

- The default is daily at 03:00 in the server time zone (`Europe/Sofia` in
  Compose). **Edit schedule** also supports weekly, selected weekdays or off.
  One missed run catches up on startup. A failed scheduled write retries
  after an hour. Check **Activity** and the configured notification channel.
- Keep the latest seven scheduled copies, one copy from each of four older
  weeks and twelve safety copies by default. Change these limits in the
  schedule. Each category is cleaned up after its next successful backup.
  Manual, migration and rollback copies stay until explicitly deleted.
- Safety copies stay on even with scheduling off. Batch linking, undo, folder
  and alternate unlinking, local repairs, RSS rule deletion and clearing
  matches stop if a safety copy cannot be made. An existing database also
  gets a verified copy before a schema upgrade. The first upgrade from
  an unversioned installation labels this copy `pre-4.6`.
- ZIPs default to `/app/data/backups` inside the existing persistent data
  mount. With the production Compose file this is
  `/opt/stacks/link-anime/data/backups` on the host. This shares a disk with
  the database. Keep a second copy off the host, or mount separate storage
  at a private path such as `/backups` and set `LA_BACKUP_DIR=/backups`.
  Make the mount writable by the configured PUID and PGID before upgrading.
  Keep the original ZIP filenames for the server list.
- Leave space for a temporary SQLite copy and the compressed archive.
  Snapshots are limited to 512 MiB of SQLite data. Uploads also need
  temporary space for the ZIP and extracted database. Check your reverse
  proxy's upload limit before relying on recovery from a phone.

### Restore or transfer preferences

1. Select **Review restore** on a saved copy or **Restore from file** for a
   downloaded ZIP or settings JSON. The app checks compatibility, shows
   record counts and highlights changed paths. Refresh the preview if it
   expires after ten minutes or the database changes.
2. Confirm only after reviewing the changes. The app first verifies a new
   rollback copy and then applies changes in one database transaction.
   The current login, app API key, schedule and recovery history stay in
   place. A local restore uses the saved service connections in that copy.
   An uploaded ZIP keeps the receiving server's integration credentials,
   endpoints and webhook.
3. Check **Recovery history** for library and Shoko results. Recovery
   leaves files, active transfers and Shoko assignments untouched. Review
   discrepancies in **Repair center**. Use **Review rollback** to return to
   the database state before an import or restore.
4. Review paths, RSS rules and matches, then choose **Resume RSS** when
   ready. Automatic downloads and automatic linking stay paused across
   restarts until you resume them.

**Export settings** creates a portable JSON file up to 16 MiB. It includes
library and download paths, the torrent category, the Shoko browser URL,
RSS rules, Shoko folder matches, saved linking destinations, quality
profiles and preferred releases. It omits passwords, API keys, connection
credentials, webhooks, history and RSS matches. Paths and server identifiers
can still reveal private details. Import merges matching preferences and
keeps unrelated records. Series preferences and folder matches remain tied
to their original Shoko server address.

If the app cannot start, stop it and preserve the original data directory
and ZIPs. Start a compatible image with a **new, empty** persistent data
directory, the same media paths and your stack environment. Sign in, upload
the ZIP, then verify connections and recovery results before enabling RSS.
Keep the old directory until you have verified the recovery. The image tag
shown on each versioned backup helps identify the corresponding Dockhand
image. Choose a version with the Backups page to restore a `pre-4.6` ZIP.

## Stack

| Layer | Tech |
|-------|------|
| Backend | Go, chi router, gorilla/websocket, modernc.org/sqlite |
| Frontend | Vue 3, Vite, Tailwind CSS v4, shadcn-vue, Pinia, Vue Router |
| Auth | Single-user password with bcrypt + session cookies |
| Real-time | WebSocket for live torrent progress and link updates |
| Database | SQLite (settings, history, linked files, RSS rules) |
| Deploy | Docker multi-stage build (bun + go + alpine) |

## Setup

### Prerequisites

- Docker and Docker Compose
- A storage volume where both your downloads and media library live (for hardlinks to work, they must be on the same filesystem)

### Quick start

```bash
git clone https://github.com/Sayykii/link-anime.git
cd link-anime
cp .env.example .env
# Edit .env with your settings
docker compose up -d --build
```

The app will be available at `http://localhost:8787`.

### Private registry and Dockhand

Use `compose.yaml` for local builds. For a server pulling prebuilt images, use
`compose.prod.yaml` as a standalone stack. Publishing and deployment are separate.

On the build machine, replace `registry.example.net` with the registry hostname
and optional port. The Git setting is local to this checkout. You can also set
`LINK_ANIME_REGISTRY` in the shell to override it.

```bash
docker login registry.example.net
git config --local link-anime.registry registry.example.net
./publish.sh --push-version
```

The script builds the committed `HEAD` for the local Docker platform. It starts
the image without network access using temporary storage, then checks the HTTP
endpoint and SQLite database. Run `./publish.sh` alone for a local test.
`--push-version` publishes just the printed commit tag. `--push` publishes that
tag and then updates `latest`. Neither command connects to the server over SSH.

#### First deployment in [Dockhand](https://dockhand.pro/manual/)

1. Select the target Docker environment. Pull `registry.example.net/link-anime:<commit-tag>` from the registry to verify access before changing the stack.
2. Back up the current Compose file, environment settings and application data. Stop the app before a filesystem copy of the SQLite directory. Keep the existing image available for rollback.
3. Use the existing `link-anime` project. If it is external, adopt it first when Dockhand can access its files. Avoid running two stacks against the same database. Verify the host paths, GPU device and group ID in `compose.prod.yaml` against your server.
4. For a Git stack, select a branch containing `compose.prod.yaml` and set **Compose file path** to `compose.prod.yaml`. Leave **Build images on deploy** off. Review webhook and scheduled sync settings before the switch to avoid an unexpected rollout.
5. Preserve the existing stack variables, including `LA_PASSWORD`. Set `LINK_ANIME_REGISTRY` to the registry hostname and `LINK_ANIME_TAG` to the image tag from the pull test. A version-only push leaves `latest` untouched. Mark credentials as Dockhand secrets and keep registry authentication in Dockhand's registry settings.
6. When ready, redeploy with **Re-pull images** enabled for a Git stack or **Pull images** for a local stack. Verify the container becomes healthy, then check login, existing History entries, Shoko and qBittorrent. The health check only tests the local web endpoint.

For later updates, choose another published commit tag or set `LINK_ANIME_TAG=latest`
and use **Pull images** after `./publish.sh --push`. To roll back, select the
previous commit tag and redeploy. Restore the matching data backup with the app
stopped if a database change requires it. After switching, use Dockhand for this
stack. The older `deploy.sh` runs the source-build Compose file.

### Configuration

Copy `.env.example` to `.env` and edit:

```env
# Container user/group IDs (match your media permissions)
PUID=977
PGID=988
TZ=Europe/Sofia

# App password
LA_PASSWORD=changeme

# Backup storage inside a persistent mount
LA_BACKUP_DIR=/app/data/backups

# Paths inside the container (relative to the /data volume mount)
LA_DOWNLOAD_DIR=/data/downloads/complete/anime
LA_MEDIA_DIR=/data/media/anime
LA_MOVIES_DIR=/data/media/anime-movies

# qBittorrent (optional)
LA_QBIT_URL=http://host.docker.internal:8080
LA_QBIT_USER=admin
LA_QBIT_PASS=yourpassword
LA_QBIT_CATEGORY=anime

# Shoko Server (optional)
LA_SHOKO_URL=http://host.docker.internal:8111
LA_SHOKO_APIKEY=your-api-key

# Notifications (optional)
LA_NOTIFY_URL=https://discord.com/api/webhooks/...
```

The volume mount in `compose.yaml` maps `/mnt/storage:/data` — adjust this to match your storage path. The key requirement is that downloads and media directories are on the **same filesystem** so hardlinks work.

If qBittorrent or Shoko Server run in separate Docker containers on the same host, use `host.docker.internal` to reach them (already configured via `extra_hosts` in compose).

### Shoko and local folders

The integration targets Shoko Server 6.0.1 and API v3. In **Settings**, use **Test Connection** to check the entered URL, version and permissions before saving. Automatic imports require a Shoko admin API key. Testing the connection does not run an import.

Library shows local titles while Shoko loads. Returning to a series or
the library reuses recent results. Open a local episode or **Files and
matches** to inspect releases. The server shares Shoko catalog, episode
and file reads for two minutes and expires them after imports or
corrections. **Refresh series** reloads the selected title. Use the
Library refresh button to check the whole catalog. If Shoko is offline,
a warning identifies saved details that may be out of date. File changes
require fresh verification.

Use **Manage folder** on a title or open an unmatched folder directly. Expand a season and select **Match season** to choose a different Shoko series for a sequel or specials. A saved season choice takes precedence over the parent folder. **Leave unmatched** prevents automatic matching. **Restore automatic match** removes a saved choice and falls back to the parent or file evidence. These choices are stored in link-anime for that server and local path. They leave the files and Shoko metadata untouched.

For a folder download, the wizard links videos directly inside recognized season directories, or directly in the download folder if it has no season directories. It excludes nested extras from the pending count. Existing season directories such as `S01` and `Season 01` are reused. Season zero also recognizes an existing `Specials` folder. Existing duplicates are left in place.

### Settings

Most settings can also be configured from the Settings page in the UI after first login. Settings saved in the UI are stored in SQLite and override environment variables.

## License

MIT
