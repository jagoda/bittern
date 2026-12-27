package ui

import (
	"bytes"
	"context"
	"encoding/json"
	htmltemplate "html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"bittern.invalid/agent/internal/auth"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/setupqr"
)

// kioskRequestKey marks a request handled by the dedicated kiosk listener.
// The marker is installed only by NewKioskHandler; no query parameter, path,
// header, Host or cookie can select the kiosk policy on the web listener.
type kioskRequestKey struct{}

func withKioskRequestContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, kioskRequestKey{}, true)
}

func isKioskRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	marked, _ := r.Context().Value(kioskRequestKey{}).(bool)
	return marked
}

type kioskState int

const (
	kioskStateSetupToken kioskState = iota
	kioskStateSetupSignIn
	kioskStateSignIn
	kioskStateLiveViewer
)

// kioskTerminalRoute is the kiosk-only Admin terminal control endpoint. It
// switches the local display to the authenticated console on tty2; it is not
// mounted by any web surface context.
const kioskTerminalRoute = BasePath + "/kiosk/terminal"

// kioskUnauthState resolves the kiosk boot and camera state from the same
// server-side sources the web landing uses. Configured means setup is complete
// and the applied configuration has at least one camera; stream or engine
// health never decides the state.
func (h *handler) kioskUnauthState() kioskState {
	if h.auth == nil || h.auth.SetupRequired() {
		return kioskStateSetupToken
	}
	if !h.setupInitialized() {
		return kioskStateSetupSignIn
	}
	if h.configuredCameraCount() > 0 {
		return kioskStateLiveViewer
	}
	return kioskStateSignIn
}

// kioskLandingPath is the unauthenticated kiosk landing for the current device
// state. Setup takes precedence, then a configured camera gets the live
// viewer, and a device with no configured camera gets sign-in.
func (h *handler) kioskLandingPath() string {
	switch h.kioskUnauthState() {
	case kioskStateSetupToken:
		return BasePath + "/setup"
	case kioskStateSetupSignIn:
		return BasePath + "/login?next=" + url.QueryEscape(BasePath+"/wizard")
	case kioskStateLiveViewer:
		return BasePath + "/live"
	default:
		return BasePath + "/login"
	}
}

// landingPathFor chooses the landing for the current request surface. The
// web surface keeps its existing resolver unchanged.
func (h *handler) landingPathFor(r *http.Request) string {
	if !isKioskRequest(r) {
		return h.landingPath()
	}
	if session := auth.SessionFromContext(r.Context()); session != nil && session.Authenticated {
		return resolveLanding(h.setupInitialized(), h.configuredCameraCount())
	}
	return h.kioskLandingPath()
}

func (h *handler) kioskIdleTimeout() time.Duration {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) == 0 && cfg != nil {
		if duration, err := cfg.Kiosk.IdleTimeoutDuration(); err == nil {
			return duration
		}
	}
	return config.DefaultKioskIdleTimeout
}

func kioskSessionExpiry(session *auth.Session) time.Time {
	if session == nil {
		return time.Time{}
	}
	expiry := session.Expires
	if !session.IdleExpires.IsZero() && (expiry.IsZero() || session.IdleExpires.Before(expiry)) {
		expiry = session.IdleExpires
	}
	return expiry
}

func (h *handler) ensureKioskGuestSession(w http.ResponseWriter, r *http.Request, session *auth.Session) *auth.Session {
	if session != nil {
		return session
	}
	created, err := h.auth.NewKioskGuestSession()
	if err != nil {
		h.authStoreFailure(w, r)
		return nil
	}
	h.auth.SetKioskCookie(w, created)
	return created
}

func clearStaleKioskCookie(w http.ResponseWriter, r *http.Request) {
	if r == nil || w == nil {
		return
	}
	if cookie, err := r.Cookie(auth.KioskSessionCookieName); err == nil && cookie.Value != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     auth.KioskSessionCookieName,
			Value:    "",
			Path:     "/ui",
			MaxAge:   -1,
			Expires:  time.Unix(1, 0),
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteStrictMode,
		})
	}
}

func (h *handler) kioskRedirect(w http.ResponseWriter, r *http.Request, target string) {
	w.Header().Set("Cache-Control", "no-store")
	clearStaleKioskCookie(w, r)
	h.redirectToAuth(w, r, target)
}

