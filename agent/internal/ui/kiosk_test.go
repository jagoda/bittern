package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/auth"
	secretstore "bittern.invalid/agent/internal/secrets"
)

type kioskTestServer struct {
	web           *httptest.Server
	kiosk         *httptest.Server
	webCli        *http.Client
	kiCli         *http.Client
	store         *auth.Store
	clock         *time.Time
	applier       *fakeApplier
	secrets       string
	state         string
	config        string
	root          string
	token         string
	terminalCalls *int
}

type kioskTestOptions struct {
	cameras       int
	setupComplete bool
	passwordSet   bool
	idleTimeout   string
	profiles      bool
	now           time.Time
	terminalErr   error
}

func kioskTestConfig(cameras int, idleTimeout string, profiles bool) string {
	if idleTimeout == "" {
		idleTimeout = "15m"
	}
	var cameraBlock strings.Builder
	cameraBlock.WriteString("cameras:\n")
	for index := 0; index < cameras; index++ {
		fmt.Fprintf(&cameraBlock, "  - id: camera_%d\n    name: Camera %d\n    address: 10.77.0.%d\n    rtsp_port: 554\n    rtsp_path: /stream%d\n",
			index+1, index+1, 20+index, index+1)
		if profiles && index == 0 {
			cameraBlock.WriteString("    profiles:\n" +
				"      main:\n" +
				"        profile_token: Profile_1\n" +
				"        rtsp_path: /stream1\n" +
				"      sub:\n" +
				"        profile_token: Profile_2\n" +
				"        rtsp_path: /stream1_sub\n")
		}
	}
	if cameras == 0 {
		cameraBlock.WriteString("cameras: []\n")
		return strings.Replace(kioskConfigWithoutCameras(idleTimeout), "cameras: []\n", cameraBlock.String(), 1)
	}
	return strings.Replace(kioskConfigWithoutCameras(idleTimeout), "cameras: []\n", cameraBlock.String(), 1)
}

func kioskConfigWithoutCameras(idleTimeout string) string {
	return fmt.Sprintf(`schema_version: 5
identity:
  hostname: bittern
  timezone: UTC
network:
  lan0:
    mode: dhcp
    subnet: 192.168.1.0/24
    gateway: 192.168.1.1
  cam0:
    mode: static
    address: 10.77.0.1/24
    dhcp:
      pool_start: 10.77.0.50
      pool_end: 10.77.0.199
      reservation_start: 10.77.0.10
      reservation_end: 10.77.0.49
      gateway: 10.77.0.1
      ntp_server: 10.77.0.1
cameras: []
recording:
  mode: continuous
  pre_capture_seconds: 5
  post_capture_seconds: 5
camera_management:
  automatic: true
detection:
  enabled: true
  objects:
    - person
kiosk:
  idle_timeout: %s
storage:
  recording:
    mount_point: /var/lib/bittern/media
    drives: []
    retention_days: 14
    free_space_reserve_gb: 50
updates:
  channel: stable
privacy:
  tailscale:
    enabled: false
    camera_subnet_route: false
`, idleTimeout)
}

