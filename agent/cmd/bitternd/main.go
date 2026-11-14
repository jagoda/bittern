// Command bitternd serves the read-only Bittern status API on loopback.
//
// This first daemon build loads and validates appliance.yaml, renders it in
// memory, and probes Frigate, storage, and the two interfaces. It does not
// apply configuration, write to /etc, update, reset, or discover cameras.
package main

import (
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

	"bittern.invalid/agent/internal/logging"
	"bittern.invalid/agent/internal/redact"
	"bittern.invalid/agent/internal/status"
	bitternui "bittern.invalid/agent/internal/ui"
)

const (
	defaultListen     = "127.0.0.1:8080"
	defaultConfigPath = "/etc/bittern/appliance.yaml"
	statusTimeout     = 6 * time.Second
)

// version is set at build time with -ldflags="-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bitternd:", err)
		os.Exit(1)
	}
}

func run() error {
	flags := flag.NewFlagSet("bitternd", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	listen := flags.String("listen", defaultListen, "loopback address to serve on")
	configPath := flags.String("config", defaultConfigPath, "appliance.yaml path to load and validate")
	uiEnabled := flags.Bool("ui", false, "serve the first-run wizard and status pages")
	uiMock := flags.Bool("ui-mock", false, "serve mock status states and setup checks (requires --ui)")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *uiMock && !*uiEnabled {
		return fmt.Errorf("--ui-mock requires --ui")
	}
	if err := validateListen(*listen); err != nil {
		return err
	}

	redactor := redact.New()
	logger := logging.New(os.Stderr, redactor)
	builder := status.New(*configPath, status.Options{
		Probes:   status.DefaultProbes(),
		Redactor: redactor,
	})
	var uiHandler http.Handler
	if *uiEnabled {
		statusProvider := bitternui.StatusProvider(bitternui.BuilderStatusProvider{Builder: builder})
		applier := bitternui.Applier(bitternui.AgentApplier{})
		if *uiMock {
			statusProvider = bitternui.MockStatusProvider{Now: time.Now}
			applier = bitternui.StubApplier{}
		}
		handler, err := bitternui.NewHandler(bitternui.Options{
			Status:      statusProvider,
			Checks:      bitternui.MockChecks{},
			Applier:     applier,
			Now:         time.Now,
			MockPreview: *uiMock,
		})
		if err != nil {
			return err
		}
		uiHandler = handler
	}

	server := &http.Server{
		Addr:              *listen,
		Handler:           newHandler(builder, logger, version, uiHandler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("daemon.start",
			"listen", *listen,
			"config", *configPath,
			"version", version,
		)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		logger.Error("daemon.failed", "error", err)
		return err
	case <-ctx.Done():
		logger.Info("daemon.stopping")
	}

	shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownContext); err != nil {
		logger.Error("daemon.shutdown_failed", "error", err)
		return err
	}
	logger.Info("daemon.stopped")
	return nil
}

func newHandler(builder *status.Builder, logger *slog.Logger, version string, uiHandlers ...http.Handler) http.Handler {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), statusTimeout)
		defer cancel()
		document := builder.Build(ctx)
		writeJSON(w, http.StatusOK, document)
	})
	for _, uiHandler := range uiHandlers {
		if uiHandler == nil {
			continue
		}
		mux.Handle("/ui/", uiHandler)
		mux.Handle("GET /{$}", http.RedirectHandler(bitternui.BasePath+"/", http.StatusSeeOther))
	}
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Version      string `json:"version"`
			StatusSchema int    `json:"status_schema"`
		}{
			Version:      version,
			StatusSchema: status.SchemaVersion,
		})
	})
	return withLogging(mux, logger)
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

func withLogging(next http.Handler, logger *slog.Logger) http.Handler {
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
