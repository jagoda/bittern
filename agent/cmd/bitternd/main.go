// Command bitternd serves the read-only Bittern status API on loopback.
//
// This daemon build loads and validates appliance.yaml, renders it in memory,
// probes Frigate, storage, and the two interfaces, drives the setup wizard, and
// discovers cameras on cam0. It does not update or reset the appliance.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/auth"
	"bittern.invalid/agent/internal/cameraprofile"
	"bittern.invalid/agent/internal/cameratime"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/discovery"
	"bittern.invalid/agent/internal/kioskterminal"
	"bittern.invalid/agent/internal/logging"
	"bittern.invalid/agent/internal/redact"
	"bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/status"
	"bittern.invalid/agent/internal/tlsutil"
	bitternui "bittern.invalid/agent/internal/ui"
	"bittern.invalid/agent/internal/update"
)

const (
	defaultListen          = "127.0.0.1:8080"
	defaultUIListen        = "0.0.0.0:443"
	defaultConfigPath      = "/etc/bittern/appliance.yaml"
	defaultCertificatePath = "/etc/bittern/tls/server.crt"
	defaultSecretsPath     = "/etc/bittern/secrets.yaml"
	defaultAuthPath        = "/var/lib/bittern/auth.json"
	defaultUIFrigateURL    = "http://127.0.0.1:5000"
	statusTimeout          = 6 * time.Second
)

// version is set at build time with -ldflags="-X main.version=...".
var version = "dev"

// factoryBaseline is set only by the preparation kit build. A kit baseline is
// generation 0 and is not a published bundle, so it must be reported
// distinctly even when it was built from the same commit as generation 1.
var factoryBaseline = "false"

func isFactoryBaseline() bool {
	return factoryBaseline == "true"
}

// mockApplyApplier lets the browser check finish the wizard's apply page in the
// preview build. It writes nothing; the real applier is never selected with
// --ui-mock. The short pause and the synthetic image step let the browser check
// see the waiting-for-the-recording-software state before the result page.
type mockApplyApplier struct{}

const mockApplyDelay = 2 * time.Second

func (a mockApplyApplier) Apply(ctx context.Context, request bitternui.ApplyRequest) error {
	_, err := a.ApplyWithProgress(ctx, request, nil)
	return err
}

func (mockApplyApplier) ApplyWithProgress(ctx context.Context, _ bitternui.ApplyRequest, progress func(apply.StepProgress)) (apply.Result, error) {
	step := apply.Step{Key: "image", Kind: "image"}
	if progress != nil {
		progress(apply.StepProgress{Phase: "apply", Index: 1, Total: 9, Completed: 1, Step: step})
	}
	select {
	case <-time.After(mockApplyDelay):
		return apply.Result{Status: apply.StatusApplied, Generation: 1}, nil
	case <-ctx.Done():
		return apply.Result{Status: apply.StatusInterrupted}, ctx.Err()
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bitternd:", err)
		os.Exit(1)
	}
}

// cliOptions is the daemon's command line after parsing. It is separate from
// run so a test can prove the defaults and the test-facing overrides without
// starting a listener.
type cliOptions struct {
	listen         string
	stateRoot      string
	configPath     string
	uiEnabled      bool
	uiMock         bool
	uiMockApply    bool
	uiListen       string
	kioskListen    string
	uiInsecureHTTP bool
	uiCertificate  string
	uiSecrets      string
	uiAuthState    string
	uiFrigateURL   string
	sshHostKeyDir  string
}