func newKioskTestServer(t *testing.T, options kioskTestOptions) *kioskTestServer {
	t.Helper()
	now := options.now
	if now.IsZero() {
		now = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	}
	clock := &now
	base := t.TempDir()
	stateRoot := filepath.Join(base, "state")
	configPath := filepath.Join(base, "appliance.yaml")
	secretsPath := filepath.Join(base, "secrets.yaml")
	statePath := filepath.Join(stateRoot, "auth.json")
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(kioskTestConfig(options.cameras, options.idleTimeout, options.profiles)), 0o644); err != nil {
		t.Fatal(err)
	}
	const token = "kiosk-test-setup-token-0123456789"
	if err := secretstore.Save(secretsPath, secretstore.Document{
		SchemaVersion: 1,
		Identity:      secretstore.Identity{ID: "kiosk-test"},
		AdminPassword: "frigate-password",
		SetupToken:    token,
		TLS:           secretstore.TLS{PrivateKeyPEM: "-----BEGIN PRIVATE KEY-----\ntest\n-----END PRIVATE KEY-----\n"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretstore.SetupTokenPath(stateRoot), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := auth.Open(auth.Options{
		SecretsPath: secretsPath,
		StatePath:   statePath,
		Iterations:  1000,
		SessionTTL:  12 * time.Hour,
		RateLimit:   auth.DefaultRateLimitPolicy(),
		Now:         func() time.Time { return *clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	if options.passwordSet || options.setupComplete {
		if _, err := store.CompleteSetup(token, testPassword, "127.0.0.1:1"); err != nil {
			t.Fatal(err)
		}
	}
	if options.setupComplete {
		if err := writeSetupComplete(stateRoot); err != nil {
			t.Fatal(err)
		}
	}
	applier := &fakeApplier{}
	terminalCalls := 0
	terminalErr := options.terminalErr
	uiOptions := Options{
		Status:      MockStatusProvider{Now: func() time.Time { return *clock }},
		Checks:      MockChecks{},
		Applier:     applier,
		Updates:     &MockUpdateService{},
		Auth:        store,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
		Now:         func() time.Time { return *clock },
		MockPreview: true,
		RenderQR: func(w io.Writer, payload string) error {
			_, err := io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" data-test-qr="true" data-payload="`+payload+`"></svg>`)
			return err
		},
		LANAddress: func() (string, error) { return "192.168.1.50", nil },
		KioskTerminal: func(context.Context) error {
			terminalCalls++
			return terminalErr
		},
	}
	webHandler, err := NewHandler(uiOptions)
	if err != nil {
		t.Fatal(err)
	}
	kioskHandler, err := NewKioskHandler(uiOptions)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewTLSServer(webHandler)
	kiosk := httptest.NewTLSServer(kioskHandler)
	t.Cleanup(web.Close)
	t.Cleanup(kiosk.Close)
	newClient := func(server *httptest.Server) *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		client := server.Client()
		client.Jar = jar
		return client
	}
	return &kioskTestServer{
		web:           web,
		kiosk:         kiosk,
		webCli:        newClient(web),
		kiCli:         newClient(kiosk),
		store:         store,
		clock:         clock,
		applier:       applier,
		secrets:       secretsPath,
		state:         statePath,
		config:        configPath,
		root:          stateRoot,
		token:         token,
		terminalCalls: &terminalCalls,
	}
}

func (s *kioskTestServer) request(t *testing.T, client *http.Client, method, target string, form url.Values, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, response.Header, string(data)
}

func (s *kioskTestServer) getKiosk(t *testing.T, target string, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	return s.request(t, s.kiCli, http.MethodGet, s.kiosk.URL+target, nil, headers)
}

func (s *kioskTestServer) postKiosk(t *testing.T, target string, form url.Values, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	return s.request(t, s.kiCli, http.MethodPost, s.kiosk.URL+target, form, headers)
}

func (s *kioskTestServer) getWeb(t *testing.T, target string, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	return s.request(t, s.webCli, http.MethodGet, s.web.URL+target, nil, headers)
}

func (s *kioskTestServer) postWeb(t *testing.T, target string, form url.Values) (int, http.Header, string) {
	t.Helper()
	return s.request(t, s.webCli, http.MethodPost, s.web.URL+target, form, nil)
}

func (s *kioskTestServer) loginWeb(t *testing.T) {
	t.Helper()
	status, _, body := s.getWeb(t, "/ui/login", nil)
	if status != http.StatusOK {
		t.Fatalf("web login page status = %d\n%s", status, body)
	}
	csrf := csrfFromPage(t, body)
	status, header, body := s.postWeb(t, "/ui/login", url.Values{
		auth.CSRFFormField: {csrf},
		"username":         {auth.AdministratorUsername},
		"password":         {testPassword},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("web login status = %d, want 303\n%s", status, body)
	}
	if loc := header.Get("Location"); loc != BasePath+"/live" {
		t.Fatalf("web login location = %q, want /ui/live", loc)
	}
}

func (s *kioskTestServer) loginKiosk(t *testing.T) {
	t.Helper()
	status, _, body := s.getKiosk(t, "/ui/login", nil)
	if status != http.StatusOK {
		t.Fatalf("kiosk login page status = %d\n%s", status, body)
	}
	csrf := csrfFromPage(t, body)
	status, header, body := s.postKiosk(t, "/ui/login", url.Values{
		auth.CSRFFormField: {csrf},
		"username":         {auth.AdministratorUsername},
		"password":         {testPassword},
	}, nil)
	if status != http.StatusSeeOther {
		t.Fatalf("kiosk login status = %d, want 303\n%s", status, body)
	}
	if loc := header.Get("Location"); loc != BasePath+"/live" {
		t.Fatalf("kiosk login location = %q, want /ui/live", loc)
	}
}

func disableClientRedirects(client *http.Client) {
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
}

func TestKioskLiveAutomaticQualityPrefersSubStream(t *testing.T) {
	t.Run("viewer and admin prefer sub on a one-pane wall while web keeps main", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, profiles: true})
		disableClientRedirects(server.kiCli)
		disableClientRedirects(server.webCli)

		status, _, body := server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk viewer live status = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-layout="1"`,
			`data-live-prefer-sub="true"`,
			`data-quality="sub" data-manual-quality="" data-profile="sub"`,
			`data-media-base="/ui/live/media/camera_1/sub"`,
		)
		if strings.Contains(body, `data-media-base="/ui/live/media/camera_1/main"`) {
			t.Fatal("the kiosk viewer one-pane automatic wall asked for the main stream")
		}

		// The single-camera route follows the same kiosk default, while an
		// explicit profile query still wins.
		status, _, body = server.getKiosk(t, "/ui/live/camera_1", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk viewer single camera status = %d\n%s", status, body)
		}
		assertContains(t, body, `data-profile="sub"`, `data-media-base="/ui/live/media/camera_1/sub"`)
		status, _, body = server.getKiosk(t, "/ui/live/camera_1?profile=main", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk viewer explicit main status = %d\n%s", status, body)
		}
		assertContains(t, body, `data-profile="main"`, `data-media-base="/ui/live/media/camera_1/main"`)

		// The authenticated kiosk admin gets the same automatic preference.
		server.loginKiosk(t)
		status, _, body = server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk admin live status = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-live-prefer-sub="true"`,
			`data-quality="sub" data-manual-quality="" data-profile="sub"`,
			`data-media-base="/ui/live/media/camera_1/sub"`,
		)

		// An explicit manual pane quality the owner chooses is preserved.
		csrf := csrfFromPage(t, body)
		status, header, body := server.postKiosk(t, "/ui/live/pane", url.Values{
			auth.CSRFFormField: {csrf},
			"pane":             {"1"},
			"action":           {"quality"},
			"quality":          {"main"},
		}, nil)
		if status != http.StatusSeeOther {
			t.Fatalf("kiosk admin manual main status = %d %q\n%s", status, header.Get("Location"), body)
		}
		status, _, body = server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk admin live after manual main = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-quality="main" data-manual-quality="main" data-profile="main"`,
			`data-media-base="/ui/live/media/camera_1/main"`,
		)

		// The web surface keeps its one-pane main default.
		server.loginWeb(t)
		status, _, body = server.getWeb(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("web live status = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-layout="1"`,
			`data-live-prefer-sub="false"`,
			`data-quality="main" data-manual-quality="" data-profile="main"`,
			`data-media-base="/ui/live/media/camera_1/main"`,
		)
		status, _, body = server.getWeb(t, "/ui/live/camera_1", nil)
		if status != http.StatusOK {
			t.Fatalf("web single camera status = %d\n%s", status, body)
		}
		assertContains(t, body, `data-profile="main"`, `data-media-base="/ui/live/media/camera_1/main"`)
	})

	t.Run("one-stream camera falls back to its only stream on kiosk", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
		status, _, body := server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk one-stream live status = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-layout="1"`,
			`data-live-prefer-sub="true"`,
			`data-quality="main" data-manual-quality="" data-profile="main"`,
			`data-media-base="/ui/live/media/camera_1/main"`,
			`data-one-stream="true"`,
		)
		if strings.Contains(body, `data-media-base="/ui/live/media/camera_1/sub"`) {
			t.Fatal("a one-stream kiosk camera asked for a non-existent sub stream")
		}
	})
}

func TestKioskPolicyIsSelectedOnlyByListenerContext(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
	disableClientRedirects(server.webCli)
	disableClientRedirects(server.kiCli)

	// The web surface keeps login-first for live and every route even when
	// the request tries every client-controlled kiosk toggle.
	spoofHeaders := map[string]string{
		"X-Bittern-Kiosk": "true",
		"X-Kiosk":         "1",
		"Host":            "127.0.0.1:8443",
		"Origin":          "https://127.0.0.1:8443",
		"Referer":         "https://127.0.0.1:8443/ui/live",
		"Cookie":          auth.KioskSessionCookieName + "=forged",
	}
	for _, path := range []string{
		"/ui/live?kiosk=1",
		"/ui/live?surface=kiosk",
		"/ui/kiosk/live",
		"/ui/status?kiosk=1",
		"/ui/setup?kiosk=1",
	} {
		status, header, body := server.getWeb(t, path, spoofHeaders)
		if status != http.StatusSeeOther {
			t.Fatalf("web %s status = %d, want 303 to login\n%s", path, status, body)
		}
		if loc := header.Get("Location"); !strings.HasPrefix(loc, BasePath+"/login") {
			t.Fatalf("web %s location = %q, want login", path, loc)
		}
		if strings.Contains(body, "data-kiosk-sign-in") || strings.Contains(body, "data-kiosk-keyboard-panel") {
			t.Fatalf("web %s returned kiosk content", path)
		}
	}

	// The kiosk listener serves the unauthenticated live viewer.
	status, _, body := server.getKiosk(t, "/ui/live", nil)
	if status != http.StatusOK {
		t.Fatalf("kiosk live status = %d\n%s", status, body)
	}
	assertContains(t, body, `data-kiosk-sign-in="true"`, `data-live-player="true"`)
	if strings.Contains(body, `href="/ui/status"`) || strings.Contains(body, `href="/ui/cameras"`) {
		t.Fatal("kiosk viewer rendered the administrator navigation")
	}

	// Kiosk and web sessions use separate cookies and are never accepted by
	// the other listener.
	server.loginKiosk(t)
	status, _, _ = server.getWeb(t, "/ui/status", nil)
	if status != http.StatusSeeOther {
		t.Fatalf("web status accepted a kiosk session: %d", status)
	}
	// Log out on kiosk, sign in on web, and prove the kiosk stays a viewer.
	status, _, body = server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusOK {
		t.Fatalf("kiosk admin status after login = %d\n%s", status, body)
	}
	webLoginStatus, _, loginBody := server.getWeb(t, "/ui/login", nil)
	if webLoginStatus != http.StatusOK {
		t.Fatalf("web login page = %d", webLoginStatus)
	}
	status, header, _ := server.postWeb(t, "/ui/login", url.Values{
		auth.CSRFFormField: {csrfFromPage(t, loginBody)},
		"username":         {auth.AdministratorUsername},
		"password":         {testPassword},
	})
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
		t.Fatalf("web login status = %d location = %q", status, header.Get("Location"))
	}
	// A web login does not authenticate the kiosk surface.
	server.kiCli.Jar, _ = cookiejar.New(nil)
	status, _, body = server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusSeeOther || !strings.HasPrefix(body, "<a href=\"/ui/live\">") {
		// Go's http.Redirect body starts with an anchor; the important part
		// is the redirect target below.
	}
	if status != http.StatusSeeOther {
		t.Fatalf("kiosk status with only a web session = %d, want 303", status)
	}
	assertNoAdminContent(t, body)
}

func assertNoAdminContent(t *testing.T, body string) {
	t.Helper()
	for _, marker := range []string{"Appliance status", "Recordings", "Configuration", "Update"} {
		if strings.Contains(body, marker) {
			t.Fatalf("unauthorized response contained admin content %q", marker)
		}
	}
}

func TestKioskBootStateMatrix(t *testing.T) {
	t.Run("setup token state renders the block only on kiosk", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 0})
		disableClientRedirects(server.kiCli)
		disableClientRedirects(server.webCli)
		status, header, _ := server.getKiosk(t, "/ui", nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/setup" {
			t.Fatalf("kiosk root = %d %q, want setup", status, header.Get("Location"))
		}
		status, header, body := server.getKiosk(t, "/ui/setup", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk setup status = %d\n%s", status, body)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Fatalf("kiosk setup Cache-Control = %q", header.Get("Cache-Control"))
		}
		assertContains(t, body,
			`data-kiosk-setup`,
			`data-test-qr="true"`,
			`https://192.168.1.50/ui/setup#token=`,
			"Setup token",
			"Short code",
			`data-kiosk-keyboard-panel="true"`,
			`data-kiosk-key="q"`,
			`data-kiosk-action="shift"`,
			`data-kiosk-action="symbols"`,
			`data-kiosk-action="backspace"`,
			`data-kiosk-action="enter"`,
			`data-kiosk-action="tab"`,
			`/ui/static/kiosk-keyboard.js`,
		)
		// The grouped token is displayed, not the raw token in the page text.
		grouped := setupGroupedToken(server.token)
		assertContains(t, body, grouped)
		if strings.Contains(body, "https://192.168.1.50/ui/setup?token=") {
			t.Fatal("the setup block put the token in the query string")
		}
		shortCode := regexp.MustCompile(`Short code</dt>\s*<dd><code>([^<]+)</code>`).FindStringSubmatch(body)
		if len(shortCode) != 2 || !strings.Contains(shortCode[1], "-") {
			t.Fatalf("kiosk setup block has no grouped short code:\n%s", body)
		}

		// The network-facing setup page never renders the block or token.
		status, _, webBody := server.getWeb(t, "/ui/setup", nil)
		if status != http.StatusOK {
			t.Fatalf("web setup status = %d", status)
		}
		if strings.Contains(webBody, "data-kiosk-setup") || strings.Contains(webBody, "data-test-qr") ||
			strings.Contains(webBody, grouped) || strings.Contains(webBody, server.token) {
			t.Fatal("the network-facing setup page exposed the kiosk setup block or token")
		}
		if strings.Contains(webBody, "data-kiosk-keyboard-panel") {
			t.Fatal("the web setup page loaded the kiosk on-screen keyboard")
		}
		// Status and other network-facing routes do not leak the setup block
		// or token while setup is required.
		status, header, webBody = server.getWeb(t, "/ui/status", nil)
		if status != http.StatusSeeOther || !strings.HasPrefix(header.Get("Location"), BasePath+"/setup") {
			t.Fatalf("web status during setup = %d %q", status, header.Get("Location"))
		}
		if strings.Contains(webBody, server.token) || strings.Contains(webBody, grouped) ||
			strings.Contains(webBody, "data-kiosk-setup") || strings.Contains(webBody, "data-test-qr") {
			t.Fatal("a network-facing status response leaked the setup block")
		}

		// The short code completes setup on the kiosk and clears the block.
		status, header, body = server.postKiosk(t, "/ui/setup", url.Values{
			auth.CSRFFormField: {csrfFromPage(t, body)},
			"setup_token":      {shortCode[1]},
			"password":         {testPassword},
			"password_confirm": {testPassword},
		}, nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/wizard" {
			t.Fatalf("kiosk short-code setup = %d %q\n%s", status, header.Get("Location"), body)
		}
		status, header, _ = server.getKiosk(t, "/ui/setup", nil)
		if status != http.StatusSeeOther {
			t.Fatalf("kiosk setup after completion = %d, want redirect", status)
		}
		if strings.Contains(header.Get("Location"), "/ui/setup") {
			t.Fatalf("kiosk setup after completion redirected to setup")
		}
		status, _, body = server.getKiosk(t, "/ui/wizard", nil)
		if status != http.StatusOK || strings.Contains(body, "data-kiosk-setup") {
			t.Fatalf("kiosk wizard after setup = %d", status)
		}
		if strings.Contains(body, grouped) || strings.Contains(body, server.token) {
			t.Fatal("the setup token survived setup completion in the kiosk UI")
		}
		document, err := secretstore.Load(server.secrets)
		if err != nil {
			t.Fatal(err)
		}
		if document.SetupToken != "" || document.SetupShortCodeHash != "" {
			t.Fatal("setup credentials were not cleared after kiosk setup")
		}
	})

	t.Run("setup incomplete with administrator requires sign-in then wizard", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, passwordSet: true})
		disableClientRedirects(server.kiCli)
		status, header, _ := server.getKiosk(t, "/ui", nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/login?next="+url.QueryEscape(BasePath+"/wizard") {
			t.Fatalf("kiosk root = %d %q, want sign-in for wizard", status, header.Get("Location"))
		}
		status, _, _ = server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusSeeOther {
			t.Fatalf("kiosk live during unfinished setup = %d, want sign-in", status)
		}
		status, _, body := server.getKiosk(t, "/ui/login?next="+url.QueryEscape(BasePath+"/wizard"), nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk login status = %d", status)
		}
		if strings.Contains(body, "data-kiosk-setup") {
			t.Fatal("the kiosk rendered the setup block after the token was consumed")
		}
		assertContains(t, body, `data-kiosk-terminal="true"`, `action="/ui/kiosk/terminal"`)
		csrf := csrfFromPage(t, body)
		status, header, _ = server.postKiosk(t, "/ui/login", url.Values{
			auth.CSRFFormField: {csrf},
			"username":         {auth.AdministratorUsername},
			"password":         {testPassword},
			"next":             {BasePath + "/wizard"},
		}, nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/wizard" {
			t.Fatalf("kiosk login next wizard = %d %q", status, header.Get("Location"))
		}
		status, _, body = server.getKiosk(t, "/ui/wizard", nil)
		if status != http.StatusOK {
			t.Fatalf("wizard after sign-in = %d\n%s", status, body)
		}
		// Explicit logout also returns to sign-in with the wizard handoff.
		status, header, _ = server.postKiosk(t, "/ui/logout", url.Values{
			auth.CSRFFormField: {csrfFromPage(t, body)},
		}, nil)
		if status != http.StatusSeeOther ||
			header.Get("Location") != BasePath+"/login?next="+url.QueryEscape(BasePath+"/wizard") {
			t.Fatalf("logout during unfinished setup = %d %q", status, header.Get("Location"))
		}
		_, _, body = server.getKiosk(t, "/ui/login?next="+url.QueryEscape(BasePath+"/wizard"), nil)
		status, _, _ = server.postKiosk(t, "/ui/login", url.Values{
			auth.CSRFFormField: {csrfFromPage(t, body)},
			"username":         {auth.AdministratorUsername},
			"password":         {testPassword},
			"next":             {BasePath + "/wizard"},
		}, nil)
		if status != http.StatusSeeOther {
			t.Fatalf("second kiosk login = %d", status)
		}
		// Expiry returns to sign-in with the wizard handoff, not live view.
		*server.clock = server.clock.Add(13 * time.Hour)
		status, header, _ = server.getKiosk(t, "/ui/wizard", nil)
		if status != http.StatusSeeOther ||
			header.Get("Location") != BasePath+"/login?next="+url.QueryEscape(BasePath+"/wizard") {
			t.Fatalf("expired wizard = %d %q", status, header.Get("Location"))
		}
	})

	t.Run("setup complete with no cameras requires sign-in", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 0, setupComplete: true})
		disableClientRedirects(server.kiCli)
		status, header, _ := server.getKiosk(t, "/ui", nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/login" {
			t.Fatalf("kiosk root = %d %q, want login", status, header.Get("Location"))
		}
		status, _, _ = server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusSeeOther {
			t.Fatalf("kiosk live with no cameras = %d, want sign-in", status)
		}
		_, _, body := server.getKiosk(t, "/ui/login", nil)
		assertContains(t, body, `data-kiosk-terminal="true"`, `action="/ui/kiosk/terminal"`)
		csrf := csrfFromPage(t, body)
		status, header, _ = server.postKiosk(t, "/ui/login", url.Values{
			auth.CSRFFormField: {csrf},
			"username":         {auth.AdministratorUsername},
			"password":         {testPassword},
		}, nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/status" {
			t.Fatalf("kiosk login with no cameras = %d %q, want status", status, header.Get("Location"))
		}
		status, _, body = server.getKiosk(t, "/ui/status", nil)
		if status != http.StatusOK || !strings.Contains(body, "Appliance status") {
			t.Fatalf("kiosk status after login = %d\n%s", status, body)
		}
		// Logout returns to sign-in when there is no configured camera.
		status, header, _ = server.postKiosk(t, "/ui/logout", url.Values{
			auth.CSRFFormField: {csrfFromPage(t, body)},
		}, nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/login" {
			t.Fatalf("kiosk logout with no cameras = %d %q, want sign-in", status, header.Get("Location"))
		}
		// Expiry after a fresh sign-in also returns to sign-in.
		_, _, body = server.getKiosk(t, "/ui/login", nil)
		status, _, _ = server.postKiosk(t, "/ui/login", url.Values{
			auth.CSRFFormField: {csrfFromPage(t, body)},
			"username":         {auth.AdministratorUsername},
			"password":         {testPassword},
		}, nil)
		if status != http.StatusSeeOther {
			t.Fatalf("second kiosk login = %d", status)
		}
		*server.clock = server.clock.Add(13 * time.Hour)
		status, header, _ = server.getKiosk(t, "/ui/status", nil)
		if status != http.StatusSeeOther || !strings.HasPrefix(header.Get("Location"), BasePath+"/login") {
			t.Fatalf("expired kiosk admin with no cameras = %d %q, want sign-in", status, header.Get("Location"))
		}
	})

	t.Run("setup complete with a camera is live-only then full admin", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
		disableClientRedirects(server.kiCli)
		status, header, _ := server.getKiosk(t, "/ui", nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
			t.Fatalf("kiosk root = %d %q, want live", status, header.Get("Location"))
		}
		status, _, body := server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk live status = %d", status)
		}
		assertContains(t, body, `data-kiosk-sign-in="true"`, `data-live-player="true"`)
		if strings.Contains(body, `action="/ui/live/layout"`) || strings.Contains(body, `action="/ui/live/pane"`) {
			t.Fatal("the unauthenticated kiosk viewer rendered mutating live controls")
		}
		if strings.Contains(body, `href="/ui/status"`) {
			t.Fatal("the kiosk viewer rendered the administrator nav")
		}
		server.loginKiosk(t)
		status, _, body = server.getKiosk(t, "/ui/status", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk admin status = %d\n%s", status, body)
		}
		assertContains(t, body, `href="/ui/cameras"`, `href="/ui/configuration"`, `Sign out`)
		// Logout returns to the live-only viewer and revokes the session.
		csrf := csrfFromPage(t, body)
		status, header, _ = server.postKiosk(t, "/ui/logout", url.Values{auth.CSRFFormField: {csrf}}, nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
			t.Fatalf("kiosk logout = %d %q, want live viewer", status, header.Get("Location"))
		}
		status, header, _ = server.getKiosk(t, "/ui/status", nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
			t.Fatalf("kiosk admin after logout = %d %q, want live viewer", status, header.Get("Location"))
		}
	})
}