func (h *handler) kioskUnauthTarget(r *http.Request) string {
	switch h.kioskUnauthState() {
	case kioskStateSetupToken:
		return BasePath + "/setup"
	case kioskStateSetupSignIn:
		return BasePath + "/login?next=" + url.QueryEscape(BasePath+"/wizard")
	case kioskStateLiveViewer:
		return BasePath + "/live"
	default:
		next := ""
		if isHXRequest(r) {
			next = hxReturnPath(r)
		} else if r.Method == http.MethodGet {
			next = SafeNextOr(r.URL.RequestURI(), "")
		}
		if next != "" {
			return BasePath + "/login?next=" + url.QueryEscape(next)
		}
		return BasePath + "/login"
	}
}

// kioskLiveAllowlisted is the unauthenticated kiosk live-only allowlist. Only
// GET/HEAD for the live wall, single camera, live status poll, live media
// proxy (including its WebSocket upgrade) and the kiosk session check are
// admitted. Every other route is denied before the mux sees it.
func kioskLiveAllowlisted(r *http.Request) bool {
	if r == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	path := r.URL.Path
	if path == BasePath+"/live" {
		return true
	}
	if !strings.HasPrefix(path, BasePath+"/live/") {
		return false
	}
	rest := strings.TrimPrefix(path, BasePath+"/live/")
	if rest == "" {
		return false
	}
	if strings.HasPrefix(rest, "media/") {
		return true
	}
	parts := strings.Split(rest, "/")
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	switch len(parts) {
	case 1:
		return parts[0] != "layout" && parts[0] != "pane" && parts[0] != "media"
	case 2:
		return parts[0] != "layout" && parts[0] != "pane" && parts[0] != "media" && parts[1] == "status"
	default:
		return false
	}
}

func kioskTerminalRequest(r *http.Request) bool {
	return r != nil && r.URL.Path == kioskTerminalRoute && r.Method == http.MethodPost
}

// kioskLivePageRequest reports whether an allowlisted unauthenticated live
// request renders a page that carries the kiosk Admin terminal form. Media,
// status polls and WebSocket upgrades do not create a guest session or CSRF
// token.
func kioskLivePageRequest(r *http.Request) bool {
	if r == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	path := r.URL.Path
	if path == BasePath+"/live" {
		return true
	}
	if !strings.HasPrefix(path, BasePath+"/live/") {
		return false
	}
	rest := strings.TrimPrefix(path, BasePath+"/live/")
	if rest == "" || strings.Contains(rest, "/") {
		return false
	}
	switch rest {
	case "layout", "pane", "media":
		return false
	}
	return true
}

// kioskInteraction reports whether an authenticated kiosk request is a real
// user interaction that may extend the idle deadline. Full-page navigation and
// mutating form actions count. Static files, media segments, snapshots,
// thumbnails, WebSocket traffic, status polls, HTMX GET fragments, the session
// check endpoint and background timers do not.
func kioskInteraction(r *http.Request) bool {
	if r == nil {
		return false
	}
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, BasePath+"/static/"):
		return false
	case path == BasePath+"/kiosk/session":
		return false
	case strings.HasPrefix(path, BasePath+"/live/media/"),
		strings.HasPrefix(path, BasePath+"/recordings/media/"),
		strings.HasPrefix(path, BasePath+"/events/thumb/"):
		return false
	case strings.HasSuffix(path, "/picture"):
		return false
	case strings.HasPrefix(path, BasePath+"/live/") && strings.HasSuffix(path, "/status"):
		return false
	case isHXRequest(r) && !mutating(r.Method):
		return false
	}
	switch path {
	case BasePath + "/status/fragment", BasePath + "/status/updates/fragment", BasePath + "/wizard/apply/fragment":
		return false
	}
	return true
}

