// Package auth is the authenticated browser boundary for bittern-ui.
//
// It owns the one-time setup token, the administrator password hash, server-side
// sessions, per-session CSRF tokens, and failed-attempt rate limiting. The
// setup token is read from /etc/bittern/secrets.yaml and removed after use. The
// password is stored only as a salted PBKDF2-HMAC-SHA256 hash in a separate
// mode 0600 state file.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	secretstore "bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/setupqr"
)

const (
	// SessionCookieName is the web browser session cookie. It is Secure,
	// HttpOnly, SameSite=Strict, and scoped to the UI path.
	SessionCookieName = "bittern_session"
	// KioskSessionCookieName is the kiosk listener's browser session cookie.
	// It is a separate cookie so the loopback kiosk launch never shares a
	// session with the LAN/tailnet web listener, even on the same host.
	KioskSessionCookieName = "bittern_kiosk_session"
	// CSRFFormField is the hidden form field required on mutating requests.
	CSRFFormField = "csrf_token"
	// AdministratorUsername is the only interactive account in v1.
	AdministratorUsername = "admin"
	// MinPasswordLength is the smallest accepted administrator password.
	MinPasswordLength = 8
	// DefaultSessionTTL is the absolute session lifetime.
	DefaultSessionTTL = 12 * time.Hour
	// ShortCodeTTL is the lifetime of the short setup fallback code. The code
	// is separate from the setup token, single use and rate limited.
	ShortCodeTTL = 10 * time.Minute
	// DefaultKioskIdleTimeout is the provisional kiosk admin idle timeout from
	// ADR 0049. The UI supplies the appliance.yaml value; auth keeps a safe
	// fallback for directly constructed stores.
	DefaultKioskIdleTimeout = 15 * time.Minute
)

var (
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	ErrInvalidSetupToken  = errors.New("auth: invalid setup token")
	ErrRateLimited        = errors.New("auth: too many attempts")
	ErrSetupComplete      = errors.New("auth: setup is already complete")
	ErrWeakPassword       = errors.New("auth: password is too short")
)

// Options configures an authentication store. Tests set SetupToken and short
// rate limits; production reads the token from SecretsPath.
type Options struct {
	SecretsPath    string
	StatePath      string
	SetupTokenPath string
	SetupToken     string
	Now            func() time.Time
	Random         io.Reader
	Iterations     int
	SessionTTL     time.Duration
	RateLimit      RateLimitPolicy
}

// Session is a server-side browser session. A guest session carries only a
// CSRF token; an authenticated session also grants access to the UI.
type Session struct {
	ID            string
	CSRF          string
	Authenticated bool
	Expires       time.Time
	// Kiosk distinguishes a session created on the kiosk listener from the
	// web listener. The two surfaces use separate cookies and never accept
	// each other's session identifiers.
	Kiosk bool
	// Created is the absolute session origin time used for diagnostics.
	Created time.Time
	// IdleTimeout and IdleExpires apply only to authenticated kiosk sessions.
	// A zero IdleExpires means the session has no idle deadline (web or guest).
	IdleTimeout time.Duration
	IdleExpires time.Time
}

type stateDocument struct {
	SchemaVersion int             `json:"schema_version"`
	Password      *passwordRecord `json:"password,omitempty"`
}

// Store holds the password record, setup token, sessions, and limiter.
type Store struct {
	mu             sync.Mutex
	secrets        string
	statePath      string
	setupTokenPath string
	setupToken     string
	password       *passwordRecord
	sessions       map[string]*Session
	limiter        *rateLimiter
	now            func() time.Time
	random         io.Reader
	iterations     int
	sessionTTL     time.Duration
}