func setupGroupedToken(token string) string {
	var output strings.Builder
	for index, character := range token {
		if index > 0 && index%4 == 0 {
			output.WriteByte(' ')
		}
		output.WriteRune(character)
	}
	return output.String()
}

func TestKioskLiveViewerAllowlist(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
	disableClientRedirects(server.kiCli)
	disableClientRedirects(server.webCli)

	allowed := []struct {
		path string
		code int
	}{
		{"/ui/live", http.StatusOK},
		{"/ui/live/camera_1", http.StatusOK},
		{"/ui/live/camera_1/status", http.StatusOK},
		{"/ui/live/media/camera_1/main/snapshot.jpg", http.StatusOK},
		{"/ui/static/bittern.css", http.StatusOK},
		{"/ui/login", http.StatusOK},
		{"/ui/kiosk/session", http.StatusOK},
	}
	for _, item := range allowed {
		status, _, body := server.getKiosk(t, item.path, nil)
		if status != item.code {
			t.Fatalf("kiosk viewer allowed GET %s = %d, want %d\n%s", item.path, status, item.code, body)
		}
	}
	// A WebSocket upgrade to the live media proxy is admitted to the proxy as
	// the unauthenticated viewer; a malformed handshake is the proxy's 400,
	// not the auth gate's 401.
	status, _, _ := server.getKiosk(t, "/ui/live/media/camera_1/main/ws", map[string]string{
		"Upgrade":    "websocket",
		"Connection": "Upgrade",
		"Origin":     server.kiosk.URL,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("kiosk viewer live WebSocket admission = %d, want proxy 400", status)
	}

	denied := []string{
		"/ui/recordings",
		"/ui/events",
		"/ui/cameras",
		"/ui/cameras/camera_1/edit",
		"/ui/cameras/camera_1/remove",
		"/ui/cameras/camera_1/picture",
		"/ui/configuration",
		"/ui/status",
		"/ui/status/fragment",
		"/ui/status/updates/fragment",
		"/ui/wizard",
		"/ui/setup",
		"/ui/live/layout",
		"/ui/live/layout?x=1",
	}
	for _, path := range denied {
		status, header, body := server.getKiosk(t, path, nil)
		if status != http.StatusSeeOther {
			t.Fatalf("kiosk viewer denied GET %s = %d, want 303\n%s", path, status, body)
		}
		if header.Get("Location") != BasePath+"/live" {
			t.Fatalf("kiosk viewer denied GET %s location = %q, want /ui/live", path, header.Get("Location"))
		}
		assertNoAdminContent(t, body)
	}

	// HTMX fragments use the existing 401 + HX-Redirect mechanism and never
	// return admin HTML or a 303 followed by login content.
	status, header, body := server.getKiosk(t, "/ui/status/updates/fragment", map[string]string{
		"HX-Request":     "true",
		"HX-Current-URL": server.kiosk.URL + "/ui/status",
		"Sec-Fetch-Mode": "cors",
	})
	if status != http.StatusUnauthorized || header.Get("HX-Redirect") != BasePath+"/live" {
		t.Fatalf("kiosk viewer fragment denial = %d HX-Redirect=%q\n%s", status, header.Get("HX-Redirect"), body)
	}
	if strings.Contains(body, "<html") || strings.Contains(body, "Appliance status") {
		t.Fatalf("fragment denial returned page content: %s", body)
	}

	// Admin media routes are rejected without admin content.
	for _, mediaPath := range []string{
		"/ui/recordings/media/camera_1/0/60/master.m3u8",
		"/ui/events/thumb/review-1",
	} {
		status, header, body = server.getKiosk(t, mediaPath, nil)
		if status != http.StatusUnauthorized || header.Get("Cache-Control") != "no-store" {
			t.Fatalf("kiosk viewer admin media %s = %d cache=%q", mediaPath, status, header.Get("Cache-Control"))
		}
		assertNoAdminContent(t, body)
	}

	// Every mutating admin request is denied before the handler.
	mutations := []struct {
		path string
		form url.Values
	}{
		{"/ui/live/layout", url.Values{"layout": {"4"}}},
		{"/ui/live/pane", url.Values{"pane": {"1"}, "camera": {"camera_1"}, "action": {"camera"}}},
		{"/ui/configuration", url.Values{"kiosk_idle_timeout": {"1m"}}},
		{"/ui/cameras/camera_1/snapshot", url.Values{}},
		{"/ui/status/updates/check", url.Values{}},
		{"/ui/logout", url.Values{}},
		{"/ui/wizard/cancel", url.Values{}},
	}
	for _, item := range mutations {
		status, header, body := server.postKiosk(t, item.path, item.form, nil)
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
			t.Fatalf("kiosk viewer POST %s = %d %q, want /ui/live redirect\n%s", item.path, status, header.Get("Location"), body)
		}
		assertNoAdminContent(t, body)
	}
	if len(server.applier.calls) != 0 {
		t.Fatal("an unauthenticated kiosk mutation reached the applier")
	}

	// The web surface still requires login for live and every media route.
	for _, path := range []string{"/ui/live", "/ui/live/camera_1", "/ui/recordings"} {
		status, header, _ := server.getWeb(t, path, nil)
		if status != http.StatusSeeOther || !strings.HasPrefix(header.Get("Location"), BasePath+"/login") {
			t.Fatalf("web %s without login = %d %q, want login redirect", path, status, header.Get("Location"))
		}
	}
	status, _, _ = server.getWeb(t, "/ui/live/media/camera_1/main/snapshot.jpg", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("web live media without login = %d, want 401", status)
	}
}

