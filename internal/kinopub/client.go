package kinopub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

const (
	BaseURL         = "https://api.service-kp.com"
	SiteURL         = "https://kino.watch"
	maxResponseSize = 16 << 20
)

type authorization struct {
	token   string
	browser bool
}

type Client struct {
	baseURL string
	siteURL string
	http    *http.Client
	auth    func(context.Context) (authorization, error)
}

func NewClient(baseURL string, token func(context.Context) (string, error)) *Client {
	client := newClient(baseURL)
	if token != nil {
		client.auth = func(ctx context.Context) (authorization, error) {
			value, err := token(ctx)
			return authorization{token: value}, err
		}
	}
	return client
}

func newClient(baseURL string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		baseURL: baseURL,
		siteURL: SiteURL,
		http: &http.Client{
			Timeout: 25 * time.Second,
			Jar:     jar,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) request(ctx context.Context, method, baseURL, path string, query, form url.Values, browserToken string) ([]byte, int, error) {
	endpoint := baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, errors.New("could not construct KinoPub API request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	if browserToken != "" {
		if err := (&http.Cookie{Name: "token", Value: browserToken}).Valid(); err != nil {
			return nil, 0, errors.New("invalid KinoPub browser session; run kinopub-mcp login again")
		}
		req.AddCookie(&http.Cookie{Name: "token", Value: browserToken})
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		// Transport errors may include the request URL and its credentials.
		return nil, 0, fmt.Errorf("KinoPub API %s: network request failed", path)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil || len(body) > maxResponseSize {
		return nil, 0, fmt.Errorf("KinoPub API %s: unreadable or oversized response", path)
	}
	return body, resp.StatusCode, nil
}

func (c *Client) call(ctx context.Context, method, path string, query, form url.Values, out any) error {
	auth, err := c.auth(ctx)
	if err != nil {
		return err
	}
	baseURL, prefix, browserToken := c.baseURL, "/v1/", ""
	if auth.browser {
		baseURL, prefix, browserToken = c.siteURL, "/api/v1/", auth.token
	} else {
		if query == nil {
			query = make(url.Values)
		}
		query.Set("access_token", auth.token)
	}
	body, status, err := c.request(ctx, method, baseURL, prefix+path, query, form, browserToken)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		if auth.browser {
			return errors.New("KinoPub browser session expired; run kinopub-mcp login again")
		}
		return errors.New("KinoPub rejected the access token; run kinopub-mcp login --oauth, import a new token with login --token, or replace KINOPUB_ACCESS_TOKEN")
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("KinoPub API %s: HTTP %d", path, status)
	}
	if len(bytes.TrimSpace(body)) == 0 && out == nil {
		return nil
	}
	var envelope struct {
		Status int `json:"status"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("KinoPub API %s: invalid JSON response", path)
	}
	if envelope.Status != 0 && (envelope.Status < 200 || envelope.Status >= 300) {
		return fmt.Errorf("KinoPub API %s: status %d", path, envelope.Status)
	}
	if out != nil && json.Unmarshal(body, out) != nil {
		return fmt.Errorf("KinoPub API %s: unexpected response format", path)
	}
	return nil
}
