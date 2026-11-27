package kinopub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

type SessionStore struct {
	Path    string
	BaseURL string
	siteURL string // Override in tests.
}

type session struct {
	ClientID     string    `json:"client_id,omitempty"`
	ClientSecret string    `json:"client_secret,omitempty"`
	AccessToken  string    `json:"access_token,omitempty"`
	BrowserToken string    `json:"browser_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type oauthResponse struct {
	Code            string `json:"code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
	AccessToken     string `json:"access_token"`
	RefreshToken    string `json:"refresh_token"`
	Error           string `json:"error"`
}

func (s *SessionStore) Login(ctx context.Context, clientID, clientSecret string, terminal io.Writer) error {
	state := session{ClientID: clientID, ClientSecret: clientSecret}
	client := NewClient(s.BaseURL, nil)
	device, err := client.oauth(ctx, state, "device", url.Values{"grant_type": {"device_code"}})
	if err != nil {
		return err
	}
	verification, err := url.Parse(device.VerificationURI)
	if err != nil || verification.Scheme != "https" || verification.Host == "" || verification.User != nil ||
		device.Code == "" || device.UserCode == "" || device.ExpiresIn <= 0 {
		return errors.New("KinoPub returned an invalid device code")
	}

	interval := time.Duration(max(device.Interval, 1)) * time.Second
	if device.Interval <= 0 {
		interval = 5 * time.Second
	}
	fmt.Fprintf(terminal, "Откройте %s и введите код %q.\n", verification, device.UserCode)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(device.ExpiresIn)*time.Second)
	defer cancel()

	request := url.Values{"grant_type": {"device_token"}, "code": {device.Code}}
	for {
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("KinoPub device login: %w", ctx.Err())
		case <-timer.C:
		}

		tokens, err := client.oauth(ctx, state, "device", request)
		if errors.Is(err, errAuthorizationPending) {
			continue
		}
		if errors.Is(err, errSlowDown) {
			interval += 5 * time.Second
			continue
		}
		if err != nil {
			return err
		}
		if err := state.update(tokens); err != nil {
			return err
		}
		unlock, err := s.lock(ctx)
		if err != nil {
			return err
		}
		defer unlock()
		if err := s.save(state); err != nil {
			return err
		}
		fmt.Fprintln(terminal, "Вход выполнен.")
		return nil
	}
}

// ImportToken verifies access before replacing any existing session.
func (s *SessionStore) ImportToken(ctx context.Context, token string) error {
	if token == "" {
		return errors.New("KinoPub access token is required")
	}
	client := NewClient(s.BaseURL, func(context.Context) (string, error) { return token, nil })
	if err := client.CheckConnection(ctx); err != nil {
		return err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.save(session{AccessToken: token})
}

// Client loads the current session for each request so the MCP server can keep running across logins.
func (s *SessionStore) Client() *Client {
	client := newClient(s.BaseURL)
	if s.siteURL != "" {
		client.siteURL = s.siteURL
	}
	client.auth = s.authorization
	return client
}

func (s *SessionStore) authorization(ctx context.Context) (authorization, error) {
	state, err := s.load()
	if err != nil {
		return authorization{}, err
	}
	if auth := state.active(); auth.token != "" {
		return auth, nil
	}

	// Multiple MCP processes can share a login. Only one may rotate the refresh token.
	unlock, err := s.lock(ctx)
	if err != nil {
		return authorization{}, err
	}
	defer unlock()
	state, err = s.load()
	if err != nil {
		return authorization{}, err
	}
	if auth := state.active(); auth.token != "" {
		return auth, nil
	}

	client := NewClient(s.BaseURL, nil)
	tokens, err := client.oauth(ctx, state, "token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {state.RefreshToken},
	})
	if err != nil {
		return authorization{}, fmt.Errorf("KinoPub token refresh failed; if the session expired, run kinopub-mcp login: %w", err)
	}
	if err := state.update(tokens); err != nil {
		return authorization{}, err
	}
	if err := s.save(state); err != nil {
		return authorization{}, err
	}
	return authorization{token: state.AccessToken}, nil
}