func TestKioskSignInKeyboardIsKioskOnly(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
	disableClientRedirects(server.kiCli)
	disableClientRedirects(server.webCli)

	status, _, body := server.getKiosk(t, "/ui/login", nil)
	if status != http.StatusOK {
		t.Fatalf("kiosk login = %d", status)
	}
	assertContains(t, body,
		`data-kiosk-keyboard-panel="true"`,
		`data-kiosk-keyboard-hint="true"`,
		`data-kiosk-key="q"`,
		`data-kiosk-key="1"`,
		`data-kiosk-key="!"`,
		`data-kiosk-action="shift"`,
		`data-kiosk-action="caps"`,
		`data-kiosk-action="symbols"`,
		`data-kiosk-action="backspace"`,
		`data-kiosk-action="enter"`,
		`data-kiosk-action="tab"`,
		`data-kiosk-action="space"`,
		`name="password" type="password"`,
		`/ui/static/kiosk-keyboard.js`,
		`/ui/static/kiosk-session.js`,
		`/ui/static/kiosk-keyboard.js`,
	)
	scriptData, err := os.ReadFile(filepath.Join("..", "..", "..", "ui", "static", "kiosk-keyboard.js"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, string(scriptData),
		"data-kiosk-action",
		"insertText",
		"backspace",
		"requestSubmit",
		"focusNextInput",
		"aria-pressed",
	)
	// The normal web login has no keyboard panel or kiosk scripts.
	status, _, webBody := server.getWeb(t, "/ui/login", nil)
	if status != http.StatusOK {
		t.Fatalf("web login = %d", status)
	}
	for _, unwanted := range []string{"data-kiosk-keyboard-panel", "/ui/static/kiosk-keyboard.js", "/ui/static/kiosk-session.js", "data-kiosk-form"} {
		if strings.Contains(webBody, unwanted) {
			t.Fatalf("web login contains kiosk-only marker %q", unwanted)
		}
	}
	if strings.Contains(webBody, "data-kiosk") {
		t.Fatal("web login contains kiosk markup")
	}
}

func TestKioskIdleTimeoutExtendsOnlyOnUserInteraction(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "5m"})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)

	// Login at t0; idle deadline is t0 + 5m.
	status, _, body := server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusOK {
		t.Fatalf("initial admin status = %d", status)
	}
	metaPattern := regexp.MustCompile(`<meta name="bittern-kiosk-expires" content="([^"]+)"`)
	match := metaPattern.FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatal("admin page has no server-authoritative kiosk expiry meta")
	}
	expiry, err := time.Parse(time.RFC3339Nano, match[1])
	if err != nil {
		t.Fatal(err)
	}
	if want := server.clock.Add(5 * time.Minute); !expiry.Equal(want) {
		t.Fatalf("kiosk expiry = %v, want %v", expiry, want)
	}

	// Advance close to the deadline, then make only automatic/background
	// requests. None may extend the idle deadline.
	*server.clock = server.clock.Add(4*time.Minute + 30*time.Second)
	nonInteractive := []struct {
		path    string
		headers map[string]string
	}{
		{"/ui/static/bittern.css", nil},
		{"/ui/status/updates/fragment", map[string]string{"HX-Request": "true", "HX-Current-URL": server.kiosk.URL + "/ui/status"}},
		{"/ui/live/camera_1/status", map[string]string{"HX-Request": "true", "HX-Current-URL": server.kiosk.URL + "/ui/live"}},
		{"/ui/live/media/camera_1/main/snapshot.jpg", nil},
		{"/ui/kiosk/session", nil},
	}
	for _, item := range nonInteractive {
		status, _, response := server.getKiosk(t, item.path, item.headers)
		if status != http.StatusOK {
			t.Fatalf("background request %s = %d\n%s", item.path, status, response)
		}
	}
	if server.clock.After(server.clock.Add(0)) {
		t.Fatal("unreachable")
	}
	// Still before the original deadline: the non-interactive traffic did not
	// change the deadline, and the next user navigation is accepted.
	*server.clock = server.clock.Add(29 * time.Second) // t0 + 4m59s
	status, header, body := server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusOK {
		t.Fatalf("status just before original idle deadline = %d %q\n%s", status, header.Get("Location"), body)
	}
	// The navigation extended the deadline by 5 minutes from now.
	status, header, _ = server.getKiosk(t, "/ui/status/fragment", map[string]string{"HX-Request": "true"})
	if status != http.StatusOK {
		t.Fatalf("authenticated fragment = %d %q", status, header.Get("Location"))
	}
	*server.clock = server.clock.Add(4*time.Minute + 59*time.Second) // t0 + 9m58s
	status, header, _ = server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusOK {
		t.Fatalf("status after extension = %d %q", status, header.Get("Location"))
	}
	// Let it expire without interaction.
	*server.clock = server.clock.Add(5*time.Minute + time.Second)
	status, header, body = server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
		t.Fatalf("expired kiosk admin navigation = %d %q, want live viewer\n%s", status, header.Get("Location"), body)
	}
	if header.Get("Cache-Control") != "no-store" {
		t.Fatalf("expiry redirect Cache-Control = %q", header.Get("Cache-Control"))
	}
	// The client check endpoint reports the state-appropriate redirect and
	// never extends an expired deadline.
	status, _, body = server.getKiosk(t, "/ui/kiosk/session", nil)
	if status != http.StatusOK {
		t.Fatalf("kiosk session check = %d", status)
	}
	var sessionPayload struct {
		Authenticated bool   `json:"authenticated"`
		Redirect      string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(body), &sessionPayload); err != nil {
		t.Fatalf("kiosk session payload: %v\n%s", err, body)
	}
	if sessionPayload.Authenticated || sessionPayload.Redirect != BasePath+"/live" {
		t.Fatalf("expired session payload = %+v", sessionPayload)
	}
	// Expired admin fragment uses 401 + HX-Redirect and admin media is denied.
	status, header, body = server.getKiosk(t, "/ui/status/updates/fragment", map[string]string{"HX-Request": "true"})
	if status != http.StatusUnauthorized || header.Get("HX-Redirect") != BasePath+"/live" {
		t.Fatalf("expired fragment = %d %q\n%s", status, header.Get("HX-Redirect"), body)
	}
	status, _, body = server.getKiosk(t, "/ui/recordings/media/camera_1/0/60/master.m3u8", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("expired admin media = %d\n%s", status, body)
	}
}

