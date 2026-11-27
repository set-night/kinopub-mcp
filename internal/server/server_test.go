package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/set-night/kinopub-mcp/internal/kinopub"
)

func TestKinoPubTools(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("access_token") != "private-token" {
			t.Error("missing access token")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/items/search":
			if q := r.URL.Query(); q.Get("q") != "Интерстеллар" || q.Get("page") != "2" || q.Get("perpage") != "3" || q.Get("field") != "title" {
				t.Error("unexpected search parameters")
			}
			io.WriteString(w, `{"items":[{"id":123,"title":"Интерстеллар","type":"movie"}],"pagination":{"total":2,"current":2,"perpage":3}}`)
		case "GET /v1/items/123":
			io.WriteString(w, `{"item":{"id":123,"title":"Интерстеллар","type":"movie","year":2014,"director":"Кристофер Нолан","imdb":"tt0816692","imdb_rating":"8.7","kinopoisk":258687,"kinopoisk_rating":8.6,"videos":[{"files":[{"url":"https://private.example/play"}]}]}}`)
		case "GET /v1/history":
			q := r.URL.Query()
			switch q.Get("page") {
			case "1":
				fmt.Fprint(w, `{"history":[{"item":{"id":123,"title":"Интерстеллар","type":"movie"},"media":{"id":9,"number":1,"duration":600},"time":300,"counter":2,"first_seen":1650000000,"last_seen":1700000100},{"item":{"id":96,"type":"movie"},"media":{"id":11},"deleted":true}],"pagination":{"total":2,"current":1,"perpage":50}}`)
			case "2":
				fmt.Fprint(w, `{"history":[{"item":{"id":123,"type":"movie"},"media":{"id":9},"last_seen":1700000100},{"item":{"id":42,"type":"serial"},"media":{"id":12,"number":2,"snumber":1},"last_seen":1600000000}],"pagination":{"total":2,"current":2,"perpage":50}}`)
			default:
				t.Errorf("unexpected history page %s", q.Get("page"))
				http.NotFound(w, r)
			}
		case "GET /v1/bookmarks":
			http.SetCookie(w, &http.Cookie{Name: "csrf", Value: "test-cookie"})
			io.WriteString(w, `{"items":[{"id":7,"title":"На выходные","count":0}]}`)
		case "GET /v1/bookmarks/7":
			if r.URL.Query().Get("page") != "1" {
				t.Error("folder page must default to 1")
			}
			io.WriteString(w, `{"items":[]}`)
		case "GET /v1/bookmarks/get-item-folders":
			if r.URL.Query().Get("item") != "123" {
				t.Error("wrong title ID")
			}
			io.WriteString(w, `{"folders":[{"id":7,"title":"На выходные"}]}`)
		case "POST /v1/bookmarks/create":
			checkBookmarkForm(t, r, map[string]string{"title": "На выходные"})
			io.WriteString(w, `{"folder":{"id":7,"title":"На выходные"}}`)
		case "POST /v1/bookmarks/add", "POST /v1/bookmarks/remove-item":
			checkBookmarkForm(t, r, map[string]string{"folder": "7", "item": "123"})
			io.WriteString(w, `{"status":200}`)
		case "POST /v1/bookmarks/remove-folder":
			checkBookmarkForm(t, r, map[string]string{"folder": "7"})
			io.WriteString(w, `{"status":200}`)
		case "GET /v1/items/999":
			io.WriteString(w, `{"status":404,"message":"private-token"}`)
		default:
			t.Errorf("unexpected API request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	apiClient := kinopub.NewClient(api.URL, func(context.Context) (string, error) { return "private-token", nil })
	s := New(apiClient)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	srvSession, err := s.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srvSession.Close()
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 12 {
		t.Fatalf("list tools = %+v, %v", tools, err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "get_watch_history" && !tool.Annotations.ReadOnlyHint {
			t.Error("history should be read-only")
		}
		if tool.Name == "delete_bookmark_folder" && tool.Annotations.ReadOnlyHint {
			t.Error("folder deletion should be a write")
		}
	}

	link := "https://kino.watch/item/view/123"
	for _, test := range []struct {
		name string
		args map[string]any
		want []string
	}{
		{"check_connection", nil, []string{`"connected":true`}},
		{"search_titles", map[string]any{"query": "Интерстеллар", "page": 2, "per_page": 3}, []string{link, "Интерстеллар"}},
		{"get_title", map[string]any{"item": "https://kino.pub/item/view/123/?from=search"}, []string{link, "Кристофер Нолан", `"imdb_rating":8.7`, `"kinopoisk":"258687"`}},
		{"get_watch_history", nil, []string{link, `"counter":2`, `"time":300`, `"last_seen":1700000100`}},
		{"get_watch_stats", map[string]any{"max_pages": 1}, []string{`"scan_complete":false`, `"unique_titles":1`}},
		{"get_watch_stats", map[string]any{"since": "2023-01-01T00:00:00Z"}, []string{`"scan_complete":true`, `"media_entries":1`, `"unique_titles_by_type":{"movie":1}`}},
		{"get_watch_stats", nil, []string{`"scan_complete":true`, `"media_entries":2`, `"unique_titles_by_type":{"movie":1,"serial":1}`}},
		{"list_bookmark_folders", nil, []string{`"id":7`, `"count":0`}},
		{"list_folder_items", map[string]any{"folder_id": 7}, []string{`"items":[]`}},
		{"list_title_folders", map[string]any{"item": "123"}, []string{`"id":7`}},
		{"create_bookmark_folder", map[string]any{"title": " На выходные "}, []string{`"id":7`}},
		{"add_bookmark", map[string]any{"item": link, "folder_id": 7}, []string{`"item_id":123`, `"folder_id":7`}},
		{"remove_bookmark", map[string]any{"item": "123", "folder_id": 7}, []string{`"item_id":123`, `"folder_id":7`}},
		{"delete_bookmark_folder", map[string]any{"folder_id": 7}, []string{`"folder_id":7`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: test.args})
			if err != nil || result.IsError {
				t.Fatalf("call failed: %v, %+v", err, result)
			}
			body, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range test.want {
				if !strings.Contains(string(body), want) {
					t.Errorf("result %s does not contain %s", body, want)
				}
			}
			for _, private := range []string{"private.example", "private-token", `"deleted"`} {
				if strings.Contains(string(body), private) {
					t.Errorf("unexpected value in result: %s", private)
				}
			}
		})
	}

	before := requests.Load()
	for _, test := range []struct {
		name string
		args map[string]any
	}{
		{"get_title", map[string]any{"item": "https://kino.watch.example/item/view/123"}},
		{"get_title", map[string]any{"item": "https://kino.watch/item/view/123/extra"}},
		{"delete_bookmark_folder", map[string]any{"folder_id": 0}},
		{"remove_bookmark", map[string]any{"item": "123"}},
		{"get_watch_history", map[string]any{"per_page": 51}},
		{"get_watch_stats", map[string]any{"since": "not-a-timestamp"}},
	} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: test.args})
		if err == nil && !result.IsError {
			t.Errorf("%s unexpectedly accepted %v", test.name, test.args)
		}
	}
	if requests.Load() != before {
		t.Fatal("invalid arguments reached the API")
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_title", Arguments: map[string]any{"item": "999"}})
	if err != nil || !result.IsError {
		t.Fatalf("expected API error, got %v, %+v", err, result)
	}
	body, err := json.Marshal(result)
	if err != nil || strings.Contains(string(body), "private-token") || !strings.Contains(string(body), "404") {
		t.Fatalf("unexpected API error result: %s (%v)", body, err)
	}
}

func checkBookmarkForm(t *testing.T, r *http.Request, want map[string]string) {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Errorf("invalid bookmark form: %v", err)
	}
	if len(r.PostForm) != len(want) {
		t.Errorf("unexpected bookmark fields: %v", r.PostForm)
	}
	for key, value := range want {
		if r.PostForm.Get(key) != value {
			t.Errorf("missing bookmark field %s=%s", key, value)
		}
	}
	if _, err := r.Cookie("csrf"); err != nil {
		t.Error("API cookie was not retained")
	}
}