// Open loads the secrets file and the authentication state. It fails closed
// when neither an administrator password nor a setup token is available.
func Open(options Options) (*Store, error) {
	if options.StatePath == "" {
		return nil, errors.New("auth: state path is required")
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Random == nil {
		options.Random = rand.Reader
	}
	if options.Iterations == 0 {
		options.Iterations = PasswordIterations
	}
	if options.SessionTTL <= 0 {
		options.SessionTTL = DefaultSessionTTL
	}

	setupTokenPath := options.SetupTokenPath
	if setupTokenPath == "" {
		setupTokenPath = secretstore.SetupTokenPath(filepath.Dir(options.StatePath))
	}
	store := &Store{
		secrets:        options.SecretsPath,
		statePath:      options.StatePath,
		setupTokenPath: setupTokenPath,
		setupToken:     options.SetupToken,
		sessions:       make(map[string]*Session),
		limiter:        newRateLimiter(options.RateLimit, options.Now),
		now:            options.Now,
		random:         options.Random,
		iterations:     options.Iterations,
		sessionTTL:     options.SessionTTL,
	}

	if options.SecretsPath != "" {
		document, err := secretstore.Load(options.SecretsPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err == nil {
			if store.setupToken == "" {
				store.setupToken = document.SetupToken
			}
		}
	}

	if err := store.loadState(); err != nil {
		return nil, err
	}
	if store.password == nil && store.setupToken == "" {
		return nil, errors.New("auth: no administrator password or setup token; rerun first boot")
	}
	return store, nil
}

func (s *Store) loadState() error {
	data, err := os.ReadFile(s.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var document stateDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("auth: parse %s: %w", s.statePath, err)
	}
	if document.SchemaVersion != 1 {
		return fmt.Errorf("auth: unsupported state schema version %d", document.SchemaVersion)
	}
	if document.Password != nil {
		record := *document.Password
		s.password = &record
	}
	if info, statErr := os.Stat(s.statePath); statErr == nil && info.Mode().Perm() != 0o600 {
		if chmodErr := os.Chmod(s.statePath, 0o600); chmodErr != nil {
			return chmodErr
		}
	}
	return nil
}

// SetupRequired reports whether the owner still needs the one-time token.
func (s *Store) SetupRequired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.password == nil && s.setupToken != ""
}

// CompleteSetup validates the setup token or short code, stores the password
// hash, removes both credentials from secrets.yaml, and returns an
// authenticated session.
func (s *Store) CompleteSetup(credential, password, remote string) (*Session, error) {
	return s.completeSetup(credential, password, remote, false, 0)
}

// CompleteSetupKiosk is CompleteSetup for the kiosk listener. It creates a
// kiosk-scoped authenticated session with the configured idle deadline; the
// 12-hour absolute cap still applies.
func (s *Store) CompleteSetupKiosk(credential, password, remote string, idle time.Duration) (*Session, error) {
	return s.completeSetup(credential, password, remote, true, idle)
}

func (s *Store) completeSetup(credential, password, remote string, kiosk bool, idle time.Duration) (*Session, error) {
	address := remoteAddress(remote)
	if !s.limiter.allow(address) {
		return nil, ErrRateLimited
	}

	s.mu.Lock()
	if s.password != nil {
		s.mu.Unlock()
		return nil, ErrSetupComplete
	}
	expected := s.setupToken
	s.mu.Unlock()

	shortHash := ""
	var shortExpires time.Time
	if s.secrets != "" {
		document, err := secretstore.Load(s.secrets)
		if err != nil {
			return nil, fmt.Errorf("auth: read setup credentials: %w", err)
		}
		expected = strings.TrimSpace(document.SetupToken)
		shortHash = document.SetupShortCodeHash
		shortExpires, _ = time.Parse(time.RFC3339, document.SetupShortCodeExpires)
	}

	normalized := setupqr.NormalizeToken(credential)
	tokenValid := expected != "" && secureEqual(normalized, expected)
	shortValid := setupqr.ShortCodeMatches(credential, shortHash, shortExpires, s.now())
	if !tokenValid && !shortValid {
		s.limiter.fail(address)
		return nil, ErrInvalidSetupToken
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	record, err := newPasswordRecord(password, s.iterations, s.random)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.password != nil {
		return nil, ErrSetupComplete
	}
	if err := s.saveState(stateDocument{SchemaVersion: 1, Password: &record}); err != nil {
		return nil, err
	}
	s.password = &record
	s.setupToken = ""
	s.limiter.success(address)
	if s.secrets != "" {
		if err := secretstore.ClearSetupToken(s.secrets); err != nil {
			return nil, fmt.Errorf("auth: clear setup token: %w", err)
		}
	}
	if err := secretstore.RemoveSetupTokenFile(s.setupTokenPath); err != nil {
		return nil, fmt.Errorf("auth: remove setup token file: %w", err)
	}
	var session *Session
	if kiosk {
		session, err = s.createKioskSessionLocked(true, idle)
	} else {
		session, err = s.createSessionLocked(true)
	}
	if err != nil {
		return nil, err
	}
	return session, nil
}

// IssueShortCode creates a separate short fallback code and stores only its
// hash and expiry in secrets.yaml. The caller prints the plaintext once.
func IssueShortCode(secretsPath string, now time.Time, random io.Reader) (string, time.Time, error) {
	if secretsPath == "" {
		return "", time.Time{}, errors.New("auth: secrets path is required for a short code")
	}
	if now.IsZero() {
		now = time.Now()
	}
	document, err := secretstore.Load(secretsPath)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: read secrets for short code: %w", err)
	}
	if strings.TrimSpace(document.SetupToken) == "" {
		return "", time.Time{}, errors.New("auth: setup is already complete; no short code is available")
	}
	code, err := setupqr.NewShortCode(random)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: generate short code: %w", err)
	}
	expires := now.UTC().Add(ShortCodeTTL).Truncate(time.Second)
	document.SetupShortCodeHash = setupqr.HashShortCode(code)
	document.SetupShortCodeExpires = expires.Format(time.RFC3339)
	if err := secretstore.Save(secretsPath, document); err != nil {
		return "", time.Time{}, fmt.Errorf("auth: store short code: %w", err)
	}
	return code, expires, nil
}

