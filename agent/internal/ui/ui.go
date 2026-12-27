// Package ui serves the Bittern first-run wizard and read-only status pages.
//
// Templates and static assets live in ui/ at the repository root. The asset
// sync step copies them into agent/internal/assets before a build, and this
// package parses them from the embedded copy. Every flow works without
// JavaScript; HTMX refreshes the status fragment and fills the camera identity
// fields from a selected discovery candidate.
package ui

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"

	"bittern.invalid/agent/internal/assets"
	"bittern.invalid/agent/internal/auth"
	"bittern.invalid/agent/internal/cameraprofile"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/discovery"
	"bittern.invalid/agent/internal/status"
	"bittern.invalid/agent/internal/timezone"
)

const (
	// BasePath is the path prefix where bitternd mounts the UI.
	BasePath = "/ui"

	statusTimeout = 6 * time.Second
)

// Options configures the UI handler. Nil providers use the preview defaults.
type Options struct {
	Status      StatusProvider
	Checks      ChecksProvider
	Applier     Applier
	Now         func() time.Time
	MockPreview bool
	// Auth enables the authenticated browser boundary. The product daemon
	// always supplies it; a nil store keeps the preview layout tests usable.
	Auth *auth.Store
	// CertificateFingerprint is shown on every page and on the first-run
	// setup page so the owner can compare the browser warning.
	CertificateFingerprint string
	// Discovery lists cameras on cam0. Nil disables the list and leaves the
	// manual address field as the only path.
	Discovery CameraDiscovery
	// Snapshot proves the applied camera reaches Frigate. Nil omits the check.
	Snapshot SnapshotChecker
	// CameraTime asks the camera time runner to re-detect and synchronise the
	// cameras after an adoption or edit. It never waits, so adoption cannot be
	// delayed or failed by a camera that refuses time.
	CameraTime CameraTimeNotifier
	// Picture fetches one test picture for the authenticated preview route.
	// Nil uses Snapshot when it implements PictureFetcher, otherwise the route
	// reports that the picture is unavailable.
	Picture PictureFetcher
	// ConfigPath is the appliance.yaml the wizard reads and writes. The
	// default is /etc/bittern/appliance.yaml.
	ConfigPath string
	// SecretsPath is secrets.yaml. The default is beside ConfigPath.
	SecretsPath string
	// StateRoot holds the apply generations, the update state, and the camera
	// health cache. The default is /var/lib/bittern.
	StateRoot string
	// Updates is the authenticated update action boundary. Nil uses the mock
	// implementation in a preview build and a refusing service otherwise. The
	// product daemon passes AgentUpdateService.
	Updates UpdateService
	// Go2RTCURL is the loopback go2rtc base used by the live media proxy.
	// Empty uses http://127.0.0.1:1984. Tests point it at a local server.
	Go2RTCURL string
	// FrigateURL is the loopback Frigate API and VOD base used by recordings.
	// Empty uses http://127.0.0.1:5000. Tests point it at a local server.
	FrigateURL string
	// StreamProbe verifies a manually entered sub stream path before it is
	// saved. Nil uses the bounded RTSP probe.
	StreamProbe cameraprofile.StreamProbe
	// RenderQR renders the setup URL as a browser-friendly QR (SVG). Nil uses
	// the installed qrencode package; tests inject a deterministic renderer.
	RenderQR func(io.Writer, string) error
	// LANAddress returns the current lan0 IPv4 address for the kiosk setup
	// block. Nil falls back to the checks provider's network address.
	LANAddress func() (string, error)
	// SSHHostKeyDir holds the appliance SSH host public keys for the
	// fingerprint shown in the configuration UI. Empty uses /etc/ssh.
	SSHHostKeyDir string
	// KioskTerminal switches the local display to the authenticated tty2
	// admin terminal. It is called only by the kiosk-only Admin terminal
	// endpoint after the kiosk request context and CSRF check. Nil fails
	// closed for preview/tests that do not configure it.
	KioskTerminal func(context.Context) error
}

// CameraTimeNotifier marks cameras for one bounded time sync after adoption.
type CameraTimeNotifier interface {
	RequestSync(cameraIDs ...string)
}

// CameraDiscovery is the camera list shown by the wizard. The production
// implementation is discovery.Service.
type CameraDiscovery interface {
	Discover(context.Context) (discovery.Result, error)
	Lookup(address string) (discovery.Candidate, bool)
}

// NewHandler builds the UI routes on their own handler so the status API stays
// independent. Callers mount BasePath to serve it.
func NewHandler(options Options) (http.Handler, error) {
	web, _, err := NewHandlers(options)
	return web, err
}

// NewKioskHandler builds a standalone kiosk listener handler for tests and
// callers that need only the kiosk surface.
func NewKioskHandler(options Options) (http.Handler, error) {
	_, kiosk, err := NewHandlers(options)
	return kiosk, err
}