// authenticateKiosk enforces the kiosk state model, allowlist, CSRF, idle
// deadline and interaction tracking. It is selected only when the request
// carries the kiosk listener context.
func (h *handler) authenticateKiosk(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, BasePath+"/static/") {
			next.ServeHTTP(w, r)
			return
		}
		// The client expiry/visibility check never extends idle and must work
		// after the session has expired so it can redirect to the right state.
		if r.URL.Path == BasePath+"/kiosk/session" && r.Method == http.MethodGet {
			if session := h.auth.KioskSession(r); session != nil {
				r = r.WithContext(auth.WithSession(r.Context(), session))
			}
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		setupRequired := h.auth.SetupRequired()
		session := h.auth.KioskSession(r)
		authenticated := session != nil && session.Authenticated
		path := r.URL.Path
		setupPath := path == BasePath+"/setup"
		loginPath := path == BasePath+"/login"
		rootPath := path == BasePath || path == BasePath+"/"

		if setupRequired && !authenticated {
			if setupPath || rootPath || kioskTerminalRequest(r) {
				session = h.ensureKioskGuestSession(w, r, session)
				if session == nil {
					return
				}
				if mutating(r.Method) && !h.auth.ValidateCSRF(session, csrfFromRequest(r)) {
					h.csrfFailure(w, r)
					return
				}
				r = r.WithContext(auth.WithSession(r.Context(), session))
				next.ServeHTTP(w, r)
				return
			}
			h.kioskRedirect(w, r, BasePath+"/setup")
			return
		}

		if !authenticated {
			state := h.kioskUnauthState()
			switch state {
			case kioskStateSetupSignIn, kioskStateSignIn:
				if !loginPath && !rootPath && !kioskTerminalRequest(r) {
					h.kioskRedirect(w, r, h.kioskUnauthTarget(r))
					return
				}
				if loginPath || kioskTerminalRequest(r) {
					session = h.ensureKioskGuestSession(w, r, session)
					if session == nil {
						return
					}
					if mutating(r.Method) && !h.auth.ValidateCSRF(session, csrfFromRequest(r)) {
						h.csrfFailure(w, r)
						return
					}
					r = r.WithContext(auth.WithSession(r.Context(), session))
				}
				next.ServeHTTP(w, r)
				return
			case kioskStateLiveViewer:
				if rootPath {
					next.ServeHTTP(w, r)
					return
				}
				if loginPath || kioskTerminalRequest(r) {
					session = h.ensureKioskGuestSession(w, r, session)
					if session == nil {
						return
					}
					if mutating(r.Method) && !h.auth.ValidateCSRF(session, csrfFromRequest(r)) {
						h.csrfFailure(w, r)
						return
					}
					r = r.WithContext(auth.WithSession(r.Context(), session))
					next.ServeHTTP(w, r)
					return
				}
				if kioskLiveAllowlisted(r) {
					if kioskLivePageRequest(r) {
						session = h.ensureKioskGuestSession(w, r, session)
						if session == nil {
							return
						}
						r = r.WithContext(auth.WithSession(r.Context(), session))
					}
					next.ServeHTTP(w, r)
					return
				}
				h.kioskRedirect(w, r, h.kioskUnauthTarget(r))
				return
			default:
				h.kioskRedirect(w, r, BasePath+"/setup")
				return
			}
		}

		if mutating(r.Method) && !h.auth.ValidateCSRF(session, csrfFromRequest(r)) {
			h.csrfFailure(w, r)
			return
		}
		if setupPath || loginPath {
			http.Redirect(w, r, h.landingPathFor(r), http.StatusSeeOther)
			return
		}
		if kioskInteraction(r) {
			touched, ok := h.auth.TouchKiosk(session, h.kioskIdleTimeout())
			if !ok {
				h.kioskRedirect(w, r, h.kioskUnauthTarget(r))
				return
			}
			session = touched
		}
		r = r.WithContext(auth.WithSession(r.Context(), session))
		if expiry := kioskSessionExpiry(session); !expiry.IsZero() {
			w.Header().Set("X-Bittern-Kiosk-Expires", expiry.UTC().Format(time.RFC3339Nano))
		}
		next.ServeHTTP(w, r)
	})
}

// kioskSetupBlock is the local-display setup exposure: the QR for the setup
// URL, the grouped token and the separate short code. It exists only on the
// kiosk surface while setup is incomplete and the administrator account does
// not yet exist.
type kioskSetupBlock struct {
	PageURL       string
	SetupURL      string
	Token         string
	GroupedToken  string
	ShortCode     string
	ShortCodeExp  string
	ExpiresAt     time.Time
	QR            htmltemplate.HTML
	QRUnavailable bool
}

func (h *handler) setupLANAddress(ctx context.Context) string {
	if h.lanAddress != nil {
		if address, err := h.lanAddress(); err == nil && strings.TrimSpace(address) != "" {
			if ip := net.ParseIP(strings.TrimSpace(address)); ip != nil {
				return ip.String()
			}
		}
	}
	network := h.checks.Network(ctx)
	value := strings.TrimSpace(network.LANAddress)
	if value == "" || strings.EqualFold(value, "Unavailable") {
		return ""
	}
	if prefix, err := netipParsePrefix(value); err == nil {
		return prefix
	}
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	return ""
}

func netipParsePrefix(value string) (string, error) {
	ip, _, err := net.ParseCIDR(value)
	if err != nil {
		return "", err
	}
	return ip.String(), nil
}

