package ui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"bittern.invalid/agent/internal/config"
)

const (
	sessionCookie = "bittern_wizard"
	sessionTTL    = time.Hour
	cameraID      = "camera_1"
)

// NetworkCheck is the setup view of the two appliance links.
type NetworkCheck struct {
	LANAddress string
	LANCarrier bool
	CAMAddress string
	CAMCarrier bool
	Detail     string
}

// StorageCheck is the setup view of the recording drive.
type StorageCheck struct {
	Path    string
	Present bool
	Free    string
	Reserve string
	Detail  string
}

// ChecksProvider supplies the network and storage evidence shown in setup.
// AgentChecks reads the live status document; MockChecks is for previews and
// tests.
type ChecksProvider interface {
	Network(context.Context) NetworkCheck
	Storage(context.Context) StorageCheck
}

// MockChecks returns stable sample data for --ui-mock, previews, and tests.
type MockChecks struct{}

// Network returns the sample link state.
func (MockChecks) Network(context.Context) NetworkCheck {
	return NetworkCheck{
		LANAddress: "192.168.1.50/24",
		LANCarrier: true,
		CAMAddress: "10.77.0.1/24",
		CAMCarrier: true,
		Detail:     "The house LAN has a DHCP address. The camera network has the appliance address 10.77.0.1 and no route to the house LAN.",
	}
}

// Storage returns the sample recording-drive state.
func (MockChecks) Storage(context.Context) StorageCheck {
	return StorageCheck{
		Path:    "/var/lib/bittern/media",
		Present: true,
		Free:    "1 TiB",
		Reserve: "100 GiB",
		Detail:  "The recording drive is separate from the operating system and has room for new recordings.",
	}
}

// ApplyRequest is the configuration the wizard asks the agent to apply.
type ApplyRequest struct {
	ConfigPath  string
	SecretsPath string
	Hostname    string
	LANMode     string
	LANAddress  string
	CAM0Address string
	StoragePath string
	Cameras     []config.Camera
}

// Applier is the write boundary. The production implementation is a stub
// until BIT-011 builds the apply transaction; tests use a fake.
type Applier interface {
	Apply(context.Context, ApplyRequest) error
}

// ErrApplyNotImplemented is returned by StubApplier.
var ErrApplyNotImplemented = errors.New("apply is not implemented")

// StubApplier is the production placeholder. It writes nothing.
type StubApplier struct{}

// Apply always returns ErrApplyNotImplemented.
func (StubApplier) Apply(context.Context, ApplyRequest) error {
	return ErrApplyNotImplemented
}

type cameraForm struct {
	Name           string
	Address        string
	Port           string
	Path           string
	CredentialsRef string
}

type fieldError struct {
	Field   string
	Label   string
	Message string
}

type cameraView struct {
	ID             string
	Name           string
	Address        string
	Port           int
	Path           string
	CredentialsRef string
	Enabled        bool
}

var credentialsRefPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)

func (h *handler) welcome(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	h.render(w, r, http.StatusOK, "welcome", pageData{
		Title:   "Welcome",
		Step:    1,
		Preview: h.preview,
	})
}

func (h *handler) showNetwork(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	h.render(w, r, http.StatusOK, "network", pageData{
		Title:   "Network check",
		Step:    2,
		Preview: h.preview,
		Network: h.checks.Network(r.Context()),
	})
}

func (h *handler) enterNetwork(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	http.Redirect(w, r, BasePath+"/wizard/network", http.StatusSeeOther)
}

func (h *handler) showStorage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	h.render(w, r, http.StatusOK, "storage", pageData{
		Title:   "Storage check",
		Step:    3,
		Preview: h.preview,
		Storage: h.checks.Storage(r.Context()),
	})
}

func (h *handler) enterStorage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	http.Redirect(w, r, BasePath+"/wizard/storage", http.StatusSeeOther)
}

func (h *handler) enterCamera(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	http.Redirect(w, r, BasePath+"/wizard/camera", http.StatusSeeOther)
}

func (h *handler) showCamera(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r)
	if !ok {
		return
	}
	h.render(w, r, http.StatusOK, "camera", pageData{
		Title:   "Add a camera",
		Step:    4,
		Preview: h.preview,
		Form:    formFromCamera(session.Camera),
		Errors:  map[string]string{},
	})
}