// NewHandlers builds the web and kiosk request handlers over one shared
// handler state (operation manager, wizard sessions, media limiter and review
// cache). Both reuse the same templates, routes, auth store and TLS material.
// The kiosk handler marks every request with a server-side kiosk request
// context before the mux sees it; nothing sent by a client can set that
// context on the web handler.
func NewHandlers(options Options) (http.Handler, http.Handler, error) {
	handler, mux, err := newHandler(options)
	if err != nil {
		return nil, nil, err
	}
	base := securityHeaders(livePathGuard(handler.authenticate(mux)))
	web := http.Handler(base)
	kiosk := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base.ServeHTTP(w, r.WithContext(withKioskRequestContext(r.Context())))
	}))
	return web, kiosk, nil
}

func newHandler(options Options) (*handler, *routeMux, error) {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Status == nil {
		options.Status = BuilderStatusProvider{}
	}
	if options.Checks == nil {
		options.Checks = MockChecks{}
	}
	if options.Applier == nil {
		options.Applier = StubApplier{}
	}
	if options.Picture == nil {
		if fetcher, ok := options.Snapshot.(PictureFetcher); ok {
			options.Picture = fetcher
		}
	}
	if options.Picture == nil && options.MockPreview {
		options.Picture = MockSnapshotChecker{}
	}
	if options.RenderQR == nil {
		options.RenderQR = defaultRenderQR
	}
	if options.Updates == nil {
		if options.MockPreview {
			options.Updates = &MockUpdateService{}
		} else {
			options.Updates = UnavailableUpdateService{}
		}
	}

	templates, err := parseTemplates()
	if err != nil {
		return nil, nil, fmt.Errorf("parse UI templates: %w", err)
	}

	staticFS, err := fs.Sub(assets.UI, "ui/static")
	if err != nil {
		return nil, nil, fmt.Errorf("open embedded UI static assets: %w", err)
	}

	handler := &handler{
		templates:     templates,
		static:        http.FileServer(http.FS(staticFS)),
		sessions:      newSessionStore(options.Now),
		operations:    newOperationManager(options.StateRoot, options.Now),
		now:           options.Now,
		status:        options.Status,
		checks:        options.Checks,
		applier:       options.Applier,
		preview:       options.MockPreview,
		auth:          options.Auth,
		fingerprint:   options.CertificateFingerprint,
		discovery:     options.Discovery,
		snapshot:      options.Snapshot,
		cameraTime:    options.CameraTime,
		picture:       options.Picture,
		configFile:    options.ConfigPath,
		secretsFile:   options.SecretsPath,
		stateRoot:     options.StateRoot,
		updates:       options.Updates,
		go2rtcURL:     options.Go2RTCURL,
		frigateURL:    options.FrigateURL,
		streamProbe:   options.StreamProbe,
		renderQR:      options.RenderQR,
		lanAddress:    options.LANAddress,
		sshHostKeyDir: options.SSHHostKeyDir,
		kioskTerminal: options.KioskTerminal,
		liveLimiter:   newLiveLimiter(liveMaxConnections),
		reviewCache:   newEventsReviewCache(),
	}

	mux := newRouteMux()
	handler.registerRoutes(mux)
	return handler, mux, nil
}

type handler struct {
	templates     *template.Template
	static        http.Handler
	sessions      *sessionStore
	operations    *operationManager
	now           func() time.Time
	status        StatusProvider
	checks        ChecksProvider
	applier       Applier
	preview       bool
	auth          *auth.Store
	fingerprint   string
	discovery     CameraDiscovery
	snapshot      SnapshotChecker
	cameraTime    CameraTimeNotifier
	picture       PictureFetcher
	configFile    string
	secretsFile   string
	stateRoot     string
	updates       UpdateService
	go2rtcURL     string
	frigateURL    string
	streamProbe   cameraprofile.StreamProbe
	renderQR      func(io.Writer, string) error
	lanAddress    func() (string, error)
	sshHostKeyDir string
	kioskTerminal func(context.Context) error
	liveLimiter   *liveLimiter
	reviewCache   *eventsReviewCache
}