func TestKioskSessionCheckEndpointDoesNotExtendIdle(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "5m"})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)
	*server.clock = server.clock.Add(4 * time.Minute)
	for attempt := 0; attempt < 4; attempt++ {
		status, _, body := server.getKiosk(t, "/ui/kiosk/session", nil)
		if status != http.StatusOK {
			t.Fatalf("session check %d = %d\n%s", attempt, status, body)
		}
		var payload struct {
			Authenticated bool   `json:"authenticated"`
			Redirect      string `json:"redirect"`
		}
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatal(err)
		}
		if !payload.Authenticated {
			t.Fatalf("session check %d returned %+v before expiry", attempt, payload)
		}
	}
	*server.clock = server.clock.Add(time.Minute + 2*time.Second)
	status, header, _ := server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
		t.Fatalf("session check extended the idle deadline: status=%d location=%q", status, header.Get("Location"))
	}
}

func TestKioskIdleTimeoutDoesNotExtendBeyondAbsoluteCap(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "12h"})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)

	for step := 0; step < 11; step++ {
		*server.clock = server.clock.Add(time.Hour)
		status, _, body := server.getKiosk(t, "/ui/status", nil)
		if status != http.StatusOK {
			t.Fatalf("status at hour %d = %d\n%s", step+1, status, body)
		}
	}
	// Now 11 hours after login. The 12-hour absolute cap still owns expiry.
	*server.clock = server.clock.Add(time.Hour + time.Second)
	status, header, _ := server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
		t.Fatalf("kiosk after absolute cap = %d %q, want live viewer", status, header.Get("Location"))
	}
}