func (h *handler) submitCamera(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		h.render(w, r, http.StatusBadRequest, "error", pageData{
			Title:    "The form could not be read",
			Message:  "The camera details did not arrive in a usable form.",
			NextStep: "Return to the camera step, check the fields, and submit the form again.",
		})
		return
	}

	form := cameraForm{
		Name:           r.PostFormValue("name"),
		Address:        r.PostFormValue("address"),
		Port:           r.PostFormValue("rtsp_port"),
		Path:           r.PostFormValue("rtsp_path"),
		CredentialsRef: r.PostFormValue("credentials_ref"),
	}
	camera, validationErrors := form.validate(session.Camera)
	if len(validationErrors) != 0 {
		h.render(w, r, http.StatusUnprocessableEntity, "camera", pageData{
			Title:     "Add a camera",
			Step:      4,
			Preview:   h.preview,
			Form:      form,
			Errors:    validationErrors,
			ErrorList: orderedCameraErrors(validationErrors),
		})
		return
	}

	session.Camera = &camera
	session.Applied = false
	http.Redirect(w, r, BasePath+"/wizard/review", http.StatusSeeOther)
}

func (h *handler) showReview(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r)
	if !ok {
		return
	}
	if session.Camera == nil {
		http.Redirect(w, r, BasePath+"/wizard/camera", http.StatusSeeOther)
		return
	}
	h.render(w, r, http.StatusOK, "review", h.reviewData(r, session))
}

func (h *handler) apply(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r)
	if !ok {
		return
	}
	if session.Camera == nil {
		http.Redirect(w, r, BasePath+"/wizard/camera", http.StatusSeeOther)
		return
	}

	request := h.applyRequest(r, session)
	if err := h.applier.Apply(r.Context(), request); err != nil {
		data := h.reviewData(r, session)
		data.ApplyError = applyFailureMessage(err)
		h.render(w, r, http.StatusOK, "review", data)
		return
	}

	session.Applied = true
	http.Redirect(w, r, BasePath+"/wizard/done", http.StatusSeeOther)
}

func (h *handler) showDone(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r)
	if !ok {
		return
	}
	if !session.Applied {
		http.Redirect(w, r, BasePath+"/wizard/review", http.StatusSeeOther)
		return
	}
	h.render(w, r, http.StatusOK, "done", pageData{
		Title:   "Setup complete",
		Step:    6,
		Preview: h.preview,
	})
}

func (h *handler) cancel(w http.ResponseWriter, r *http.Request) {
	h.sessions.delete(w, r)
	http.Redirect(w, r, BasePath+"/wizard", http.StatusSeeOther)
}

func (h *handler) session(w http.ResponseWriter, r *http.Request) (*wizardSession, bool) {
	session, err := h.sessions.getOrCreate(w, r)
	if err != nil {
		h.render(w, r, http.StatusInternalServerError, "error", pageData{
			Title:    "The setup session could not start",
			Message:  "Bittern could not create a private browser session.",
			NextStep: "Reload this page. If it still fails, restart bitternd and open setup again.",
		})
		return nil, false
	}
	return session, true
}

func (h *handler) reviewData(r *http.Request, session *wizardSession) pageData {
	request := h.applyRequest(r, session)
	return pageData{
		Title:   "Review configuration",
		Step:    5,
		Preview: h.preview,
		Plan:    request,
		Cameras: cameraViews(request.Cameras),
	}
}

func (h *handler) applyRequest(r *http.Request, session *wizardSession) ApplyRequest {
	network := h.checks.Network(r.Context())
	storage := h.checks.Storage(r.Context())
	cameras := make([]config.Camera, 0, 1)
	if session.Camera != nil {
		cameras = append(cameras, *session.Camera)
	}
	return ApplyRequest{
		ConfigPath:  "/etc/bittern/appliance.yaml",
		Hostname:    "bittern",
		LANMode:     "DHCP",
		LANAddress:  network.LANAddress,
		CAM0Address: network.CAMAddress,
		StoragePath: storage.Path,
		Cameras:     cameras,
	}
}

func applyFailureMessage(err error) string {
	if errors.Is(err, ErrApplyNotImplemented) {
		return "apply is not implemented. Nothing on the appliance has changed. The apply pipeline arrives with BIT-011; try again after that update."
	}
	message := err.Error()
	if len(message) > 300 {
		message = message[:300]
	}
	return "The appliance reported: " + message + ". The apply transaction did not commit; a previous generation was restored when one existed. Check the status page, then try again."
}

func formFromCamera(camera *config.Camera) cameraForm {
	if camera == nil {
		return cameraForm{Port: "554", Path: "/"}
	}
	credentials := ""
	if camera.CredentialsRef != nil {
		credentials = *camera.CredentialsRef
	}
	return cameraForm{
		Name:           camera.Name,
		Address:        camera.Address,
		Port:           strconv.Itoa(camera.RTSPPortValue()),
		Path:           camera.RTSPPathValue(),
		CredentialsRef: credentials,
	}
}