type pageData struct {
	Title                  string
	Step                   int
	Preview                bool
	Network                NetworkCheck
	Storage                StorageCheck
	Form                   cameraForm
	Errors                 map[string]string
	ErrorList              []fieldError
	Candidates             []candidateChoice
	SelectionNotice        string
	NameAutoFilled         bool
	MacOOB                 bool
	DiscoveryError         string
	DiscoveryRateLimited   bool
	Notice                 string
	EmptyList              bool
	AddAutofocus           bool
	ErrorCamera            string
	CameraSettings         bool
	SettingsFrom           string
	ContinueAction         string
	Snapshots              []SnapshotResult
	Plan                   ApplyRequest
	Timezone               string
	TimezoneSet            bool
	Cameras                []cameraView
	CameraErrors           map[string]string
	CameraList             status.CamerasSection
	ProfileNotices         []profileNotice
	Pictures               map[string]*cameraPicture
	Flash                  string
	FlashError             string
	Editing                bool
	CameraID               string
	CameraAction           string
	DiscoveryAction        string
	BackURL                string
	BackLabel              string
	ApplyError             string
	Operation              OperationView
	OperationFragmentURL   string
	Message                string
	NextStep               string
	Status                 status.Document
	UpdateFragmentURL      string
	StatusQuery            string
	StatusRefresh          string
	UpdateCard             updateView
	Recovery               *recoveryView
	Live                   liveView
	Recordings             recordingsView
	Events                 eventsView
	Configuration          configurationView
	MockPreview            bool
	StateOptions           []stateOption
	CSRFToken              string
	CertificateFingerprint string
	Kiosk                  bool
	KioskViewer            bool
	KioskTerminal          bool
	KioskSessionExpires    string
	SetupBlock             *kioskSetupBlock
	Authenticated          bool
	AuthError              string
	Username               string
	Next                   string
	BodyClass              string
	CurrentPath            string
	NavSection             string
	ShowSetupNav           bool
	ShowConfigurationNav   bool
	ShowLiveNav            bool
	ShowEventsNav          bool
	// Zone is the configured IANA time zone. Every browser-facing timestamp
	// renders in it with a zone label; the clock itself stays UTC.
	Zone string
}

func parseTemplates() (*template.Template, error) {
	functions := template.FuncMap{
		"applyNotice":              applyNotice,
		"bytesPtr":                 bytesPtr,
		"cableLabel":               cableLabel,
		"cameraRecordingLabel":     cameraRecordingLabel,
		"cameraSnapshotLabel":      cameraSnapshotLabel,
		"cameraStreamLabel":        cameraStreamLabel,
		"cameraTimeClass":          cameraTimeClass,
		"cameraTimeLabel":          cameraTimeLabel,
		"cameraTimeMechanismLabel": cameraTimeMechanismLabel,
		"cameraTimeNextAction":     cameraTimeNextAction,
		"cameraTimePrimaryCopy":    cameraTimePrimaryCopy,
		"cameraTimeZoneCopy":       cameraTimeZoneCopy,
		"cameraTimeZoneLabel":      cameraTimeZoneLabel,
		"cameraProfileClass":       cameraProfileClass,
		"cameraProfileLabel":       cameraProfileLabel,
		"hasError":                 hasError,
		"localTime":                localTime,
		"localTimeClock":           localTimeClock,
		"localTimePtr":             localTimePtr,
		"offsetPhrase":             offsetPhrase,
		"timeCameraCopy":           timeCameraCopy,
		"timeNextAction":           timeNextAction,
		"timePrimaryCopy":          timePrimaryCopy,
		"timeStateClass":           timeStateClass,
		"timeStateLabel":           timeStateLabel,
		"humanBytes":               humanBytes,
		"join":                     strings.Join,
		"liveQualityIcon":          liveQualityIcon,
		"liveQualityShort":         liveQualityShort,
		"liveQualitySuffix":        liveQualitySuffix,
		"overallLabel":             overallLabel,
		"ptrBool":                  ptrBool,
		"ptrInt":                   ptrInt,
		"ptrInt64":                 ptrInt64,
		"ptrString":                ptrString,
		"recordingSoftwareLabel":   recordingSoftwareLabel,
		"sectionLabel":             sectionLabel,
		"yesno":                    yesno,
	}
	return template.New("bittern").Funcs(functions).ParseFS(assets.UI, "ui/templates/*.html")
}

// timezoneName reads the configured IANA zone for display. The configuration
// is the single source; an unreadable value falls back to UTC and is never
// rewritten here.
func (h *handler) timezoneName() string {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		return timezone.Default
	}
	return timezone.Normalize(cfg.Identity.Timezone)
}

