package kinopub

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeviceLoginAndConcurrentRefresh(t *testing.T) {
	var polls, refreshes atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodPost || q.Get("client_id") != "test-client" || q.Get("client_secret") != "test-secret" {
			t.Error("unexpected OAuth request")
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		switch r.URL.Path + ":" + q.Get("grant_type") {
		case "/oauth2/device:device_code":
			io.WriteString(w, `{"code":"internal-code","user_code":"ABCD123","verification_uri":"https://kino.watch/device","interval":1,"expires_in":60}`)
		case "/oauth2/device:device_token":
			if q.Get("code") != "internal-code" {
				t.Error("unexpected device code")
			}
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"access_token":"first-access","refresh_token":"first-refresh","expires_in":3600}`)
		case "/oauth2/token:refresh_token":
			refreshes.Add(1)
			if q.Get("refresh_token") != "first-refresh" {
				t.Error("unexpected refresh token")
			}
			io.WriteString(w, `{"access_token":"next-access","refresh_token":"next-refresh","expires_in":3600}`)
		default:
			t.Errorf("unexpected OAuth method %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "config", "session.json")
	store := SessionStore{Path: path, BaseURL: api.URL}
	var terminal bytes.Buffer
	if err := store.Login(ctx, "test-client", "test-secret", &terminal); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(terminal.String(), "ABCD123") || !strings.Contains(terminal.String(), "https://kino.watch/device") {
		t.Fatal("login did not display the URL and user code")
	}
	for _, private := range []string{"test-secret", "internal-code", "first-access", "first-refresh"} {
		if strings.Contains(terminal.String(), private) {
			t.Fatalf("login displayed %s", private)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("invalid session permissions: %v", info.Mode().Perm())
	}
	if token, err := store.authorization(ctx); token.token != "first-access" || err != nil {
		t.Fatalf("could not read saved token: %v", err)
	}

	state, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	state.ExpiresAt = time.Now().Add(-time.Minute)
	if err := store.save(state); err != nil {
		t.Fatal(err)
	}

	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			other := SessionStore{Path: path, BaseURL: api.URL}
			if token, err := other.authorization(ctx); token.token != "next-access" || err != nil {
				t.Errorf("could not read refreshed token: %v", err)
			}
		})
	}
	group.Wait()
	if refreshes.Load() != 1 {
		t.Errorf("tokens were refreshed %d times", refreshes.Load())
	}
	updated, err := store.load()
	if err != nil || updated.RefreshToken != "next-refresh" {
		t.Fatalf("new refresh token was not stored: %v", err)
	}
}

func TestAPIRequestDoesNotFollowRedirect(t *testing.T) {
	var followed atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		followed.Store(true)
	}))
	defer other.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusTemporaryRedirect)
	}))
	defer api.Close()

	client := NewClient(api.URL, func(context.Context) (string, error) { return "private-token", nil })
	_, err := client.Search(t.Context(), "film", PageRequest{})
	if err == nil || strings.Contains(err.Error(), "private-token") || followed.Load() {
		t.Errorf("unsafe redirect handling: followed=%t error=%v", followed.Load(), err)
	}
}

func TestImportTokenChecksHistoryBeforeReplacingSession(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/v1/history" || q.Get("page") != "1" || q.Get("perpage") != "1" {
			t.Error("expected the first history page with one entry")
		}
		if q.Get("access_token") != "working-token" {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"history":[],"pagination":{"current":1,"total":0,"perpage":1}}`)
	}))
	defer api.Close()

	ctx := t.Context()
	store := SessionStore{Path: filepath.Join(t.TempDir(), "config", "session.json"), BaseURL: api.URL}
	if err := store.ImportToken(ctx, "working-token"); err != nil {
		t.Fatal(err)
	}
	if err := store.ImportToken(ctx, "expired-token"); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected the expired token to be rejected, got %v", err)
	}
	token, err := store.authorization(ctx)
	if err != nil || token.token != "working-token" {
		t.Fatalf("the failed login replaced the saved token: %v", err)
	}
}
