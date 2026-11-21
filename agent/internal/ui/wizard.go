package ui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/discovery"
)

const (
	sessionCookie = "bittern_wizard"
	sessionTTL    = time.Hour
	cameraID      = "camera_1"

	defaultConfigPath = "/etc/bittern/appliance.yaml"
	discoveryTimeout  = 4 * time.Second

	// applyStartGrace is how long the start request waits for an operation
	// that finishes immediately. It keeps a fast apply from flashing the
	// operation page, and never holds the browser for a slow transaction.
	applyStartGrace = 100 * time.Millisecond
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
	// CameraCredentials maps a camera ID to the complete RTSP URL built from
	// the owner-entered username and password. It is held in memory and
	// written to secrets.yaml; it is never rendered or included in
	// appliance.yaml.
	CameraCredentials map[string]string
}

// Applier is the write boundary. The production implementation is a stub
// until BIT-011 builds the apply transaction; tests use a fake.
type Applier interface {
	Apply(context.Context, ApplyRequest) error
}

// OperationApplier runs an apply and exposes the transaction steps as they
// start. AgentApplier implements it; a plain Applier still works and reports
// only the operation start and result.
type OperationApplier interface {
	ApplyWithProgress(context.Context, ApplyRequest, func(apply.StepProgress)) (apply.Result, error)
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
	Name     string
	Address  string
	Port     string
	Path     string
	MAC      string
	Username string
	Password string
}

// candidateChoice is a discovery result with the owner-facing name the camera
// step derives for it. The discovery package stays the source of the camera
// facts; this type only adds presentation.
type candidateChoice struct {
	discovery.Candidate
	Name string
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
	MAC            string
	Reserved       bool
	HasCredentials bool
	Enabled        bool
}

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
	candidates, discoveryError, rateLimited := h.discover(r.Context())
	form := formFromCamera(session.Camera)

	// HTMX sends the current name field with the selected candidate. A name
	// equal to the hidden auto-filled value belongs to Bittern, so a new
	// candidate may replace it; anything else is the owner's and is kept.
	query := r.URL.Query()
	queryName := strings.TrimSpace(query.Get("name"))
	if queryName != "" && queryName != strings.TrimSpace(query.Get("name_auto")) {
		form.Name = queryName
	}
	nameBeforeSelection := strings.TrimSpace(form.Name)
	form = formFromSelectedCandidate(form, candidates, query.Get("selected"))
	choice, hasSelection := selectedCandidate(candidates, query.Get("selected"))
	selectionNotice := ""
	if hasSelection {
		selectionNotice = choice.Name + " at " + choice.Address + " filled the camera form. Change the name if you like, then review the configuration."
	}
	data := pageData{
		Title:                "Add a camera",
		Step:                 4,
		Preview:              h.preview,
		Form:                 form,
		Errors:               map[string]string{},
		Candidates:           candidateChoices(candidates),
		SelectionNotice:      selectionNotice,
		NameAutoFilled:       hasSelection && nameBeforeSelection == "" && strings.TrimSpace(form.Name) == choice.Name,
		DiscoveryError:       discoveryError,
		DiscoveryRateLimited: rateLimited,
		CameraAction:         BasePath + "/wizard/camera",
		DiscoveryAction:      BasePath + "/wizard/camera/discover",
		BackURL:              BasePath + "/wizard/storage",
		BackLabel:            "Back to storage",
	}
	if strings.EqualFold(r.Header.Get("HX-Request"), "true") {
		data.MacOOB = hasSelection
		h.render(w, r, http.StatusOK, "camera-identity-content", data)
		return
	}
	h.render(w, r, http.StatusOK, "camera", data)
}