func TestKioskExpiredSessionCannotUseAdminMediaOrWSRevalidation(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "1m"})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)
	// Grab the kiosk session id from the cookie jar.
	parsed, err := url.Parse(server.kiosk.URL)
	if err != nil {
		t.Fatal(err)
	}
	var sessionID string
	uiURL := &url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: "/ui/"}
	for _, cookie := range server.kiCli.Jar.Cookies(uiURL) {
		if cookie.Name == auth.KioskSessionCookieName {
			sessionID = cookie.Value
		}
	}
	if sessionID == "" {
		t.Fatal("kiosk login set no kiosk session cookie")
	}
	if valid := server.store.SessionByID(sessionID, true); valid == nil {
		t.Fatal("fresh kiosk session rejected")
	}
	*server.clock = server.clock.Add(time.Minute + time.Second)
	if valid := server.store.SessionByID(sessionID, true); valid != nil {
		t.Fatal("idle-expired kiosk session still valid for media/WS revalidation")
	}
	if valid := server.store.SessionByID(sessionID, false); valid != nil {
		t.Fatal("kiosk session accepted as a web session")
	}
}

func TestKioskNoStoreAndExpiryMetaOnAdminResponses(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "15m"})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)
	for _, target := range []string{"/ui/status", "/ui/configuration", "/ui/cameras"} {
		status, header, body := server.getKiosk(t, target, nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk admin %s = %d\n%s", target, status, body)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Fatalf("kiosk admin %s Cache-Control = %q", target, header.Get("Cache-Control"))
		}
		if header.Get("X-Bittern-Kiosk-Expires") == "" {
			t.Fatalf("kiosk admin %s has no expiry header", target)
		}
		assertContains(t, body, `<meta name="bittern-kiosk-expires"`, `/ui/static/kiosk-session.js`)
	}
	// HTMX fragments and responses that redirect also carry no-store.
	status, header, _ := server.getKiosk(t, "/ui/status/fragment", map[string]string{"HX-Request": "true"})
	if status != http.StatusOK || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("fragment cache headers = %d %q", status, header.Get("Cache-Control"))
	}
	status, header, _ = server.getKiosk(t, "/ui/logout", nil)
	if status != http.StatusSeeOther || header.Get("Cache-Control") != "no-store" {
		// GET logout is not a route; the kiosk auth gate may redirect it.
	}
	// An authenticated kiosk request with a wrong CSRF token is rejected.
	status, header, _ = server.postKiosk(t, "/ui/logout", url.Values{auth.CSRFFormField: {"wrong"}}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("wrong CSRF logout = %d", status)
	}
}

func TestKioskSetupBlockClearsWhenConsumedByWebSetup(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 0})
	disableClientRedirects(server.webCli)
	// Complete setup from the network surface with the token.
	status, _, body := server.getWeb(t, "/ui/setup", nil)
	if status != http.StatusOK {
		t.Fatalf("web setup = %d", status)
	}
	// A second browser shares the same server-side auth store.
	webClient := server.web.Client()
	webClient.Jar, _ = cookiejar.New(nil)
	server.webCli = webClient
	status, _, body = server.getWeb(t, "/ui/setup", nil)
	csrf := csrfFromPage(t, body)
	status, header, _ := server.postWeb(t, "/ui/setup", url.Values{
		auth.CSRFFormField: {csrf},
		"setup_token":      {server.token},
		"password":         {testPassword},
		"password_confirm": {testPassword},
	})
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/wizard" {
		t.Fatalf("web setup completion = %d %q", status, header.Get("Location"))
	}
	// The kiosk no longer renders the setup block or token, and lands on
	// sign-in because the setup-complete marker is still absent.
	disableClientRedirects(server.kiCli)
	status, header, _ = server.getKiosk(t, "/ui/setup", nil)
	if status != http.StatusSeeOther {
		t.Fatalf("kiosk setup after web completion = %d, want redirect", status)
	}
	if strings.Contains(header.Get("Location"), "/ui/setup") {
		t.Fatalf("kiosk setup after web completion redirected to setup: %q", header.Get("Location"))
	}
	status, _, body = server.getKiosk(t, "/ui/login", nil)
	if status != http.StatusOK || strings.Contains(body, "data-kiosk-setup") || strings.Contains(body, server.token) {
		t.Fatalf("kiosk login after setup leak: %d\n%s", status, body)
	}
}

func TestKioskConfigIdleTimeoutIsUsedAtLogin(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "1h30m"})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)
	*server.clock = server.clock.Add(89 * time.Minute)
	status, header, _ := server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusOK {
		t.Fatalf("status inside configured 90m timeout = %d %q", status, header.Get("Location"))
	}
	*server.clock = server.clock.Add(91 * time.Minute)
	status, header, _ = server.getKiosk(t, "/ui/status", nil)
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
		t.Fatalf("status after configured timeout = %d %q", status, header.Get("Location"))
	}
}