func (h *handler) render(w http.ResponseWriter, r *http.Request, code int, name string, data pageData) {
	if data.Title == "" {
		data.Title = "Bittern"
	}
	if data.CertificateFingerprint == "" {
		data.CertificateFingerprint = h.fingerprint
	}
	if h.auth != nil {
		if session := auth.SessionFromContext(r.Context()); session != nil {
			data.CSRFToken = session.CSRF
			data.Authenticated = session.Authenticated
		}
	}
	data.CurrentPath = r.URL.Path
	data.Kiosk = isKioskRequest(r)
	if data.Kiosk {
		if h.auth != nil && !h.auth.SetupRequired() {
			data.KioskTerminal = true
		}
		if session := auth.SessionFromContext(r.Context()); session != nil && session.Authenticated {
			if expiry := kioskSessionExpiry(session); !expiry.IsZero() {
				data.KioskSessionExpires = expiry.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	data.NavSection = navSection(r.URL.Path)
	data.Zone = h.timezoneName()
	data.ShowSetupNav = !h.setupInitialized()
	data.ShowConfigurationNav = !data.ShowSetupNav
	data.ShowLiveNav = h.enabledCameraCount() > 0
	data.ShowEventsNav = data.ShowLiveNav
	var output bytes.Buffer
	if err := h.templates.ExecuteTemplate(&output, name, data); err != nil {
		http.Error(w, "Bittern could not build this page. Restart the appliance and try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write(output.Bytes())
}

// livePathGuard refuses an unsafe media target before the mux can clean or
// redirect it. Header-only navigation still reaches the auth gate.
func livePathGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, BasePath+"/live/media/") ||
			strings.HasPrefix(r.URL.Path, BasePath+"/recordings/media/") {
			if liveRequestUnsafe(r) {
				writeLiveError(w, http.StatusBadRequest, "Bittern refused a media request that was not a plain local path.")
				return
			}
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", http.MethodGet)
				writeLiveError(w, http.StatusMethodNotAllowed, "Bittern serves live media only with GET.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) staticFiles() http.Handler {
	files := http.StripPrefix(BasePath+"/static/", h.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == BasePath+"/static/" {
			h.notFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		files.ServeHTTP(w, r)
	})
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusNotFound, "error", pageData{
		Title:    "Page not found",
		Message:  "That page is not part of Bittern.",
		NextStep: "Open status to see the appliance, or check the address in the browser.",
	})
}

func (h *handler) showStatus(w http.ResponseWriter, r *http.Request) {
	document := h.buildStatus(r)
	query := h.statusQuery(r, document.State)
	h.render(w, r, http.StatusOK, "status", pageData{
		Title:             "Status",
		Status:            document,
		UpdateFragmentURL: BasePath + "/status/updates/fragment" + query,
		StatusQuery:       query,
		StatusRefresh:     h.statusRefresh(document),
		UpdateCard:        h.updateCardFor(r, document),
		MockPreview:       h.preview,
		StateOptions:      mockStateOptions(document.State),
	})
}

func (h *handler) showStatusFragment(w http.ResponseWriter, r *http.Request) {
	document := h.buildStatus(r)
	query := h.statusQuery(r, document.State)
	h.render(w, r, http.StatusOK, "status-panel", pageData{
		Status:            document,
		UpdateFragmentURL: BasePath + "/status/updates/fragment" + query,
		StatusQuery:       query,
		StatusRefresh:     h.statusRefresh(document),
		UpdateCard:        h.updateCardFor(r, document),
		MockPreview:       h.preview,
		StateOptions:      mockStateOptions(document.State),
	})
}

func (h *handler) showUpdateFragment(w http.ResponseWriter, r *http.Request) {
	document := h.buildStatus(r)
	h.render(w, r, http.StatusOK, "update-card-fragment", pageData{
		Status:        document,
		StatusQuery:   h.statusQuery(r, document.State),
		StatusRefresh: h.statusRefresh(document),
		UpdateCard:    h.updateCardFor(r, document),
		MockPreview:   h.preview,
	})
}

func (h *handler) buildStatus(r *http.Request) status.Document {
	ctx, cancel := context.WithTimeout(r.Context(), statusTimeout)
	defer cancel()
	hint := r.URL.Query().Get("state")
	if h.preview {
		updateHint := r.URL.Query().Get("update")
		applyHint := r.URL.Query().Get("apply")
		if updateHint != "" || applyHint != "" {
			hint += "|" + updateHint + "|" + applyHint
		}
	}
	return h.status.Status(ctx, hint)
}

func (h *handler) statusQuery(r *http.Request, state status.State) string {
	if !h.preview {
		return ""
	}
	values := url.Values{}
	if state != "" {
		values.Set("state", string(state))
	}
	if updateHint := r.URL.Query().Get("update"); updateHint != "" {
		values.Set("update", updateHint)
	}
	if applyHint := r.URL.Query().Get("apply"); applyHint != "" {
		values.Set("apply", applyHint)
	}
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}

func (h *handler) statusURL(r *http.Request) string {
	return BasePath + "/status" + h.statusQuery(r, "")
}

func (h *handler) statusRefresh(document status.Document) string {
	if document.Sections.Updates.CurrentOperation != nil || h.updates.Progress().Active {
		return "every 2s"
	}
	return "every 15s"
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; media-src 'self' blob:; connect-src 'self'; object-src 'none'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		// No Strict-Transport-Security: the product certificate is
		// self-signed, so pinning HSTS would lock the owner out of a renamed
		// or re-addressed appliance. Revisit if a publicly trusted
		// certificate becomes part of the product path.
		next.ServeHTTP(w, r)
	})
}
