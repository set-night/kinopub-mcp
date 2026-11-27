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
	maxResponseSize = 16 << 20
)

type Client struct {
	baseURL string
	http    *http.Client
	token   func(context.Context) (string, error)
}

func NewClient(baseURL string, token func(context.Context) (string, error)) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		baseURL: baseURL,
		http: &http.Client{
			Timeout: 25 * time.Second,
			Jar:     jar,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		token: token,
	}
}

func (c *Client) request(ctx context.Context, method, path string, query, form url.Values) ([]byte, int, error) {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, errors.New("could not construct KinoPub API request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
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
	token, err := c.token(ctx)
	if err != nil {
		return err
	}
	if query == nil {
		query = make(url.Values)
	}
	query.Set("access_token", token)
	body, status, err := c.request(ctx, method, "/v1/"+path, query, form)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		return errors.New("KinoPub rejected the access token; run kinopub-mcp login again, import a new token with login --token, or replace KINOPUB_ACCESS_TOKEN")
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