func (s session) active() authorization {
	if s.BrowserToken != "" {
		return authorization{token: s.BrowserToken, browser: true}
	}
	if s.valid() {
		return authorization{token: s.AccessToken}
	}
	return authorization{}
}

func (s session) valid() bool {
	return s.AccessToken != "" && (s.ExpiresAt.IsZero() || time.Until(s.ExpiresAt) > 30*time.Second)
}

func (s *session) update(out oauthResponse) error {
	if out.AccessToken == "" || out.RefreshToken == "" || out.ExpiresIn <= 0 {
		return errors.New("KinoPub returned incomplete OAuth tokens")
	}
	s.AccessToken = out.AccessToken
	s.RefreshToken = out.RefreshToken
	s.ExpiresAt = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	return nil
}

func (s *SessionStore) load() (session, error) {
	var state session
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return state, errors.New("KinoPub session is missing; run kinopub-mcp login or kinopub-mcp login --token in your terminal")
	}
	if err != nil {
		return state, fmt.Errorf("read KinoPub session: %w", err)
	}
	if json.Unmarshal(data, &state) != nil || !state.usable() {
		return session{}, errors.New("invalid KinoPub session; run kinopub-mcp login again")
	}
	return state, nil
}

func (s session) usable() bool {
	if s.BrowserToken != "" {
		return s.AccessToken == "" && s.ExpiresAt.IsZero() && s.ClientID == "" && s.ClientSecret == "" && s.RefreshToken == ""
	}
	if s.AccessToken == "" {
		return false
	}
	if s.ExpiresAt.IsZero() {
		return s.ClientID == "" && s.ClientSecret == "" && s.RefreshToken == ""
	}
	return s.ClientID != "" && s.ClientSecret != "" && s.RefreshToken != ""
}

func (s *SessionStore) lock(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return nil, fmt.Errorf("create KinoPub config directory: %w", err)
	}
	lock := flock.New(s.Path + ".lock")
	ok, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return nil, fmt.Errorf("lock KinoPub session: %w", err)
	}
	if !ok {
		return nil, errors.New("could not lock KinoPub session")
	}
	return func() { _ = lock.Close() }, nil
}

func (s *SessionStore) save(state session) error {
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".session-*")
	if err != nil {
		return fmt.Errorf("create KinoPub session file: %w", err)
	}
	defer os.Remove(f.Name())

	writeErr := json.NewEncoder(f).Encode(state)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write KinoPub session file: %w", err)
	}
	if err := os.Rename(f.Name(), s.Path); err != nil {
		return fmt.Errorf("replace KinoPub session file: %w", err)
	}
	return nil
}

var (
	errAuthorizationPending = errors.New("KinoPub device authorization is pending")
	errSlowDown             = errors.New("KinoPub requested slower polling")
)

func (c *Client) oauth(ctx context.Context, state session, path string, query url.Values) (oauthResponse, error) {
	var out oauthResponse
	query.Set("client_id", state.ClientID)
	query.Set("client_secret", state.ClientSecret)
	body, status, err := c.request(ctx, http.MethodPost, c.baseURL, "/oauth2/"+path, query, nil, "")
	if err != nil {
		return out, err
	}
	if json.Unmarshal(body, &out) != nil {
		return out, fmt.Errorf("KinoPub OAuth returned an invalid response (HTTP %d)", status)
	}
	switch out.Error {
	case "authorization_pending":
		return out, errAuthorizationPending
	case "slow_down":
		return out, errSlowDown
	case "invalid_client":
		return out, errors.New("KinoPub rejected the OAuth client credentials")
	case "invalid_grant", "expired_token", "access_denied":
		return out, errors.New("KinoPub denied or expired the OAuth grant")
	case "":
		if status >= 200 && status < 300 {
			return out, nil
		}
	}
	return out, fmt.Errorf("KinoPub OAuth failed (HTTP %d)", status)
}