func parseFlags(args []string) (*cliOptions, error) {
	flags := flag.NewFlagSet("bitternd", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	options := &cliOptions{}
	flags.StringVar(&options.listen, "listen", defaultListen, "loopback address for the status API")
	flags.StringVar(&options.stateRoot, "state-root", "/var/lib/bittern", "state root for update state and the pending migration record")
	flags.StringVar(&options.configPath, "config", defaultConfigPath, "appliance.yaml path to load and validate")
	flags.BoolVar(&options.uiEnabled, "ui", false, "serve the first-run wizard and status pages")
	flags.BoolVar(&options.uiMock, "ui-mock", false, "serve mock status states and setup checks (requires --ui)")
	flags.BoolVar(&options.uiMockApply, "ui-mock-apply", false, "let --ui-mock complete an apply without writing files")
	flags.StringVar(&options.uiListen, "ui-listen", defaultUIListen, "address for the TLS UI listener")
	flags.StringVar(&options.kioskListen, "kiosk-listen", "", "loopback address for the TLS kiosk UI listener (disabled when empty; product contract 127.0.0.1:8443)")
	flags.BoolVar(&options.uiInsecureHTTP, "ui-insecure-http", false, "serve the UI over plain HTTP; local development only")
	flags.StringVar(&options.uiCertificate, "ui-certificate", defaultCertificatePath, "TLS certificate for the UI")
	flags.StringVar(&options.uiSecrets, "ui-secrets", defaultSecretsPath, "secrets.yaml holding tls.private_key_pem")
	flags.StringVar(&options.uiAuthState, "ui-auth-state", defaultAuthPath, "authentication state file for the administrator password")
	flags.StringVar(&options.uiFrigateURL, "ui-frigate-url", defaultUIFrigateURL, "loopback Frigate API and VOD base for the recordings page")
	flags.StringVar(&options.sshHostKeyDir, "ssh-host-key-dir", "/etc/ssh", "directory holding SSH host public keys for the fingerprint display")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
	if flags.NArg() != 0 {
		return nil, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	return options, nil
}

func run() error {
	options, err := parseFlags(os.Args[1:])
	if err != nil {
		return err
	}
	listen := &options.listen
	stateRoot := &options.stateRoot
	configPath := &options.configPath
	uiEnabled := &options.uiEnabled
	uiMock := &options.uiMock
	uiMockApply := &options.uiMockApply
	uiListen := &options.uiListen
	kioskListen := &options.kioskListen
	uiInsecureHTTP := &options.uiInsecureHTTP
	uiCertificate := &options.uiCertificate
	uiSecrets := &options.uiSecrets
	uiAuthState := &options.uiAuthState
	uiFrigateURL := &options.uiFrigateURL
	sshHostKeyDir := &options.sshHostKeyDir
	if *uiMock && !*uiEnabled {
		return fmt.Errorf("--ui-mock requires --ui")
	}
	if *uiMockApply && !*uiMock {
		return fmt.Errorf("--ui-mock-apply requires --ui-mock")
	}
	if *uiInsecureHTTP && !*uiEnabled {
		return fmt.Errorf("--ui-insecure-http requires --ui")
	}
	if err := validateListen(*listen); err != nil {
		return err
	}
	if *uiEnabled {
		if err := validateUIListen(*uiListen); err != nil {
			return err
		}
		if *uiInsecureHTTP && !listenIsLoopback(*uiListen) {
			return fmt.Errorf("--ui-insecure-http is only allowed on a loopback --ui-listen address")
		}
	}
	if *kioskListen != "" {
		if err := validateKioskListen(*kioskListen); err != nil {
			return err
		}
		if !*uiEnabled {
			return fmt.Errorf("--kiosk-listen requires --ui")
		}
	}

	redactor := redact.New()
	if data, err := os.ReadFile(*uiSecrets); err == nil {
		redactor.Add(redact.ValuesFromYAML(data)...)
	}
	logger := logging.New(os.Stderr, redactor)
	if migration, migrationErr := update.PersistPendingMigrations(*stateRoot, *configPath); migrationErr != nil {
		logger.Error("migration.persist", "result", migration.Result, "error", migrationErr.Error())
	} else if migration.Result == update.MigrationApplied {
		logger.Info("migration.persist", "result", migration.Result, "from", migration.From, "to", migration.To)
	}
	builder := status.New(*configPath, status.Options{
		Probes:          status.DefaultProbes(),
		Redactor:        redactor,
		StateRoot:       *stateRoot,
		BaselineVersion: version,
	})
	var cameraTimeRunner *cameratime.Runner
	if !*uiMock {
		cameraTimeRunner = cameratime.NewRunner(cameratime.RunnerOptions{
			ConfigPath:  *configPath,
			SecretsPath: *uiSecrets,
			StateRoot:   *stateRoot,
			Logger:      logger,
		})
	}
	var uiHandler http.Handler
	var kioskUIHandler http.Handler
	var tlsMaterial tlsutil.Material
	if *uiEnabled {
		if !*uiInsecureHTTP || *kioskListen != "" {
			material, err := tlsutil.Load(*uiCertificate, *uiSecrets)
			if err != nil {
				return fmt.Errorf("UI TLS is not ready: %w", err)
			}
			tlsMaterial = material
		}
		authStore, err := auth.Open(auth.Options{
			SecretsPath: *uiSecrets,
			StatePath:   *uiAuthState,
		})
		if err != nil {
			return err
		}
		statusProvider := bitternui.StatusProvider(bitternui.BuilderStatusProvider{Builder: builder})
		checksProvider := bitternui.ChecksProvider(bitternui.AgentChecks{Builder: builder})
		applier := bitternui.Applier(bitternui.AgentApplier{
			SecretsPath: *uiSecrets,
			StateRoot:   *stateRoot,
			Profiles: func(ctx context.Context, camera config.Camera, account secrets.CameraAccount) cameraprofile.Result {
				return cameraprofile.Collect(ctx, camera, account, cameraprofile.Options{})
			},
		})
		cameraDiscovery := bitternui.CameraDiscovery(discovery.NewService(discovery.Options{
			Interface:  discovery.DefaultInterface,
			ConfigPath: *configPath,
		}))
		cameraSnapshot := bitternui.SnapshotChecker(bitternui.FrigateSnapshotChecker{})
		if *uiMock {
			statusProvider = bitternui.MockStatusProvider{Now: time.Now}
			checksProvider = bitternui.MockChecks{}
			if *uiMockApply {
				applier = mockApplyApplier{}
			} else {
				applier = bitternui.StubApplier{}
			}
			cameraDiscovery = bitternui.MockDiscovery{}
			cameraSnapshot = bitternui.MockSnapshotChecker{}
		}
		updateService := bitternui.UpdateService(&bitternui.AgentUpdateService{
			StateRoot:  *stateRoot,
			ConfigPath: *configPath,
			Now:        time.Now,
		})
		if *uiMock {
			updateService = &bitternui.MockUpdateService{}
		}
		uiOptions := bitternui.Options{
			Status:                 statusProvider,
			Checks:                 checksProvider,
			Applier:                applier,
			Discovery:              cameraDiscovery,
			Snapshot:               cameraSnapshot,
			CameraTime:             cameraTimeRunner,
			Updates:                updateService,
			ConfigPath:             *configPath,
			SecretsPath:            *uiSecrets,
			StateRoot:              *stateRoot,
			FrigateURL:             *uiFrigateURL,
			SSHHostKeyDir:          *sshHostKeyDir,
			KioskTerminal:          kioskterminal.RequestSwitch,
			Now:                    time.Now,
			MockPreview:            *uiMock,
			Auth:                   authStore,
			CertificateFingerprint: tlsMaterial.Fingerprint,
		}
		webHandler, kioskHandler, err := bitternui.NewHandlers(uiOptions)
		if err != nil {
			return err
		}
		uiHandler = webHandler
		if *kioskListen != "" {
			kioskUIHandler = kioskHandler
		}
	}

	type runningServer struct {
		server *http.Server
		tls    bool
	}
	servers := []runningServer{{
		server: newHTTPServer(*listen, newAPIHandler(builder, logger, version)),
	}}
	if uiHandler != nil {
		uiServer := newHTTPServer(*uiListen, newUIHandler(uiHandler, logger))
		// A first apply can pull the pinned Frigate image and wait for the
		// container health gate. Keep the response connection open for that
		// transaction instead of the short API timeout.
		uiServer.WriteTimeout = 20 * time.Minute
		if !*uiInsecureHTTP {
			uiServer.TLSConfig = tlsMaterial.TLSConfig()
		}
		servers = append(servers, runningServer{server: uiServer, tls: !*uiInsecureHTTP})
	}
	if kioskUIHandler != nil {
		kioskServer := newHTTPServer(*kioskListen, newUIHandler(kioskUIHandler, logger))
		kioskServer.WriteTimeout = 20 * time.Minute
		kioskServer.TLSConfig = tlsMaterial.TLSConfig()
		servers = append(servers, runningServer{server: kioskServer, tls: true})
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cameraTimeRunner != nil {
		go cameraTimeRunner.Run(ctx)
	}

	startAttributes := []any{
		"listen", *listen,
		"config", *configPath,
		"version", version,
	}
	if uiHandler != nil {
		startAttributes = append(startAttributes,
			"ui_listen", *uiListen,
			"ui_tls", !*uiInsecureHTTP,
			"ui_certificate", *uiCertificate,
			"ui_certificate_fingerprint", tlsMaterial.Fingerprint,
			"ui_frigate_url", *uiFrigateURL,
		)
	}
	if kioskUIHandler != nil {
		startAttributes = append(startAttributes,
			"kiosk_listen", *kioskListen,
			"kiosk_tls", true,
		)
	}
	logger.Info("daemon.start", startAttributes...)

	serverErrors := make(chan error, len(servers))
	for _, entry := range servers {
		entry := entry
		go func() {
			if entry.tls {
				serverErrors <- entry.server.ListenAndServeTLS("", "")
				return
			}
			serverErrors <- entry.server.ListenAndServe()
		}()
	}

	var serveErr error
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("daemon.failed", "error", err)
			serveErr = err
		}
	case <-ctx.Done():
		logger.Info("daemon.stopping")
	}

	shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var shutdownErr error
	for _, entry := range servers {
		if err := entry.server.Shutdown(shutdownContext); err != nil {
			logger.Error("daemon.shutdown_failed", "error", err)
			shutdownErr = err
		}
	}
	if serveErr != nil {
		return serveErr
	}
	if shutdownErr != nil {
		return shutdownErr
	}
	logger.Info("daemon.stopped")
	return nil
}

func newHandler(builder *status.Builder, logger *slog.Logger, version string, uiHandlers ...http.Handler) http.Handler {
	mux := newStatusMux(builder, version)
	for _, uiHandler := range uiHandlers {
		if uiHandler == nil {
			continue
		}
		mux.Handle("/ui/", uiHandler)
		mux.Handle("GET /{$}", http.RedirectHandler(bitternui.BasePath+"/", http.StatusSeeOther))
	}
	return withLogging(mux, logger)
}

func newStatusMux(builder *status.Builder, version string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), statusTimeout)
		defer cancel()
		document := builder.Build(ctx)
		writeJSON(w, http.StatusOK, document)
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Version      string `json:"version"`
			StatusSchema int    `json:"status_schema"`
			Baseline     bool   `json:"baseline"`
		}{
			Version:      version,
			StatusSchema: status.SchemaVersion,
			Baseline:     isFactoryBaseline(),
		})
	})
	return mux
}

