package kinopub

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type HistoryEntry struct {
	Item  Item `json:"item"`
	Media struct {
		ID       int     `json:"id"`
		Title    string  `json:"title,omitempty"`
		Number   int     `json:"number,omitempty"`
		Season   int     `json:"snumber,omitempty"`
		Duration float64 `json:"duration,omitempty"`
	} `json:"media"`
	Position  int   `json:"time"`
	Counter   int   `json:"counter"`
	FirstSeen int64 `json:"first_seen"`
	LastSeen  int64 `json:"last_seen"`
}

type HistoryPage struct {
	Entries    []HistoryEntry `json:"history"`
	Pagination Pagination     `json:"pagination"`
}

func (c *Client) History(ctx context.Context, page PageRequest) (HistoryPage, error) {
	var raw struct {
		Entries []struct {
			HistoryEntry
			Deleted bool `json:"deleted"`
		} `json:"history"`
		Pagination *Pagination `json:"pagination"`
	}
	out := HistoryPage{Entries: []HistoryEntry{}}
	query, err := page.query()
	if err != nil {
		return out, err
	}
	if err := c.call(ctx, http.MethodGet, "history", query, nil, &raw); err != nil {
		return out, err
	}
	if raw.Entries == nil || raw.Pagination == nil {
		return out, errors.New("KinoPub API did not return history and pagination")
	}
	out.Pagination = *raw.Pagination
	for _, entry := range raw.Entries {
		if !entry.Deleted && entry.Item.ID > 0 {
			entry.Item.setLink()
			out.Entries = append(out.Entries, entry.HistoryEntry)
		}
	}
	return out, nil
}

func (c *Client) CheckConnection(ctx context.Context) error {
	_, err := c.History(ctx, PageRequest{Page: 1, PerPage: 1})
	return err
}

type HistoryStatsRequest struct {
	MaxPages int    `json:"max_pages,omitempty" jsonschema:"Maximum pages to scan, from 1 to 20 (default 5, 50 entries per page)"`
	Since    string `json:"since,omitempty" jsonschema:"Inclusive lower bound for last_seen, as an RFC3339 timestamp"`
	Until    string `json:"until,omitempty" jsonschema:"Exclusive upper bound for last_seen, as an RFC3339 timestamp"`
}

type HistoryStats struct {
	PagesScanned int            `json:"pages_scanned"`
	TotalPages   int            `json:"total_pages"`
	ScanComplete bool           `json:"scan_complete"`
	MediaEntries int            `json:"media_entries"`
	UniqueTitles int            `json:"unique_titles"`
	TitlesByType map[string]int `json:"unique_titles_by_type"`
	Since        string         `json:"since,omitempty"`
	Until        string         `json:"until,omitempty"`
}

func (c *Client) HistoryStats(ctx context.Context, in HistoryStatsRequest) (HistoryStats, error) {
	out := HistoryStats{TitlesByType: make(map[string]int), Since: in.Since, Until: in.Until}
	if in.MaxPages < 0 || in.MaxPages > 20 {
		return out, errors.New("max_pages must be between 1 and 20")
	}
	if in.MaxPages == 0 {
		in.MaxPages = 5
	}
	since, err := parseBound(in.Since, "since")
	if err != nil {
		return out, err
	}
	until, err := parseBound(in.Until, "until")
	if err != nil {
		return out, err
	}
	if !since.IsZero() && !until.IsZero() && !since.Before(until) {
		return out, errors.New("since must precede until")
	}
	titles := make(map[int]bool)
	media := make(map[int]bool)
	for page := 1; page <= in.MaxPages; page++ {
		result, err := c.History(ctx, PageRequest{Page: page, PerPage: 50})
		if err != nil {
			return out, err
		}
		if result.Pagination.Current != page && !(page == 1 && result.Pagination.Total == 0 && len(result.Entries) == 0) {
			return out, errors.New("KinoPub API returned an unexpected history page")
		}
		out.PagesScanned++
		out.TotalPages = result.Pagination.Total
		for _, entry := range result.Entries {
			lastSeen := time.Unix(entry.LastSeen, 0)
			if (!since.IsZero() && lastSeen.Before(since)) || (!until.IsZero() && !lastSeen.Before(until)) {
				continue
			}
			if entry.Media.ID <= 0 || !media[entry.Media.ID] {
				out.MediaEntries++
				media[entry.Media.ID] = true
			}
			if !titles[entry.Item.ID] {
				titles[entry.Item.ID] = true
				out.TitlesByType[entry.Item.Type]++
			}
		}
		if page >= out.TotalPages {
			out.ScanComplete = true
			break
		}
	}
	out.UniqueTitles = len(titles)
	return out, nil
}

func parseBound(value, name string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	bound, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, errors.New(name + " must be an RFC3339 timestamp")
	}
	return bound, nil
}