// refreshDiscovery re-runs discovery after the rate-limit interval. The POST
// redirects so a refresh does not resubmit the form.
func (h *handler) refreshDiscovery(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(w, r); !ok {
		return
	}
	http.Redirect(w, r, BasePath+"/wizard/camera", http.StatusSeeOther)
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
		Name:     r.PostFormValue("name"),
		Address:  r.PostFormValue("address"),
		Port:     r.PostFormValue("rtsp_port"),
		Path:     r.PostFormValue("rtsp_path"),
		MAC:      r.PostFormValue("camera_mac"),
		Username: r.PostFormValue("username"),
		Password: r.PostFormValue("password"),
	}
	// A discovered camera fills the address when the manual field is blank.
	// The MAC comes from the server-side discovery result, never from the
	// browser.
	if strings.TrimSpace(form.Address) == "" {
		form.Address = strings.TrimSpace(r.PostFormValue("candidate"))
	}
	knownMAC := ""
	var candidate discovery.Candidate
	hasCandidate := false
	if h.discovery != nil {
		if found, ok := h.discovery.Lookup(strings.TrimSpace(form.Address)); ok {
			candidate = found
			hasCandidate = true
			knownMAC = found.MAC
		}
	}
	camera, validationErrors := form.validate(session.Camera, h.cam0Pool(), knownMAC)
	if hasCandidate {
		setOptional(&camera.Vendor, candidate.Vendor)
		setOptional(&camera.Model, candidate.Model)
	}
	if len(validationErrors) == 0 {
		credentialURL, credentialErrors := form.credentialURL(camera)
		for field, message := range credentialErrors {
			validationErrors[field] = message
		}
		if len(credentialErrors) == 0 {
			// Keeping the saved credential is allowed only while the camera
			// endpoint is unchanged; a new address needs a new URL.
			if credentialURL == "" && session.CredentialURL != "" && sameCameraEndpoint(session.Camera, &camera) {
				credentialURL = session.CredentialURL
			}
			session.CredentialURL = credentialURL
		}
	}
	if len(validationErrors) != 0 {
		candidates, discoveryError, rateLimited := h.discover(r.Context())
		h.render(w, r, http.StatusUnprocessableEntity, "camera", pageData{
			Title:                "Add a camera",
			Step:                 4,
			Preview:              h.preview,
			Form:                 form,
			Errors:               validationErrors,
			ErrorList:            orderedCameraErrors(validationErrors),
			Candidates:           candidateChoices(candidates),
			DiscoveryError:       discoveryError,
			DiscoveryRateLimited: rateLimited,
			CameraAction:         BasePath + "/wizard/camera",
			DiscoveryAction:      BasePath + "/wizard/camera/discover",
			BackURL:              BasePath + "/wizard/storage",
			BackLabel:            "Back to storage",
		})
		return
	}

	session.Camera = &camera
	session.resetApplied()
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
	_, started, err := h.operations.start(operationKindApply)
	if err != nil {
		h.render(w, r, http.StatusInternalServerError, "error", pageData{
			Title:    "The apply could not start",
			Message:  "Bittern could not record the apply operation, so it did not start the transaction.",
			NextStep: "Open status to check the appliance, then return to review and try again. This request changed nothing.",
		})
		return
	}
	if !started {
		// A second start never queues and never runs beside the first one.
		http.Redirect(w, r, BasePath+"/wizard/apply?busy=1", http.StatusSeeOther)
		return
	}

	go h.runApplyOperation(request, session)

	select {
	case <-h.operations.doneChannel():
		http.Redirect(w, r, h.operationDestination(), http.StatusSeeOther)
	case <-time.After(applyStartGrace):
		// The browser is free before the long work. Reloading this destination
		// shows the same operation.
		http.Redirect(w, r, BasePath+"/wizard/apply", http.StatusSeeOther)
	}
}

// runApplyOperation owns the background apply. It deliberately does not use the
// request context: closing the browser must not cancel the appliance change.
func (h *handler) runApplyOperation(request ApplyRequest, session *wizardSession) {
	ctx := context.Background()
	var (
		result apply.Result
		err    error
	)
	if applier, ok := h.applier.(OperationApplier); ok {
		result, err = applier.ApplyWithProgress(ctx, request, h.operations.progress)
	} else {
		err = h.applier.Apply(ctx, request)
	}
	if err != nil && result.Failure == "" {
		result.Failure = operationFailureMessage(err)
	}

	var snapshots []SnapshotResult
	if err == nil && (result.Status == "" || result.Status == apply.StatusApplied) {
		h.operations.note("Checking the camera picture")
		snapshots = h.snapshotResults(ctx, request.Cameras)
		session.markApplied(snapshots)
	}
	h.operations.finish(result, err, snapshots)
}

func (h *handler) showApplyOperation(w http.ResponseWriter, r *http.Request) {
	record := h.operations.snapshot()
	if record != nil && record.State != operationStateRunning {
		http.Redirect(w, r, h.operationDestination(), http.StatusSeeOther)
		return
	}
	h.render(w, r, http.StatusOK, "operation", pageData{
		Title:                "Applying configuration",
		Step:                 5,
		Preview:              h.preview,
		Operation:            operationView(record, h.now(), r.URL.Query().Get("busy") == "1"),
		OperationFragmentURL: BasePath + "/wizard/apply/fragment",
	})
}

