package api

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"link-anime/internal/auth"
	"link-anime/internal/config"
	"link-anime/internal/notify"
	"link-anime/internal/qbit"
	"link-anime/internal/rankings"
	"link-anime/internal/recovery"
	"link-anime/internal/rss"
	"link-anime/internal/scanner"
	"link-anime/internal/shoko"
	"link-anime/internal/tasks"
	"link-anime/internal/ws"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Server holds all dependencies for the API handlers.
type Server struct {
	Config         *config.Config
	Hub            *ws.Hub
	Qbit           atomic.Pointer[qbit.Client]
	Shoko          atomic.Pointer[shoko.Client]
	Notifier       atomic.Pointer[notify.Notifier]
	Poller         *rss.Poller
	Recovery       *recovery.Manager
	Maintenance    sync.RWMutex
	recoveryChecks sync.WaitGroup
	indexOnce      sync.Once
	index          *scanner.Index
	scanWake       chan struct{}
	Guides         *rankings.Manager
	Tasks          *tasks.Queue
	downloads      downloadQueue
	started        time.Time

	qualityMu        sync.Mutex
	importMu         sync.Mutex
	importTimer      *time.Timer
	verification     *time.Timer
	importGeneration int64
	importCheck      importCheck
}

// NewRouter creates the chi router with all routes and middleware.
func NewRouter(s *Server, staticFS http.FileSystem) chi.Router {
	r := chi.NewRouter()

	// Global middleware
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(5))

	// API routes
	r.Route("/api", func(r chi.Router) {
		// Public routes
		r.Post("/auth/login", s.handleLogin)
		r.Post("/auth/logout", s.handleLogout)
		r.Get("/auth/check", s.handleAuthCheck)

		// Long-lived connections and backup transfers must not block a
		// restore. Recovery handlers take their own locks around DB work.
		r.With(auth.Middleware).Get("/ws", s.handleWS)
		r.With(auth.Middleware).Route("/recovery", s.recoveryRoutes)
		r.With(auth.Middleware).Route("/tasks", s.taskRoutes)

		// Protected routes
		r.Group(func(r chi.Router) {
			r.Use(auth.Middleware)
			r.Use(s.maintenanceGuard)

			r.With(sessionOnly).Get("/system/health", s.handleSystem)
			r.With(sessionOnly).Get("/system/diagnostics", s.handleSystem)
			r.Get("/rss/status", func(w http.ResponseWriter, _ *http.Request) { jsonOK(w, feedHealth()) })

			// Library
			r.Get("/library/shows", s.handleGetShows)
			r.Get("/library/movies", s.handleGetMovies)
			r.Get("/library/stats", s.handleGetStats)
			r.Get("/library/folder", s.handleFolder)

			// Downloads
			r.Get("/downloads", s.handleGetDownloads)
			r.Get("/downloads/parse", s.handleParseRelease)

			// Link operations
			r.Post("/link", s.handleLink)
			r.Post("/link/preview", s.handleLinkPreview)
			r.Post("/link/batch/preview", s.handleBatchPreview)
			r.Post("/link/batch", s.handleBatch)
			r.Get("/link/mappings", s.handleMappings)
			r.Delete("/link/mappings", s.handleForgetMapping)
			r.Get("/link/unlink/preview", s.handleUnlinkPreview)
			r.Delete("/link/unlink", s.handleUnlink)
			r.Get("/link/linked-sources", s.handleLinkedSources)
			r.Get("/link/dirs", s.handleLinkDirs)
			r.Get("/link/undo/preview", s.handleUndoPreview)
			r.Post("/link/undo", s.handleUndo)

			// History
			r.Get("/history", s.handleGetHistory)
			r.Get("/history/batches", s.handleHistoryBatches)
			r.Get("/history/batches/{id}", s.handleBatchFiles)
			r.Post("/history/batches/{id}/undo", s.handleBatchUndo)
			r.Get("/library/inspection", s.handleInspection)
			r.Get("/library/quality/profiles", s.handleQualityProfiles)
			r.Put("/library/quality/profiles/{id}", s.handleQualityProfile)
			r.Put("/library/quality/choice", s.handleReleaseChoice)
			r.Post("/library/quality/unlink", s.handleReleaseUnlink)
			r.Get("/library/health", s.handleHealth)
			r.Post("/library/repairs/preview", s.repairHandler(false))
			r.Post("/library/repairs/apply", s.repairHandler(true))

			// Settings
			r.Get("/settings", s.handleGetSettings)
			r.Put("/settings", s.handleUpdateSettings)
			r.Post("/settings/password", s.handleChangePassword)

			// API Key
			r.Get("/apikey", s.handleGetAPIKey)
			r.Post("/apikey", s.handleGenerateAPIKey)
			r.Delete("/apikey", s.handleDeleteAPIKey)

			// qBittorrent
			r.Get("/qbit/torrents", s.handleQbitTorrents)
			r.Get("/activity", s.handleActivity)
			r.Post("/activity/dismiss", s.handleDismiss)
			r.Post("/qbit/control", s.handleQbitControl)
			r.Post("/rss/matches/action", s.handleRSSAction)
			r.Post("/qbit/add", s.handleQbitAdd)
			r.Delete("/qbit/delete", s.handleQbitDelete)
			r.Get("/qbit/test", s.handleQbitTest)
			r.Post("/qbit/test", s.handleQbitTest)

			// Nyaa
			r.Get("/nyaa/search", s.handleNyaaSearch)
			r.With(sessionOnly).Post("/discovery/guides", s.handleGuides)
			r.With(sessionOnly).Post("/discovery/transfers", s.handleDiscoveryTransfers)
			r.With(sessionOnly).Get("/discovery/queue", s.handleDownloadQueue)
			r.With(sessionOnly).Post("/discovery/queue", s.handleQueueDownloads)
			r.With(sessionOnly).Post("/discovery/queue/retry", s.handleRetryDownloads)
			r.With(sessionOnly).Get("/discovery/inbox", s.handleInbox)
			r.With(sessionOnly).Put("/discovery/inbox", s.handleInboxMark)

			// Shoko
			r.Get("/shoko/gaps", s.handleGaps)
			r.Get("/shoko/review", s.handleReview)
			r.Post("/shoko/correct", s.handleCorrect)
			r.Get("/shoko/import", s.handleImportStatus)
			r.Post("/shoko/import", s.handleImport)
			r.Post("/shoko/scan", s.handleShokoScan)
			r.Get("/shoko/test", s.handleShokoTest)
			r.Post("/shoko/test", s.handleShokoTest)
			r.Get("/shoko/dashboard", s.handleShokoDashboard)
			r.Get("/shoko/series", s.handleShokoSeries)
			r.Get("/shoko/series/search", s.handleShokoSeriesSearch)
			r.Get("/shoko/series/{id}", s.handleShokoSeriesDetail)
			r.Get("/shoko/series/{id}/extras", s.handleSeriesExtras)
			r.Get("/shoko/series/{id}/episodes", s.handleShokoSeriesEpisodes)
			r.Get("/shoko/catalog", s.handleShokoCatalog)
			r.Get("/shoko/folder-map", s.handleShokoFolderMap)
			r.Put("/shoko/folder-map", s.handleSaveFolderMatch)
			r.Get("/shoko/image/{id}", s.handleShokoImage)

			// RSS Rules
			r.Get("/rss/rules", s.handleListRSSRules)
			r.Get("/rss/rule", s.handleGetRSSRule)
			r.Post("/rss/rules", s.handleCreateRSSRule)
			r.Put("/rss/rules", s.handleUpdateRSSRule)
			r.Delete("/rss/rules", s.handleDeleteRSSRule)
			r.Post("/rss/rules/toggle", s.handleToggleRSSRule)
			r.Get("/rss/matches", s.handleListRSSMatches)
			r.Delete("/rss/matches", s.handleClearRSSMatches)
			r.Post("/rss/rules/test", s.handleTestRSSRule)
			r.Post("/rss/poll", s.handleRSSPollNow)
		})
	})

	// Serve SPA frontend
	if staticFS != nil {
		r.Get("/*", spaHandler(staticFS))
	}

	return r
}

// spaHandler serves the Vue SPA. It serves static files if they exist,
// otherwise falls back to index.html for client-side routing.
func spaHandler(fs http.FileSystem) http.HandlerFunc {
	fileServer := http.FileServer(fs)

	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Skip API routes
		if strings.HasPrefix(path, "/api") {
			http.NotFound(w, r)
			return
		}

		// Try to open the file
		f, err := fs.Open(path)
		if err != nil {
			// File doesn't exist, serve index.html for SPA routing
			r.URL.Path = "/"
			fileServer.ServeHTTP(w, r)
			return
		}
		f.Close()

		// File exists, serve it
		fileServer.ServeHTTP(w, r)
	}
}
