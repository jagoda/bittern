package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestKioskSessionCookieIdleAndAbsoluteCap(t *testing.T) {
	store, _, _, clock := testStore(t, "setup-token-value-0123456789", DefaultRateLimitPolicy())
	session, err := store.CompleteSetupKiosk("setup-token-value-0123456789", testPassword, "127.0.0.1:1", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !session.Authenticated || !session.Kiosk || session.IdleExpires.IsZero() {
		t.Fatalf("kiosk setup session = %+v", session)
	}
	if !session.IdleExpires.Equal(clock.Add(5 * time.Minute)) {
		t.Fatalf("idle expiry = %v, want %v", session.IdleExpires, clock.Add(5*time.Minute))
	}
	recorder := httptest.NewRecorder()
	store.SetKioskCookie(recorder, session)
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != KioskSessionCookieName ||
		!cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode ||
		cookies[0].Path != "/ui" {
		t.Fatalf("kiosk cookie = %+v", cookies)
	}
	cookie := cookies[0]

	request := httptest.NewRequest(http.MethodGet, "/ui/status", nil)
	request.AddCookie(cookie)
	if got := store.KioskSession(request); got == nil || got.ID != session.ID {
		t.Fatal("valid kiosk session was rejected")
	}
	// A kiosk session id is never accepted by the web session reader.
	webRequest := httptest.NewRequest(http.MethodGet, "/ui/status", nil)
	webRequest.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session.ID})
	if got := store.Session(webRequest); got != nil {
		t.Fatal("kiosk session id was accepted as a web session")
	}

	// Idle expiry revokes the session even before the absolute cap.
	*clock = clock.Add(5*time.Minute + time.Second)
	if got := store.KioskSession(request); got != nil {
		t.Fatal("idle-expired kiosk session was accepted")
	}
	if got := store.SessionByID(session.ID, true); got != nil {
		t.Fatal("idle-expired kiosk session survived for revalidation")
	}

	// Reopening a fresh session allows interaction to extend idle, never
	// past the absolute 12-hour session expiry.
	*clock = clock.Add(time.Hour)
	second, err := store.LoginKiosk(AdministratorUsername, testPassword, "127.0.0.1:2", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Kiosk || !second.Authenticated {
		t.Fatalf("kiosk login session = %+v", second)
	}
	*clock = clock.Add(4 * time.Minute)
	touched, ok := store.TouchKiosk(second, 5*time.Minute)
	if !ok {
		t.Fatal("valid kiosk session could not be touched")
	}
	if want := clock.Add(5 * time.Minute); !touched.IdleExpires.Equal(want) {
		t.Fatalf("touched idle expiry = %v, want %v", touched.IdleExpires, want)
	}
	// Guest kiosk sessions never carry an idle deadline and cannot be touched
	// into an authenticated state.
	guest, err := store.NewKioskGuestSession()
	if err != nil {
		t.Fatal(err)
	}
	if guest.Authenticated || !guest.Kiosk || !guest.IdleExpires.IsZero() {
		t.Fatalf("kiosk guest session = %+v", guest)
	}
	if _, ok := store.TouchKiosk(guest, 5*time.Minute); ok {
		t.Fatal("a guest session was treated as an authenticated kiosk interaction")
	}

	// The absolute cap still wins when the idle timeout is the full 12 hours.
	*clock = clock.Add(2 * time.Hour)
	third, err := store.LoginKiosk(AdministratorUsername, testPassword, "127.0.0.1:3", 12*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// testStore uses a one hour absolute session TTL; the idle timeout is
	// capped to that expiry rather than extending past it.
	*clock = clock.Add(59 * time.Minute)
	touched, ok = store.TouchKiosk(third, 12*time.Hour)
	if !ok {
		t.Fatal("session inside absolute cap could not be touched")
	}
	if !touched.IdleExpires.Equal(third.Expires) {
		t.Fatalf("idle expiry %v passed the absolute cap %v", touched.IdleExpires, third.Expires)
	}
	*clock = clock.Add(2 * time.Minute)
	if _, ok := store.TouchKiosk(third, 12*time.Hour); ok {
		t.Fatal("session past the absolute cap was touched")
	}
}

func TestKioskLoginUsesSameCredentialAndRateLimit(t *testing.T) {
	store, _, _, _ := testStore(t, "setup-token-value-0123456789", RateLimitPolicy{
		PerAddress: 2,
		Global:     10,
		Window:     time.Minute,
		Lockout:    time.Minute,
	})
	if _, err := store.CompleteSetup("setup-token-value-0123456789", testPassword, "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := store.LoginKiosk(AdministratorUsername, "wrong", "192.0.2.2:2", time.Minute); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong kiosk attempt %d error = %v", attempt, err)
		}
	}
	if _, err := store.LoginKiosk(AdministratorUsername, testPassword, "192.0.2.2:2", time.Minute); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("locked kiosk login error = %v", err)
	}
	session, err := store.LoginKiosk(AdministratorUsername, testPassword, "192.0.2.3:3", time.Minute)
	if err != nil || !session.Kiosk || !session.Authenticated {
		t.Fatalf("kiosk login = %+v, %v", session, err)
	}
}

func TestKioskIdleDoesNotAffectWebSessions(t *testing.T) {
	store, _, _, clock := testStore(t, "setup-token-value-0123456789", DefaultRateLimitPolicy())
	if _, err := store.CompleteSetup("setup-token-value-0123456789", testPassword, "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	web, err := store.Login(AdministratorUsername, testPassword, "127.0.0.1:2")
	if err != nil {
		t.Fatal(err)
	}
	kiosk, err := store.LoginKiosk(AdministratorUsername, testPassword, "192.0.2.3:3", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(2 * time.Minute)
	if got := store.SessionByID(kiosk.ID, true); got != nil {
		t.Fatal("kiosk session did not expire at its idle timeout")
	}
	if got := store.SessionByID(web.ID, false); got == nil || got.ID != web.ID {
		t.Fatal("web session was affected by the kiosk idle timeout")
	}
}

func TestSetupTokenAndShortCodeStoreMethods(t *testing.T) {
	const token = "setup-token-value-0123456789"
	store, _, _, _ := testStore(t, token, DefaultRateLimitPolicy())
	if got := store.SetupToken(); got != token {
		t.Fatalf("SetupToken() = %q, want token", got)
	}
	code, expires, err := store.IssueShortCode()
	if err != nil {
		t.Fatal(err)
	}
	if code == "" || expires.IsZero() {
		t.Fatalf("short code = %q expires = %v", code, expires)
	}
	if _, err := store.CompleteSetup(code, testPassword, "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	if got := store.SetupToken(); got != "" {
		t.Fatalf("SetupToken() after setup = %q, want empty", got)
	}
	if _, _, err := store.IssueShortCode(); !errors.Is(err, ErrSetupComplete) {
		t.Fatalf("IssueShortCode after setup = %v, want ErrSetupComplete", err)
	}
}