func (h *handler) buildKioskSetupBlock(r *http.Request) *kioskSetupBlock {
	if !isKioskRequest(r) || h.auth == nil || h.setupInitialized() || !h.auth.SetupRequired() {
		return nil
	}
	token := h.auth.SetupToken()
	if token == "" {
		return nil
	}
	lanAddress := h.setupLANAddress(r.Context())
	block := &kioskSetupBlock{
		Token:        token,
		GroupedToken: setupqr.GroupToken(token),
	}
	if lanAddress != "" {
		if setupURL, err := setupqr.SetupURL(lanAddress, token); err == nil {
			block.SetupURL = setupURL
		}
		if pageURL, err := setupqr.PageURL(lanAddress); err == nil {
			block.PageURL = pageURL
		}
	}
	if block.SetupURL != "" {
		var qr bytes.Buffer
		if err := h.renderQR(&qr, block.SetupURL); err == nil && strings.TrimSpace(qr.String()) != "" {
			block.QR = htmltemplate.HTML(qr.String())
		} else {
			block.QRUnavailable = true
		}
	} else {
		block.QRUnavailable = true
	}
	if code, expires, err := h.auth.IssueShortCode(); err == nil {
		block.ShortCode = setupqr.FormatShortCode(code)
		block.ExpiresAt = expires
		block.ShortCodeExp = expires.UTC().Format(time.RFC3339)
	}
	return block
}

// switchKioskTerminal handles the kiosk-only Admin terminal control. The
// browser cannot select any VT or command: the endpoint takes no parameters
// and starts the fixed root oneshot that activates tty2, where
// bittern-console-login.service presents the administrator password prompt.
// The auth gate has already required the kiosk request context and a valid
// CSRF token for either the guest or authenticated kiosk session.
func (h *handler) switchKioskTerminal(w http.ResponseWriter, r *http.Request) {
	if !isKioskRequest(r) {
		http.NotFound(w, r)
		return
	}
	if h.auth == nil || h.kioskTerminal == nil || h.auth.SetupRequired() {
		h.render(w, r, http.StatusServiceUnavailable, "error", pageData{
			Title:     "The admin terminal is not available",
			Message:   "Bittern could not switch this display to tty2.",
			NextStep:  "Try again. If the display does not change, press Ctrl+Alt+F2 on a connected keyboard, or use the network UI.",
			BackURL:   h.kioskLandingPath(),
			BackLabel: "Back to Bittern",
		})
		return
	}
	if err := h.kioskTerminal(r.Context()); err != nil {
		h.render(w, r, http.StatusServiceUnavailable, "error", pageData{
			Title:     "The admin terminal is not available",
			Message:   "Bittern could not switch this display to tty2.",
			NextStep:  "Try again. If the display does not change, press Ctrl+Alt+F2 on a connected keyboard, or use the network UI.",
			BackURL:   h.kioskLandingPath(),
			BackLabel: "Back to Bittern",
		})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// showKioskSession is the non-extending check used by the kiosk client timer
// and visibility handler. It reports whether the kiosk admin session is still
// valid and, when not, the state-appropriate redirect target.
func (h *handler) showKioskSession(w http.ResponseWriter, r *http.Request) {
	type response struct {
		Authenticated bool   `json:"authenticated"`
		ExpiresAt     string `json:"expires_at,omitempty"`
		Redirect      string `json:"redirect,omitempty"`
	}
	payload := response{}
	session := auth.SessionFromContext(r.Context())
	if session != nil && session.Authenticated {
		payload.Authenticated = true
		expiry := kioskSessionExpiry(session)
		if expiry.IsZero() {
			expiry = session.Expires
		}
		if !expiry.IsZero() {
			payload.ExpiresAt = expiry.UTC().Format(time.RFC3339Nano)
		}
	} else if isKioskRequest(r) {
		payload.Redirect = h.kioskLandingPath()
	} else {
		payload.Redirect = BasePath + "/login"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(payload)
}

// defaultRenderQR writes the browser-friendly SVG setup QR. qrencode emits an
// XML declaration and a comment before the svg element; strip them so the SVG
// can be embedded directly in the HTML document.
func defaultRenderQR(w io.Writer, payload string) error {
	var rendered bytes.Buffer
	if err := setupqr.RenderSVG(&rendered, payload); err != nil {
		return err
	}
	svg := rendered.String()
	if index := strings.Index(svg, "<svg"); index >= 0 {
		svg = svg[index:]
	}
	_, err := io.WriteString(w, svg)
	return err
}