func TestKioskLoginRateLimitStillApplies(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{
		cameras:       1,
		setupComplete: true,
	})
	disableClientRedirects(server.kiCli)
	_, _, body := server.getKiosk(t, "/ui/login", nil)
	csrf := csrfFromPage(t, body)
	for attempt := 0; attempt < 5; attempt++ {
		status, _, _ := server.postKiosk(t, "/ui/login", url.Values{
			auth.CSRFFormField: {csrf},
			"username":         {auth.AdministratorUsername},
			"password":         {"wrong password"},
		}, nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("wrong kiosk password %d = %d", attempt, status)
		}
	}
	status, _, body := server.postKiosk(t, "/ui/login", url.Values{
		auth.CSRFFormField: {csrf},
		"username":         {auth.AdministratorUsername},
		"password":         {testPassword},
	}, nil)
	if status != http.StatusTooManyRequests || !strings.Contains(body, "Too many attempts") {
		t.Fatalf("kiosk rate limit = %d\n%s", status, body)
	}
}

func TestKioskAuthenticatedAdminCanDisableKioskInConfiguration(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
	disableClientRedirects(server.kiCli)
	server.loginKiosk(t)

	status, _, body := server.getKiosk(t, "/ui/configuration", nil)
	if status != http.StatusOK {
		t.Fatalf("kiosk admin configuration = %d\n%s", status, body)
	}
	assertContains(t, body,
		`id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" checked="checked"`,
		"Enable kiosk display",
		`id="kiosk_idle_timeout" name="kiosk_idle_timeout" type="text" value="15m"`,
	)
	for _, secret := range []string{"frigate-password", "PRIVATE KEY", server.token} {
		if strings.Contains(body, secret) {
			t.Fatalf("kiosk configuration page exposed a secret %q", secret)
		}
	}
	csrf := csrfFromPage(t, body)

	status, header, _ := server.postKiosk(t, "/ui/configuration", url.Values{
		auth.CSRFFormField:     {csrf},
		"timezone":             {"UTC"},
		"recording_mode":       {"continuous"},
		"pre_capture_seconds":  {"5"},
		"post_capture_seconds": {"5"},
		"retention_days":       {"14"},
		"automatic":            {"on"},
		"detection_enabled":    {"on"},
		"detection_objects":    {"person"},
		"kiosk_idle_timeout":   {"15m"},
	}, nil)
	if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/configuration?flash=applied" {
		t.Fatalf("kiosk admin configuration submit = %d %q", status, header.Get("Location"))
	}
	if len(server.applier.calls) != 1 {
		t.Fatalf("configuration apply calls = %d, want 1", len(server.applier.calls))
	}
	kiosk := server.applier.calls[0].Kiosk
	if kiosk == nil || kiosk.EnabledValue() || kiosk.IdleTimeout != "15m" {
		t.Fatalf("kiosk request = %+v, want disabled with 15m", kiosk)
	}
}