// Login validates the administrator username and password. Unknown users and
// wrong passwords return the same error.
func (s *Store) Login(username, password, remote string) (*Session, error) {
	return s.login(username, password, remote, false, 0)
}

// LoginKiosk validates the same administrator credential on the kiosk
// listener and creates a kiosk-scoped session with the given idle timeout.
func (s *Store) LoginKiosk(username, password, remote string, idle time.Duration) (*Session, error) {
	return s.login(username, password, remote, true, idle)
}

func (s *Store) login(username, password, remote string, kiosk bool, idle time.Duration) (*Session, error) {
	address := remoteAddress(remote)
	if !s.limiter.allow(address) {
		return nil, ErrRateLimited
	}

	s.mu.Lock()
	record := s.password
	s.mu.Unlock()
	valid := strings.EqualFold(strings.TrimSpace(username), AdministratorUsername) &&
		record != nil && verifyPassword(*record, password)
	if !valid {
		s.limiter.fail(address)
		return nil, ErrInvalidCredentials
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.limiter.success(address)
	if kiosk {
		return s.createKioskSessionLocked(true, idle)
	}
	return s.createSessionLocked(true)
}

// NewGuestSession creates the unauthenticated session that carries the CSRF
// token for the login and setup forms.
func (s *Store) NewGuestSession() (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createSessionLocked(false)
}

// NewKioskGuestSession creates a guest session scoped to the kiosk listener
// for its login and setup CSRF tokens.
func (s *Store) NewKioskGuestSession() (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createKioskSessionLocked(false, 0)
}

func (s *Store) createSessionLocked(authenticated bool) (*Session, error) {
	s.pruneLocked()
	id, err := randomValue(s.random)
	if err != nil {
		return nil, err
	}
	csrf, err := randomValue(s.random)
	if err != nil {
		return nil, err
	}
	now := s.now()
	session := &Session{
		ID:            id,
		CSRF:          csrf,
		Authenticated: authenticated,
		Expires:       now.Add(s.sessionTTL),
		Created:       now,
		Kiosk:         false,
	}
	s.sessions[id] = session
	return session, nil
}

func (s *Store) createKioskSessionLocked(authenticated bool, idle time.Duration) (*Session, error) {
	s.pruneLocked()
	id, err := randomValue(s.random)
	if err != nil {
		return nil, err
	}
	csrf, err := randomValue(s.random)
	if err != nil {
		return nil, err
	}
	now := s.now()
	session := &Session{
		ID:            id,
		CSRF:          csrf,
		Authenticated: authenticated,
		Expires:       now.Add(s.sessionTTL),
		Created:       now,
		Kiosk:         true,
	}
	if authenticated {
		if idle <= 0 {
			idle = DefaultKioskIdleTimeout
		}
		session.IdleTimeout = idle
		session.IdleExpires = now.Add(idle)
		if session.Expires.Before(session.IdleExpires) {
			session.IdleExpires = session.Expires
		}
	}
	s.sessions[id] = session
	return session, nil
}

// Session returns the unexpired web session named by the request cookie. A
// kiosk session identifier is never accepted on the web surface.
func (s *Store) Session(r *http.Request) *Session {
	if r == nil {
		return nil
	}
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	return s.sessionByID(cookie.Value, false)
}

// KioskSession returns the unexpired kiosk session named by the kiosk cookie.
// It enforces both the 12-hour absolute cap and the kiosk idle deadline and
// treats an idle-expired session as ended (revoking it).
func (s *Store) KioskSession(r *http.Request) *Session {
	if r == nil {
		return nil
	}
	cookie, err := r.Cookie(KioskSessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	return s.sessionByID(cookie.Value, true)
}

// SessionByID validates a session for media revalidation without extending
// its idle deadline. kiosk selects the surface whose session is expected.
func (s *Store) SessionByID(id string, kiosk bool) *Session {
	if id == "" {
		return nil
	}
	return s.sessionByID(id, kiosk)
}

func (s *Store) sessionByID(id string, kiosk bool) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.sessions[id]
	if session == nil || session.Kiosk != kiosk {
		return nil
	}
	now := s.now()
	if !session.Expires.After(now) {
		delete(s.sessions, id)
		return nil
	}
	if session.IdleExpires != (time.Time{}) && !session.IdleExpires.After(now) {
		delete(s.sessions, id)
		return nil
	}
	copy := *session
	return &copy
}

// TouchKiosk records an authenticated kiosk user interaction and extends the
// idle deadline, never beyond the absolute session expiry. It returns the
// updated session, or false when the session has ended. Automatic polling,
// media and background requests must not call this method.
func (s *Store) TouchKiosk(session *Session, idle time.Duration) (*Session, bool) {
	if session == nil || session.ID == "" || !session.Kiosk || !session.Authenticated {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.sessions[session.ID]
	if current == nil || !current.Kiosk || !current.Authenticated {
		return nil, false
	}
	now := s.now()
	if !current.Expires.After(now) {
		delete(s.sessions, current.ID)
		return nil, false
	}
	if !current.IdleExpires.IsZero() && !current.IdleExpires.After(now) {
		delete(s.sessions, current.ID)
		return nil, false
	}
	if idle <= 0 {
		idle = current.IdleTimeout
	}
	if idle <= 0 {
		idle = DefaultKioskIdleTimeout
	}
	current.IdleTimeout = idle
	expiry := now.Add(idle)
	if current.Expires.Before(expiry) {
		expiry = current.Expires
	}
	current.IdleExpires = expiry
	copy := *current
	return &copy, true
}

// ValidateCSRF compares a submitted token with the session token.
func (s *Store) ValidateCSRF(session *Session, token string) bool {
	if session == nil || token == "" {
		return false
	}
	s.mu.Lock()
	current := s.sessions[session.ID]
	s.mu.Unlock()
	if current == nil || !current.Expires.After(s.now()) {
		return false
	}
	return secureEqual(current.CSRF, token)
}

// Logout removes the session from the server-side store.
func (s *Store) Logout(session *Session) {
	if session == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, session.ID)
}

// SetCookie writes the session cookie. The cookie is always Secure,
// HttpOnly, and SameSite=Strict.
func (s *Store) SetCookie(w http.ResponseWriter, session *Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    session.ID,
		Path:     "/ui",
		Expires:  session.Expires,
		MaxAge:   int(s.sessionTTL / time.Second),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearCookie expires the web browser session cookie.
func (s *Store) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/ui",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

// SetKioskCookie writes the kiosk session cookie. It has the same Secure,
// HttpOnly, SameSite=Strict flags as the web cookie but a distinct name.
func (s *Store) SetKioskCookie(w http.ResponseWriter, session *Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     KioskSessionCookieName,
		Value:    session.ID,
		Path:     "/ui",
		Expires:  session.Expires,
		MaxAge:   int(s.sessionTTL / time.Second),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearKioskCookie expires the kiosk session cookie.
func (s *Store) ClearKioskCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     KioskSessionCookieName,
		Value:    "",
		Path:     "/ui",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

// SetupToken returns the one-time setup token while setup is still pending.
func (s *Store) SetupToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.password != nil {
		return ""
	}
	return strings.TrimSpace(s.setupToken)
}

// IssueShortCode rotates the short setup fallback code for the kiosk setup
// block using this store's clock and secrets path. The plaintext is returned
// once; only its hash and expiry are stored.
func (s *Store) IssueShortCode() (string, time.Time, error) {
	if strings.TrimSpace(s.secrets) == "" {
		return "", time.Time{}, errors.New("auth: secrets path is required for a short code")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.password != nil {
		return "", time.Time{}, ErrSetupComplete
	}
	return IssueShortCode(s.secrets, s.now(), s.random)
}

// SessionFromContext returns the session attached by the UI middleware.
func SessionFromContext(ctx context.Context) *Session {
	session, _ := ctx.Value(sessionContextKey{}).(*Session)
	return session
}

// WithSession attaches a session to a request context.
func WithSession(ctx context.Context, session *Session) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, session)
}

type sessionContextKey struct{}

// PasswordConfigured reports whether the administrator password hash exists in
// the state file. It is used by the explicit setup-token command to refuse to
// print a token after setup has completed.
func PasswordConfigured(statePath string) (bool, error) {
	data, err := os.ReadFile(statePath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var document stateDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return false, fmt.Errorf("auth: parse %s: %w", statePath, err)
	}
	if document.SchemaVersion != 1 {
		return false, fmt.Errorf("auth: unsupported state schema version %d", document.SchemaVersion)
	}
	return document.Password != nil, nil
}

func (s *Store) saveState(document stateDocument) error {
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return secretstore.WriteFileAtomic(s.statePath, data, 0o600)
}

func (s *Store) pruneLocked() {
	now := s.now()
	for id, session := range s.sessions {
		if !session.Expires.After(now) ||
			(!session.IdleExpires.IsZero() && !session.IdleExpires.After(now)) {
			delete(s.sessions, id)
		}
	}
}

func secureEqual(first, second string) bool {
	firstSum := sha256.Sum256([]byte(first))
	secondSum := sha256.Sum256([]byte(second))
	return subtle.ConstantTimeCompare(firstSum[:], secondSum[:]) == 1
}

func randomValue(reader io.Reader) (string, error) {
	var value [32]byte
	if _, err := io.ReadFull(reader, value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return ErrWeakPassword
	}
	return nil
}
