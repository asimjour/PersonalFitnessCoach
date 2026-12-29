package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/actors"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/briefing"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/exercises"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/images"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/logging"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/matching"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/meetings"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/profile"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/videos"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/notify"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

// DBPinger checks database reachability (satisfied by *pgxpool.Pool).
type DBPinger interface {
	Ping(ctx context.Context) error
}

// Dependencies holds injected dependencies for the HTTP API server.
type Dependencies struct {
	Pool                        *pgxpool.Pool
	Pinger                      DBPinger
	Clock                       clock.Clock
	ControllableClock           *clock.Controllable
	Authenticator               *auth.Authenticator
	Notifier                    notify.Notifier
	Store                       storage.Store
	LocalStorage                *storage.Local
	Logger                      *slog.Logger
	Version                     string
	PublicURL                   string
	TickSecret                  string
	RateLimitRPS                float64
	RateLimitBurst              int
	Proposer                    ai.Proposer
	AIMaxOpenProposals          int
	AIMaxDailyProposalsPerCoach int
	TimeoutFunc                 TimeoutFunc
}

// NewRouter constructs the Chi HTTP router with middleware and S0/S1 routes.
func NewRouter(deps Dependencies) http.Handler {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clk := deps.Clock
	if clk == nil {
		clk = clock.Real{}
	}
	pinger := deps.Pinger
	if pinger == nil && deps.Pool != nil {
		pinger = deps.Pool
	}
	version := deps.Version
	if version == "" {
		version = "dev"
	}
	publicURL := deps.PublicURL
	if publicURL == "" {
		publicURL = "http://localhost:8080"
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(requestIDHeader)
	r.Use(requestLogger(logger, clk))
	r.Use(recoverJSON(logger))
	r.Use(RouteAwareTimeout(30*time.Second, 55*time.Second, deps.TimeoutFunc))

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "route not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusMethodNotAllowed, CodeBadRequest, "method not allowed")
	})

	dispatcher := events.NewDispatcher(deps.Pool, deps.Notifier, logger)

	store := deps.Store
	if store == nil && deps.LocalStorage != nil {
		store = deps.LocalStorage
	}

	escHook := messages.EscalationHook(clk)
	plansSvc := plans.NewService(deps.Pool, clk, dispatcher)
	profileSvc := profile.NewService(deps.Pool, clk, dispatcher)
	loggingSvc := logging.NewService(deps.Pool, clk, dispatcher)
	loggingSvc.SetEscalationMessageHook(escHook)
	escalationsSvc := escalations.NewService(deps.Pool, clk, dispatcher)
	escalationsSvc.SetMessageHook(escHook)
	messagesSvc := messages.NewService(deps.Pool, clk, dispatcher)
	videosSvc := videos.NewService(deps.Pool, clk, store, dispatcher)
	meetingsSvc := meetings.NewService(deps.Pool, clk, dispatcher)
	briefingSvc := briefing.NewService(deps.Pool, clk, videosSvc, dispatcher)

	draftsSvc := drafts.NewService(deps.Pool, clk, dispatcher)
	draftsSvc.RegisterPublisher(db.DraftKindSessionCreate, plansSvc.PublishCreateSessionDraftTx)
	draftsSvc.RegisterPublisher(db.DraftKindSessionUpdate, plansSvc.PublishUpdateSessionDraftTx)
	draftsSvc.RegisterPublisher(db.DraftKindProfileUpdate, profileSvc.PublishProfileUpdateDraftTx)
	draftsSvc.RegisterPublisher(db.DraftKindMessage, messagesSvc.PublishMessageDraftTx)
	draftsSvc.RegisterPublisher(db.DraftKindVideoComment, videosSvc.PublishCommentDraftTx)

	actorsSvc := actors.NewService(deps.Pool, clk, deps.ControllableClock)
	actorsSvc.SetStore(store)
	actorsSvc.SetDispatcher(dispatcher)
	matchingSvc := matching.NewService(deps.Pool, clk, publicURL, dispatcher)
	matchingSvc.SetStore(store)
	exercisesSvc := exercises.NewService(deps.Pool, clk)
	exercisesSvc.SetStore(store)
	plansSvc.SetStore(store)
	plansSvc.SetAI(deps.Proposer, logger, deps.AIMaxOpenProposals, deps.AIMaxDailyProposalsPerCoach)
	loggingSvc.SetStore(store)
	imagesSvc := images.NewService(deps.Pool, clk, store)

	h := &handlers{
		pinger:      pinger,
		clock:       clk,
		logger:      logger,
		version:     version,
		actors:      actorsSvc,
		matching:    matchingSvc,
		exercises:   exercisesSvc,
		events:      events.NewService(deps.Pool),
		images:      imagesSvc,
		plans:       plansSvc,
		logging:     loggingSvc,
		profile:     profileSvc,
		drafts:      draftsSvc,
		escalations: escalationsSvc,
		messages:    messagesSvc,
		videos:      videosSvc,
		meetings:    meetingsSvc,
		briefing:    briefingSvc,
		tickSecret:  deps.TickSecret,
	}

	r.Get("/healthz", h.healthz)
	// Cloud Run's Google Front End reserves /healthz on *.run.app; /health serves the same check.
	r.Get("/health", h.healthz)

	// Local/test signed object storage endpoint (mounted outside 1 MiB JSON body limit).
	if deps.LocalStorage != nil {
		r.Handle("/dev-storage/*", deps.LocalStorage.Handler())
	}

	// Internal scheduled tick endpoint (Cloud Scheduler -> POST /internal/tick with X-Tick-Secret).
	r.Post("/internal/tick", h.runInternalTick)

	limiter := newActorRateLimiter(deps.RateLimitRPS, deps.RateLimitBurst, clk)

	r.Route("/v1", func(r chi.Router) {
		r.Use(noStoreCacheControl)
		r.Use(maxBodyLimit(MaxBodyBytes))
		r.Use(requireAuth(deps.Authenticator))
		r.Use(limiter.middleware)

		// Time & OpenAPI spec
		r.Get("/time", h.getTime)
		r.Get("/openapi.yaml", h.getOpenAPISpec)

		// Me & devices
		r.Get("/me", h.getMe)
		r.Patch("/me", h.patchMe)
		r.Put("/me/photo", h.putMyPhoto)
		r.Delete("/me/photo", h.deleteMyPhoto)
		r.Post("/me/coach", h.postMeCoach)
		r.Get("/me/sessions", h.getMySessions)
		r.Post("/devices", h.postDevice)
		r.Delete("/devices/{fcm_token}", h.deleteDevice)

		// Admin
		r.Route("/admin", func(r chi.Router) {
			r.Use(auditAdmin(logger))
			r.Post("/clock/advance", h.adminAdvanceClock)
			r.Post("/agents", h.adminCreateAgent)
			r.Post("/agents/{id}/keys", h.adminIssueKey)
			r.Delete("/keys/{key_id}", h.adminRevokeKey)
			r.Post("/actors/{id}/role", h.adminSetRole)
			r.Put("/actors/{id}/photo", h.adminSetActorPhoto)
			r.Put("/coaches/{id}/supervisor", h.adminSetSupervisor)
			r.Post("/assistants", h.adminLinkAssistant)
			r.Delete("/assistants/{assistant_id}/{coach_id}", h.adminUnlinkAssistant)
			r.Get("/actors", h.adminListActors)
		})

		// Coaches, matching, invitations & links
		r.Get("/coaches", h.listCoaches)
		r.Get("/coaches/{id}", h.getCoachProfile)
		r.Patch("/coach/profile", h.patchCoachProfile)
		r.Get("/coach/briefing", h.getCoachBriefing)
		r.Get("/clients", h.listClients)
		r.Get("/links/{link_id}", h.getLink)
		r.Get("/links/{link_id}/ai-instructions", h.getLinkAIInstructions)
		r.Put("/links/{link_id}/ai-instructions", h.putLinkAIInstructions)
		r.Post("/invitations", h.createInvitation)
		r.Get("/invitations", h.listInvitations)
		r.Get("/invitations/{token}", h.getInvitation)
		r.Post("/invitations/{token}/accept", h.acceptInvitation)

		// Exercises
		r.Get("/exercises", h.listExercises)
		r.Post("/exercises", h.createExercise)
		r.Patch("/exercises/{id}", h.patchExercise)

		// Event feed
		r.Get("/events", h.listEvents)
		r.Get("/events/cursor", h.getEventsCursor)

		// Sessions & queue
		r.Get("/links/{link_id}/sessions", h.listLinkSessions)
		r.Post("/links/{link_id}/sessions", h.createSession)
		r.Post("/links/{link_id}/session-proposals", h.createSessionProposal)
		r.Put("/links/{link_id}/sessions/order", h.reorderSessions)
		r.Get("/sessions/{id}", h.getSession)
		r.Patch("/sessions/{id}", h.patchSession)
		r.Delete("/sessions/{id}", h.deleteSession)
		r.Post("/sessions/{id}/copy", h.copySession)
		r.Post("/sessions/{id}/accept", h.acceptSessionProposal)
		r.Post("/sessions/{id}/regenerate", h.regenerateSessionProposal)

		// Logging, check-ins, history & progress
		r.Post("/sessions/{id}/log", h.logSession)
		r.Post("/sessions/{id}/skip", h.skipSession)
		r.Post("/session-logs/{id}/check-in", h.submitCheckIn)
		r.Get("/links/{link_id}/history", h.listLinkHistory)
		r.Get("/links/{link_id}/progress", h.getLinkProgress)

		// Client profile
		r.Get("/profile/options", h.getProfileOptions)
		r.Get("/links/{link_id}/profile", h.getLinkProfile)
		r.Patch("/links/{link_id}/profile", h.patchLinkProfile)
		r.Get("/links/{link_id}/profile/versions", h.listLinkProfileVersions)

		// Drafts (assistant review queue)
		r.Get("/drafts", h.listDrafts)
		r.Post("/drafts/{id}/approve", h.approveDraft)
		r.Post("/drafts/{id}/reject", h.rejectDraft)

		// Escalations
		r.Post("/links/{link_id}/escalations", h.createEscalation)
		r.Get("/escalations", h.listEscalations)
		r.Patch("/escalations/{id}", h.updateEscalation)

		// Images
		r.Post("/images", h.createImageUpload)
		r.Post("/images/{id}/complete", h.completeImageUpload)

		// Videos & feedback threads
		r.Post("/videos", h.createVideoUpload)
		r.Post("/videos/{id}/complete", h.completeVideoUpload)
		r.Get("/videos/{id}/download", h.getVideoDownload)
		r.Get("/video-threads", h.listAllVideoThreads)
		r.Post("/links/{link_id}/video-threads", h.createVideoThread)
		r.Get("/links/{link_id}/video-threads", h.listVideoThreads)
		r.Get("/video-threads/{id}", h.getVideoThread)
		r.Post("/video-threads/{id}/comments", h.postVideoComment)
		r.Post("/video-threads/{id}/close", h.closeVideoThread)

		// Conversation messages
		r.Get("/links/{link_id}/messages", h.listMessages)
		r.Post("/links/{link_id}/messages", h.postMessage)

		// Meetings
		r.Post("/links/{link_id}/meetings", h.requestMeeting)
		r.Get("/links/{link_id}/meetings", h.listMeetings)
		r.Patch("/meetings/{id}", h.updateMeeting)
	})

	return r
}

type handlers struct {
	pinger      DBPinger
	clock       clock.Clock
	logger      *slog.Logger
	version     string
	actors      *actors.Service
	matching    *matching.Service
	exercises   *exercises.Service
	events      *events.Service
	images      *images.Service
	plans       *plans.Service
	logging     *logging.Service
	profile     *profile.Service
	drafts      *drafts.Service
	escalations *escalations.Service
	messages    *messages.Service
	videos      *videos.Service
	meetings    *meetings.Service
	briefing    *briefing.Service
	tickSecret  string
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

func (h *handlers) healthz(w http.ResponseWriter, r *http.Request) {
	if h.pinger == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeInternal, "database unreachable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	if err := h.pinger.Ping(ctx); err != nil {
		h.logger.Error("healthz database ping failed", "error", err)
		WriteError(w, http.StatusServiceUnavailable, CodeInternal, "database unreachable")
		return
	}
	WriteJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Version: h.version,
	})
}

type timeResponse struct {
	Now string `json:"now"`
}

func (h *handlers) getTime(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, timeResponse{
		Now: h.clock.Now().UTC().Format(time.RFC3339),
	})
}
