package kinopub

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chromedp/cdproto/network"
)

func TestBrowserSessionUsesOnlyWebsiteCookie(t *testing.T) {
	const credential = "site-session"
	var requests atomic.Int32
	website := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		cookie, err := r.Cookie("token")
		if err != nil || cookie.Value != credential {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Has("access_token") {
			t.Error("browser credential must not be sent in the query")
		}
		switch r.URL.Path {
		case "/api/v1/history":
			io.WriteString(w, `{"history":[],"pagination":{"current":1,"total":0,"perpage":1}}`)
		case "/api/v1/bookmarks":
			io.WriteString(w, `{"status":200,"items":[]}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer website.Close()

	store := SessionStore{Path: filepath.Join(t.TempDir(), "session.json"), BaseURL: "http://127.0.0.1:1", siteURL: website.URL}
	client := store.Client()
	if err := client.CheckConnection(t.Context()); err == nil || !strings.Contains(err.Error(), "session is missing") {
		t.Fatalf("expected missing-session error, got %v", err)
	}
	if err := store.saveBrowserSession(t.Context(), credential); err != nil {
		t.Fatal(err)
	}
	if err := store.saveBrowserSession(t.Context(), "invalid-session"); err == nil || !strings.Contains(err.Error(), "login again") {
		t.Fatalf("expected a new login to be required, got %v", err)
	}
	if _, err := client.Folders(t.Context()); err != nil {
		t.Fatalf("existing MCP client could not load the confirmed browser session: %v", err)
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("got %d website API requests, want 3", got)
	}
}

func TestBrowserSessionTokenScope(t *testing.T) {
	cookies := []*network.Cookie{
		{Name: "token", Domain: "kino.watch.example", Secure: true, HTTPOnly: true, Value: "other-site"},
		{Name: "token", Domain: "kino.watch", Value: "insecure"},
		{Name: "_identity", Domain: "kino.watch", Secure: true, HTTPOnly: true, Value: "other-cookie"},
		{Name: "token", Domain: ".kino.watch", Secure: true, HTTPOnly: true, Value: "site-session"},
	}
	if value := browserSessionToken(cookies[:3]); value != "" {
		t.Error("accepted an unrelated cookie")
	}
	if value := browserSessionToken(cookies); value != "site-session" {
		t.Error("did not select the KinoPub session cookie")
	}
}

func TestWebsiteCookieStaysOnOrigin(t *testing.T) {
	var received atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Store(true)
	}))
	defer other.Close()
	website := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer website.Close()
	client := newClient(BaseURL)
	client.siteURL = website.URL
	client.auth = func(context.Context) (authorization, error) {
		return authorization{token: "site-session", browser: true}, nil
	}
	err := client.CheckConnection(t.Context())
	if err == nil || received.Load() {
		t.Fatal("website redirect was followed")
	}
}