func (h *handler) showApplyOperationFragment(w http.ResponseWriter, r *http.Request) {
	record := h.operations.snapshot()
	if record != nil && record.State != operationStateRunning {
		w.Header().Set("HX-Redirect", h.operationDestination())
		return
	}
	h.render(w, r, http.StatusOK, "operation-panel", pageData{
		Operation: operationView(record, h.now(), false),
	})
}

func (h *handler) showApplyResult(w http.ResponseWriter, r *http.Request) {
	record := h.operations.snapshot()
	if record != nil && record.State == operationStateRunning {
		http.Redirect(w, r, BasePath+"/wizard/apply", http.StatusSeeOther)
		return
	}
	title := "Apply result"
	if record != nil {
		switch record.State {
		case operationStateSucceeded:
			title = "Configuration applied"
		case operationStateRolledBack:
			title = "Previous configuration restored"
		case operationStateFailed:
			title = "Configuration not applied"
		}
	}
	h.render(w, r, http.StatusOK, "operation-result", pageData{
		Title:     title,
		Step:      resultStep(record),
		Preview:   h.preview,
		Operation: operationView(record, h.now(), false),
	})
}

func (h *handler) operationDestination() string {
	return BasePath + "/wizard/result"
}

func resultStep(record *Operation) int {
	if record != nil && record.State == operationStateSucceeded {
		return 6
	}
	return 5
}

func (h *handler) showDone(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r)
	if !ok {
		return
	}
	applied, snapshots := session.appliedResult()
	if !applied {
		http.Redirect(w, r, BasePath+"/wizard/review", http.StatusSeeOther)
		return
	}
	h.render(w, r, http.StatusOK, "done", pageData{
		Title:     "Setup complete",
		Step:      6,
		Preview:   h.preview,
		Snapshots: snapshots,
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
	views := cameraViews(request.Cameras)
	for index := range views {
		if request.CameraCredentials[views[index].ID] != "" {
			views[index].HasCredentials = true
		}
	}
	return pageData{
		Title:   "Review configuration",
		Step:    5,
		Preview: h.preview,
		Plan:    request,
		Cameras: views,
	}
}

func (h *handler) applyRequest(r *http.Request, session *wizardSession) ApplyRequest {
	network := h.checks.Network(r.Context())
	storage := h.checks.Storage(r.Context())
	cameras := make([]config.Camera, 0, 1)
	if session.Camera != nil {
		cameras = append(cameras, *session.Camera)
	}
	credentials := make(map[string]string)
	for _, camera := range cameras {
		if session.Camera != nil && session.Camera.ID == camera.ID && session.CredentialURL != "" {
			credentials[camera.ID] = session.CredentialURL
		}
	}
	return ApplyRequest{
		ConfigPath:        h.configPath(),
		Hostname:          "bittern",
		LANMode:           "DHCP",
		LANAddress:        network.LANAddress,
		CAM0Address:       network.CAMAddress,
		StoragePath:       storage.Path,
		Cameras:           cameras,
		CameraCredentials: credentials,
	}
}

func operationFailureMessage(err error) string {
	if errors.Is(err, ErrApplyNotImplemented) {
		return "Apply is not available in this preview build. Nothing on the appliance has changed."
	}
	message := err.Error()
	if len(message) > 300 {
		message = message[:300]
	}
	return message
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
	mac := ""
	if camera.MAC != nil {
		mac = *camera.MAC
	}
	return cameraForm{
		Name:    camera.Name,
		Address: camera.Address,
		Port:    strconv.Itoa(camera.RTSPPortValue()),
		Path:    camera.RTSPPathValue(),
		MAC:     mac,
	}
}

// formFromSelectedCandidate fills the name, address and hardware address when
// discovery reported that exact address. An unknown query value is ignored, an
// empty reported hardware address stays empty rather than being invented, and
// a name that is already present is never replaced.
func formFromSelectedCandidate(form cameraForm, candidates []discovery.Candidate, selected string) cameraForm {
	choice, ok := selectedCandidate(candidates, selected)
	if !ok {
		return form
	}
	form.Address = choice.Address
	form.MAC = choice.MAC
	if strings.TrimSpace(form.Name) == "" {
		form.Name = choice.Name
	}
	return form
}

func selectedCandidate(candidates []discovery.Candidate, selected string) (candidateChoice, bool) {
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return candidateChoice{}, false
	}
	for index, candidate := range candidates {
		if candidate.Address == selected {
			return candidateChoice{Candidate: candidate, Name: candidateDisplayName(candidate, index)}, true
		}
	}
	return candidateChoice{}, false
}