func newAPIHandler(builder *status.Builder, logger *slog.Logger, version string) http.Handler {
	return withLogging(newStatusMux(builder, version), logger)
}

func newUIHandler(uiHandler http.Handler, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/ui/", uiHandler)
	mux.Handle("GET /{$}", http.RedirectHandler(bitternui.BasePath+"/", http.StatusSeeOther))
	return withLogging(mux, logger)
}

func newHTTPServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

func writeJSON(w http.ResponseWriter, statusCode int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(statusCode)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (r *responseRecorder) WriteHeader(statusCode int) {
	if r.status == 0 {
		r.status = statusCode
	}
	r.ResponseWriter.WriteHeader(statusCode)
}

func (r *responseRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(data)
}

func (r *responseRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Hijack keeps the live WebSocket proxy working through the request logger.
// The recorder must forward the optional interface instead of hiding it.
func (r *responseRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	conn, buffer, err := hijacker.Hijack()
	if err == nil {
		r.status = http.StatusSwitchingProtocols
	}
	return conn, buffer, err
}

func (r *responseRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func withLogging(next http.Handler, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &responseRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		if recorder.status == 0 {
			recorder.status = http.StatusOK
		}
		logger.Info("http.request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(started).Milliseconds(),
			"remote", r.RemoteAddr,
		)
	})
}

func validateKioskListen(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid --kiosk-listen address %q: %w", address, err)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 0 || portNumber > 65535 {
		return fmt.Errorf("--kiosk-listen %q has an invalid port", address)
	}
	if !listenIsLoopback(address) {
		return fmt.Errorf("--kiosk-listen %q is not loopback; the kiosk listener must bind localhost, 127.0.0.1, or ::1 only", address)
	}
	_ = host
	return nil
}

func validateUIListen(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid --ui-listen address %q: %w", address, err)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 0 || portNumber > 65535 {
		return fmt.Errorf("--ui-listen %q has an invalid port", address)
	}
	if host == "" || host == "localhost" {
		return nil
	}
	if net.ParseIP(host) == nil {
		return fmt.Errorf("--ui-listen %q must name an IP address, localhost, or every interface", address)
	}
	return nil
}

func listenIsLoopback(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateListen(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid --listen address %q: %w", address, err)
	}
	if host == "" {
		return fmt.Errorf("--listen %q must name a loopback address, not every interface", address)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("--listen %q has an invalid port", address)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("--listen %q is not loopback; bitternd serves 127.0.0.1 or ::1 only", address)
	}
	return nil
}