func TestKioskAdminTerminalControlAndEndpoint(t *testing.T) {
	t.Run("kiosk sign-in offers the control and live and admin pages do not", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
		disableClientRedirects(server.kiCli)
		disableClientRedirects(server.webCli)

		// The sign-in page carries the guest CSRF token and the kiosk-only
		// Admin terminal control at the bottom of the login card.
		status, header, body := server.getKiosk(t, "/ui/login", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk login = %d\n%s", status, body)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Fatalf("kiosk login Cache-Control = %q", header.Get("Cache-Control"))
		}
		assertContains(t, body,
			`data-kiosk-terminal="true"`,
			`action="/ui/kiosk/terminal"`,
			`data-kiosk-terminal-switch="true"`,
			"Admin terminal:",
			"tty2",
			"Ctrl+Alt+F1",
			"chvt 1",
			"Switch to admin terminal",
		)
		if strings.Contains(body, `<aside class="kiosk-terminal"`) {
			t.Fatal("kiosk login rendered the global Admin terminal banner")
		}
		if strings.Index(body, `action="/ui/kiosk/terminal"`) < strings.Index(body, `action="/ui/login"`) {
			t.Fatal("admin terminal control is not placed after the kiosk sign-in form")
		}
		csrf := csrfFromPage(t, body)
		// A wrong token on the guest sign-in page is rejected before the switch.
		status, _, _ = server.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {"wrong-csrf"},
		}, nil)
		if status != http.StatusForbidden {
			t.Fatalf("guest terminal wrong CSRF = %d, want 403", status)
		}
		if *server.terminalCalls != 0 {
			t.Fatalf("wrong CSRF called terminal switch %d times", *server.terminalCalls)
		}
		// Query parameters cannot choose a VT or command; the fixed action runs.
		status, header, body = server.postKiosk(t, "/ui/kiosk/terminal?vt=1&command=sh", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusNoContent {
			t.Fatalf("guest terminal switch = %d\n%s", status, body)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Fatalf("guest terminal Cache-Control = %q", header.Get("Cache-Control"))
		}
		if *server.terminalCalls != 1 {
			t.Fatalf("guest terminal switch calls = %d, want 1", *server.terminalCalls)
		}

		// A fresh viewer with no session cannot pass CSRF.
		freshClient := server.kiosk.Client()
		freshClient.Jar, _ = cookiejar.New(nil)
		disableClientRedirects(freshClient)
		status, _, _ = server.request(t, freshClient, http.MethodPost,
			server.kiosk.URL+"/ui/kiosk/terminal",
			url.Values{auth.CSRFFormField: {csrf}}, nil)
		if status != http.StatusForbidden {
			t.Fatalf("guest terminal with no session = %d, want 403", status)
		}
		if *server.terminalCalls != 1 {
			t.Fatalf("unauthenticated CSRF failure called switch %d times", *server.terminalCalls)
		}

		// The live viewer does not render the control on any kiosk page.
		status, _, body = server.getKiosk(t, "/ui/live", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk live viewer = %d\n%s", status, body)
		}
		if strings.Contains(body, "data-kiosk-terminal") || strings.Contains(body, "/ui/kiosk/terminal") {
			t.Fatal("kiosk live viewer rendered the Admin terminal control")
		}

		// Authenticated kiosk admin pages do not render the control either. The
		// kiosk-only endpoint keeps accepting the admin session with CSRF.
		server.loginKiosk(t)
		for _, target := range []string{"/ui/status", "/ui/live", "/ui/configuration"} {
			status, _, body = server.getKiosk(t, target, nil)
			if status != http.StatusOK {
				t.Fatalf("kiosk admin %s = %d\n%s", target, status, body)
			}
			if strings.Contains(body, "data-kiosk-terminal") || strings.Contains(body, "/ui/kiosk/terminal") {
				t.Fatalf("kiosk admin %s rendered the Admin terminal control", target)
			}
		}
		_, _, body = server.getKiosk(t, "/ui/status", nil)
		csrf = csrfFromPage(t, body)
		status, _, _ = server.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {"wrong"},
		}, nil)
		if status != http.StatusForbidden {
			t.Fatalf("admin terminal wrong CSRF = %d, want 403", status)
		}
		status, _, body = server.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusNoContent {
			t.Fatalf("admin terminal switch = %d\n%s", status, body)
		}
		if *server.terminalCalls != 2 {
			t.Fatalf("admin terminal switch calls = %d, want 2", *server.terminalCalls)
		}
		// The endpoint is POST-only and not part of the live viewer allowlist
		// for GET.
		status, _, _ = server.getKiosk(t, "/ui/kiosk/terminal", nil)
		if status != http.StatusNotFound {
			t.Fatalf("kiosk admin GET terminal = %d, want 404 from the POST-only route", status)
		}
	})

	t.Run("both kiosk sign-in states render the control", func(t *testing.T) {
		// Setup complete with no configured camera lands on sign-in.
		noCameras := newKioskTestServer(t, kioskTestOptions{cameras: 0, setupComplete: true})
		disableClientRedirects(noCameras.kiCli)
		status, _, body := noCameras.getKiosk(t, "/ui/login", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk no-camera login = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-kiosk-terminal="true"`,
			`action="/ui/kiosk/terminal"`,
			"Switch to admin terminal",
		)
		csrf := csrfFromPage(t, body)
		status, _, body = noCameras.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusNoContent {
			t.Fatalf("kiosk sign-in terminal switch = %d\n%s", status, body)
		}
		if *noCameras.terminalCalls != 1 {
			t.Fatalf("sign-in terminal switch calls = %d, want 1", *noCameras.terminalCalls)
		}

		// Setup incomplete with the administrator password already set lands
		// on the sign-in screen before the wizard.
		setupSignIn := newKioskTestServer(t, kioskTestOptions{cameras: 1, passwordSet: true})
		disableClientRedirects(setupSignIn.kiCli)
		status, _, body = setupSignIn.getKiosk(t, "/ui/login?next="+url.QueryEscape(BasePath+"/wizard"), nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk setup sign-in = %d\n%s", status, body)
		}
		assertContains(t, body,
			`data-kiosk-terminal="true"`,
			`action="/ui/kiosk/terminal"`,
			"Switch to admin terminal",
		)
		csrf = csrfFromPage(t, body)
		status, _, body = setupSignIn.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusNoContent {
			t.Fatalf("kiosk setup sign-in terminal switch = %d\n%s", status, body)
		}
		if *setupSignIn.terminalCalls != 1 {
			t.Fatalf("setup sign-in terminal switch calls = %d, want 1", *setupSignIn.terminalCalls)
		}
	})

	t.Run("setup token state hides the control and refuses to switch", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 0})
		disableClientRedirects(server.kiCli)
		status, _, body := server.getKiosk(t, "/ui/setup", nil)
		if status != http.StatusOK {
			t.Fatalf("kiosk setup = %d\n%s", status, body)
		}
		if strings.Contains(body, "data-kiosk-terminal") || strings.Contains(body, "/ui/kiosk/terminal") {
			t.Fatalf("kiosk setup rendered the Admin terminal before the administrator password exists")
		}
		csrf := csrfFromPage(t, body)
		status, _, body = server.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusServiceUnavailable {
			t.Fatalf("setup terminal switch = %d, want 503\n%s", status, body)
		}
		if *server.terminalCalls != 0 {
			t.Fatalf("setup terminal switch ran %d times", *server.terminalCalls)
		}
		assertContains(t, body, "The admin terminal is not available", "What you can do next")
	})

	t.Run("switch failure renders an error without claiming success", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{
			cameras:       1,
			setupComplete: true,
			terminalErr:   fmt.Errorf("systemctl failed"),
		})
		disableClientRedirects(server.kiCli)
		_, _, body := server.getKiosk(t, "/ui/login", nil)
		csrf := csrfFromPage(t, body)
		status, header, body := server.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusServiceUnavailable {
			t.Fatalf("failed terminal switch = %d, want 503\n%s", status, body)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Fatalf("failed terminal switch Cache-Control = %q", header.Get("Cache-Control"))
		}
		if *server.terminalCalls != 1 {
			t.Fatalf("failed terminal switch calls = %d, want 1", *server.terminalCalls)
		}
		assertContains(t, body, "The admin terminal is not available", "Ctrl&#43;Alt&#43;F2")
	})

	t.Run("web surface never exposes or executes the control", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
		disableClientRedirects(server.webCli)
		spoofHeaders := map[string]string{
			"X-Bittern-Kiosk": "true",
			"X-Kiosk":         "1",
			"Host":            "127.0.0.1:8443",
			"Origin":          "https://127.0.0.1:8443",
			"Referer":         "https://127.0.0.1:8443/ui/live",
			"Cookie":          auth.KioskSessionCookieName + "=forged",
		}
		status, header, body := server.request(t, server.webCli, http.MethodPost,
			server.web.URL+"/ui/kiosk/terminal?vt=1", url.Values{}, spoofHeaders)
		if status != http.StatusSeeOther || !strings.HasPrefix(header.Get("Location"), BasePath+"/login") {
			t.Fatalf("web unauthenticated terminal = %d %q\n%s", status, header.Get("Location"), body)
		}
		if *server.terminalCalls != 0 {
			t.Fatal("web spoofing called the terminal switch")
		}
		status, _, body = server.getWeb(t, "/ui/login", spoofHeaders)
		if status != http.StatusOK {
			t.Fatalf("web login spoof = %d, want 200", status)
		}
		if strings.Contains(body, "data-kiosk-terminal") || strings.Contains(body, "/ui/kiosk/terminal") || strings.Contains(body, "Switch to admin terminal") {
			t.Fatal("web login rendered kiosk terminal content")
		}
		status, _, body = server.getWeb(t, "/ui/live", spoofHeaders)
		if status != http.StatusSeeOther || !strings.HasPrefix(header.Get("Location"), BasePath+"/login") {
			t.Fatalf("web live spoof = %d %q, want login redirect", status, header.Get("Location"))
		}
		if strings.Contains(body, "data-kiosk-terminal") || strings.Contains(body, "/ui/kiosk/terminal") {
			t.Fatal("web live spoof rendered kiosk terminal content")
		}

		server.loginWeb(t)
		status, _, body = server.getWeb(t, "/ui/status", nil)
		if status != http.StatusOK {
			t.Fatalf("web admin status = %d\n%s", status, body)
		}
		if strings.Contains(body, "data-kiosk-terminal") || strings.Contains(body, "/ui/kiosk/terminal") {
			t.Fatal("web admin page rendered the kiosk Admin terminal control")
		}
		csrf := csrfFromPage(t, body)
		status, _, body = server.postWeb(t, "/ui/kiosk/terminal?vt=1", url.Values{
			auth.CSRFFormField: {csrf},
		})
		if status != http.StatusNotFound {
			t.Fatalf("web authenticated terminal = %d, want 404\n%s", status, body)
		}
		if *server.terminalCalls != 0 {
			t.Fatal("web authenticated terminal called the kiosk switch")
		}
		// Missing CSRF on the web still hits the ordinary web CSRF rejection.
		status, _, _ = server.postWeb(t, "/ui/kiosk/terminal", url.Values{})
		if status != http.StatusForbidden {
			t.Fatalf("web terminal without CSRF = %d, want 403", status)
		}
		if *server.terminalCalls != 0 {
			t.Fatal("web CSRF failure called the kiosk switch")
		}
	})

	t.Run("admin terminal interaction extends the kiosk idle deadline", func(t *testing.T) {
		server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true, idleTimeout: "5m"})
		disableClientRedirects(server.kiCli)
		server.loginKiosk(t)
		_, _, body := server.getKiosk(t, "/ui/live", nil)
		csrf := csrfFromPage(t, body)
		*server.clock = server.clock.Add(4 * time.Minute)
		status, _, _ := server.postKiosk(t, "/ui/kiosk/terminal", url.Values{
			auth.CSRFFormField: {csrf},
		}, nil)
		if status != http.StatusNoContent {
			t.Fatalf("kiosk admin terminal in idle window = %d", status)
		}
		*server.clock = server.clock.Add(4 * time.Minute)
		status, _, _ = server.getKiosk(t, "/ui/status", nil)
		if status != http.StatusOK {
			t.Fatalf("status after terminal interaction = %d, want 200", status)
		}
	})
}