func candidateChoices(candidates []discovery.Candidate) []candidateChoice {
	choices := make([]candidateChoice, len(candidates))
	for index, candidate := range candidates {
		choices[index] = candidateChoice{Candidate: candidate, Name: candidateDisplayName(candidate, index)}
	}
	return choices
}

// candidateDisplayName uses the vendor and model discovery reported, keeps a
// repeated value once, and falls back to the candidate's position in the list.
// The form caps a camera name at 64 characters, so the derived name does too.
func candidateDisplayName(candidate discovery.Candidate, index int) string {
	parts := make([]string, 0, 2)
	for _, value := range []string{candidate.Vendor, candidate.Model} {
		value = strings.Join(strings.Fields(value), " ")
		if value == "" {
			continue
		}
		repeated := false
		for _, part := range parts {
			if strings.EqualFold(part, value) {
				repeated = true
				break
			}
		}
		if !repeated {
			parts = append(parts, value)
		}
	}
	name := strings.Join(parts, " ")
	if name == "" {
		name = "Camera " + strconv.Itoa(index+1)
	}
	runes := []rune(name)
	if len(runes) > 64 {
		name = strings.TrimSpace(string(runes[:64]))
	}
	return name
}

func (f cameraForm) validate(existing *config.Camera, pool *cam0PoolRange, knownMAC string) (config.Camera, map[string]string) {
	validationErrors := make(map[string]string)
	name := strings.TrimSpace(f.Name)
	address := strings.TrimSpace(f.Address)
	portValue := strings.TrimSpace(f.Port)
	path := strings.TrimSpace(f.Path)
	manualMAC := strings.ToLower(strings.TrimSpace(f.MAC))
	if knownMAC == "" && manualMAC != "" {
		if parsed, err := net.ParseMAC(manualMAC); err != nil || len(parsed) != 6 {
			validationErrors["mac"] = "Enter a MAC address such as aa:bb:cc:dd:ee:50, or leave this blank to use discovery."
		} else {
			knownMAC = parsed.String()
		}
	}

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

	id := cameraID
	camera := config.Camera{ID: id}
	if existing != nil {
		camera = *existing
		if existing.ID != "" {
			id = existing.ID
			camera.ID = id
		}
	}
	camera.Name = name
	camera.Address = address
	addressChanged := existing == nil || existing.Address != address
	if addressChanged {
		camera.MAC = nil
	}
	if portValue != "" && len(validationErrors) == 0 {
		camera.RTSPPort = &port
		camera.RTSPPath = &path
	}
	if pool != nil && len(validationErrors) == 0 {
		if parsed, err := netip.ParseAddr(address); err == nil && pool.contains(parsed) {
			if knownMAC == "" {
				validationErrors["address"] = "This address is inside the DHCP pool, so Bittern needs its MAC for a reservation. Enter the camera MAC in advanced stream settings, choose a discovered camera, or use a static address outside the pool."
			} else {
				mac := strings.ToLower(strings.TrimSpace(knownMAC))
				camera.MAC = &mac
			}
		}
	}
	return camera, validationErrors
}

// credentialURL builds the secret value from the two fields the owner typed.
// Both fields must be present together; blank means no new credential and an
// existing one is kept when the endpoint did not move.
func (f cameraForm) credentialURL(camera config.Camera) (string, map[string]string) {
	username := strings.TrimSpace(f.Username)
	password := f.Password
	validationErrors := make(map[string]string)
	switch {
	case username == "" && password != "":
		validationErrors["username"] = "Enter the camera username that goes with this password."
	case username != "" && password == "":
		validationErrors["password"] = "Enter the camera password that goes with this username."
	}
	if strings.ContainsAny(username, "\r\n") || strings.ContainsAny(password, "\r\n") {
		validationErrors["password"] = "The username and password must not contain a line break."
	}
	if utf8.RuneCountInString(username) > 128 {
		validationErrors["username"] = "Keep the camera username to 128 characters or fewer."
	}
	if utf8.RuneCountInString(password) > 256 {
		validationErrors["password"] = "Keep the camera password to 256 characters or fewer."
	}
	if len(validationErrors) != 0 || (username == "" && password == "") {
		return "", validationErrors
	}
	return cameraCredentialURL(camera.Address, camera.RTSPPortValue(), camera.RTSPPathValue(), username, password), nil
}