func (f cameraForm) validate(existing *config.Camera) (config.Camera, map[string]string) {
	validationErrors := make(map[string]string)
	name := strings.TrimSpace(f.Name)
	address := strings.TrimSpace(f.Address)
	portValue := strings.TrimSpace(f.Port)
	path := strings.TrimSpace(f.Path)
	credentials := strings.TrimSpace(f.CredentialsRef)

	switch {
	case name == "":
		validationErrors["name"] = "Enter a camera name, for example Front door."
	case utf8.RuneCountInString(name) > 64:
		validationErrors["name"] = "Keep the camera name to 64 characters or fewer."
	}

	if address == "" {
		validationErrors["address"] = "Enter the camera IPv4 address, for example 10.77.0.20."
	} else if parsed := net.ParseIP(address); parsed == nil || parsed.To4() == nil {
		validationErrors["address"] = "Enter an IPv4 address such as 10.77.0.20."
	} else if parsed.IsLoopback() || parsed.IsMulticast() || parsed.IsUnspecified() {
		validationErrors["address"] = "Use the camera address on the camera network, not a loopback, multicast, or unspecified address."
	}

	port := 554
	if portValue == "" {
		validationErrors["port"] = "Enter the RTSP port, usually 554."
	} else if parsed, err := strconv.Atoi(portValue); err != nil || parsed < 1 || parsed > 65535 {
		validationErrors["port"] = "Enter a port from 1 to 65535, usually 554."
	} else {
		port = parsed
	}

	switch {
	case path == "":
		validationErrors["path"] = "Enter the RTSP path, beginning with a slash. Use / when the camera has no path."
	case !strings.HasPrefix(path, "/"):
		validationErrors["path"] = "Start the RTSP path with a slash, for example /stream1."
	}

	if credentials != "" && !credentialsRefPattern.MatchString(credentials) {
		validationErrors["credentials_ref"] = "Use lowercase letters, digits, dots, dashes, or underscores, starting with a letter."
	}

	id := cameraID
	if existing != nil && existing.ID != "" {
		id = existing.ID
	}
	camera := config.Camera{
		ID:      id,
		Name:    name,
		Address: address,
	}
	if portValue != "" && len(validationErrors) == 0 {
		camera.RTSPPort = &port
		camera.RTSPPath = &path
	}
	if credentials != "" {
		camera.CredentialsRef = &credentials
	}
	return camera, validationErrors
}

func orderedCameraErrors(validationErrors map[string]string) []fieldError {
	order := []struct {
		field string
		label string
	}{
		{field: "name", label: "Camera name"},
		{field: "address", label: "Camera address"},
		{field: "port", label: "RTSP port"},
		{field: "path", label: "RTSP path"},
		{field: "credentials_ref", label: "Credential key"},
	}
	result := make([]fieldError, 0, len(validationErrors))
	for _, entry := range order {
		if message := validationErrors[entry.field]; message != "" {
			result = append(result, fieldError{
				Field:   entry.field,
				Label:   entry.label,
				Message: message,
			})
		}
	}
	return result
}

func cameraViews(cameras []config.Camera) []cameraView {
	views := make([]cameraView, 0, len(cameras))
	for _, camera := range cameras {
		credentials := ""
		if camera.CredentialsRef != nil {
			credentials = *camera.CredentialsRef
		}
		views = append(views, cameraView{
			ID:             camera.ID,
			Name:           camera.Name,
			Address:        camera.Address,
			Port:           camera.RTSPPortValue(),
			Path:           camera.RTSPPathValue(),
			CredentialsRef: credentials,
			Enabled:        camera.IsEnabled(),
		})
	}
	return views
}

type wizardSession struct {
	token   string
	expires time.Time
	Camera  *config.Camera
	Applied bool
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]*wizardSession
	now      func() time.Time
}

func newSessionStore(now func() time.Time) *sessionStore {
	if now == nil {
		now = time.Now
	}
	return &sessionStore{
		sessions: make(map[string]*wizardSession),
		now:      now,
	}
}

func (s *sessionStore) getOrCreate(w http.ResponseWriter, r *http.Request) (*wizardSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	for token, session := range s.sessions {
		if !session.expires.After(now) {
			delete(s.sessions, token)
		}
	}

	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if session, ok := s.sessions[cookie.Value]; ok {
			session.expires = now.Add(sessionTTL)
			s.setCookie(w, r, session)
			return session, nil
		}
	}

	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	session := &wizardSession{token: token, expires: now.Add(sessionTTL)}
	s.sessions[token] = session
	s.setCookie(w, r, session)
	return session, nil
}

func (s *sessionStore) delete(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		delete(s.sessions, cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     BasePath,
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   true,
	})
}

func (s *sessionStore) setCookie(w http.ResponseWriter, r *http.Request, session *wizardSession) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session.token,
		Path:     BasePath,
		Expires:  session.expires,
		MaxAge:   int(sessionTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   true,
	})
}

func randomToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