func sameCameraEndpoint(left, right *config.Camera) bool {
	if left == nil || right == nil {
		return false
	}
	return left.Address == right.Address &&
		left.RTSPPortValue() == right.RTSPPortValue() &&
		left.RTSPPathValue() == right.RTSPPathValue()
}

// cam0PoolRange is the dynamic DHCP pool used to decide whether the wizard
// must write a reservation for the selected address.
type cam0PoolRange struct {
	start netip.Addr
	end   netip.Addr
}

func (p cam0PoolRange) contains(address netip.Addr) bool {
	return address.Is4() && !address.Less(p.start) && !p.end.Less(address)
}

// cam0Pool reads the pool from appliance.yaml. A missing or invalid file
// leaves the check off; the apply transaction still rejects an unreserved
// in-pool address.
func (h *handler) cam0Pool() *cam0PoolRange {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		return nil
	}
	start, startErr := netip.ParseAddr(cfg.Network.CAM0.DHCP.PoolStart)
	end, endErr := netip.ParseAddr(cfg.Network.CAM0.DHCP.PoolEnd)
	if startErr != nil || endErr != nil || !start.Is4() || !end.Is4() || end.Less(start) {
		return nil
	}
	return &cam0PoolRange{start: start, end: end}
}

func (h *handler) configPath() string {
	if strings.TrimSpace(h.configFile) != "" {
		return h.configFile
	}
	return defaultConfigPath
}

// discover runs one bounded pass and turns a failure into a sentence the
// manual fallback can sit beside. Discovery never blocks the wizard longer
// than discoveryTimeout.
func (h *handler) discover(ctx context.Context) ([]discovery.Candidate, string, bool) {
	if h.discovery == nil {
		return nil, "", false
	}
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	result, err := h.discovery.Discover(ctx)
	if err != nil {
		return nil, "Discovery on cam0 did not finish: " + err.Error() + ". You can still enter the camera address by hand.", false
	}
	return result.Candidates, "", result.RateLimited
}

// snapshotResults asks Frigate for a picture from every applied camera. A
// failure is displayed, not hidden, but it does not undo a committed apply.
func (h *handler) snapshotResults(ctx context.Context, cameras []config.Camera) []SnapshotResult {
	if h.snapshot == nil {
		return nil
	}
	results := make([]SnapshotResult, 0, len(cameras))
	for _, camera := range cameras {
		if !camera.IsEnabled() {
			continue
		}
		h.markCameraSeen(camera.ID)
		results = append(results, h.recordSnapshot(ctx, camera))
	}
	return results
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
		{field: "mac", label: "Camera MAC"},
		{field: "username", label: "Camera username"},
		{field: "password", label: "Camera password"},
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
		mac := ""
		if camera.MAC != nil {
			mac = *camera.MAC
		}
		views = append(views, cameraView{
			ID:             camera.ID,
			Name:           camera.Name,
			Address:        camera.Address,
			Port:           camera.RTSPPortValue(),
			Path:           camera.RTSPPathValue(),
			MAC:            mac,
			Reserved:       mac != "",
			HasCredentials: camera.CredentialsRef != nil && strings.TrimSpace(*camera.CredentialsRef) != "",
			Enabled:        camera.IsEnabled(),
		})
	}
	return views
}

type wizardSession struct {
	mu            sync.Mutex
	token         string
	expires       time.Time
	Camera        *config.Camera
	CredentialURL string
	Applied       bool
	Snapshots     []SnapshotResult
}

func (s *wizardSession) resetApplied() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Applied = false
	s.Snapshots = nil
}

func (s *wizardSession) markApplied(snapshots []SnapshotResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Applied = true
	s.Snapshots = append([]SnapshotResult(nil), snapshots...)
}

func (s *wizardSession) appliedResult() (bool, []SnapshotResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Applied, append([]SnapshotResult(nil), s.Snapshots...)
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
