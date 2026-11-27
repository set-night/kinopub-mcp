package kinopub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type PageRequest struct {
	Page    int `json:"page,omitempty" jsonschema:"Page number, starting at 1"`
	PerPage int `json:"per_page,omitempty" jsonschema:"Items per page, from 1 to 50 (default 20)"`
}

func (p PageRequest) query() (url.Values, error) {
	if p.Page < 0 || p.PerPage < 0 || p.PerPage > 50 {
		return nil, errors.New("page must be positive and per_page must be between 1 and 50")
	}
	if p.Page == 0 {
		p.Page = 1
	}
	if p.PerPage == 0 {
		p.PerPage = 20
	}
	return url.Values{"page": {strconv.Itoa(p.Page)}, "perpage": {strconv.Itoa(p.PerPage)}}, nil
}

type Pagination struct {
	Total      int `json:"total"`
	Current    int `json:"current"`
	PerPage    int `json:"perpage"`
	TotalItems int `json:"total_items,omitempty"`
}

type Item struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	OriginalTitle string `json:"subname,omitempty"`
	Type          string `json:"type"`
	Year          int    `json:"year,omitempty"`
	URL           string `json:"url"`
}

type NamedItem struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type ItemDetails struct {
	Item
	Plot            string      `json:"plot,omitempty"`
	Director        string      `json:"director,omitempty"`
	Cast            string      `json:"cast,omitempty"`
	Genres          []NamedItem `json:"genres,omitempty"`
	Countries       []NamedItem `json:"countries,omitempty"`
	IMDbID          externalID  `json:"imdb,omitempty"`
	IMDbRating      rating      `json:"imdb_rating,omitempty"`
	KinopoiskID     externalID  `json:"kinopoisk,omitempty"`
	KinopoiskRating rating      `json:"kinopoisk_rating,omitempty"`
	Posters         *struct {
		Small  string `json:"small,omitempty"`
		Medium string `json:"medium,omitempty"`
		Big    string `json:"big,omitempty"`
		Wide   string `json:"wide,omitempty"`
	} `json:"posters,omitempty"`
	Duration *struct {
		Average float64 `json:"average"`
		Total   float64 `json:"total"`
	} `json:"duration,omitempty"`
}

// KinoPub sends external IDs and ratings as either numbers or strings.
type externalID string

func (id *externalID) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	if data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*id = externalID(value)
		return nil
	}
	var value json.Number
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*id = externalID(value.String())
	return nil
}

type rating float64

func (r *rating) UnmarshalJSON(data []byte) error {
	var value externalID
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	n, err := strconv.ParseFloat(string(value), 64)
	if err == nil && n >= 0 && n <= 10 {
		*r = rating(n)
	}
	return nil
}

type ItemsPage struct {
	Items      []Item      `json:"items"`
	Pagination *Pagination `json:"pagination,omitempty"`
}

func (p *ItemsPage) setLinks() {
	if p.Items == nil {
		p.Items = []Item{}
	}
	for i := range p.Items {
		p.Items[i].setLink()
	}
}

func (i *Item) setLink() {
	i.URL = ""
	if i.ID > 0 {
		i.URL = "https://kino.watch/item/view/" + strconv.Itoa(i.ID)
	}
}

func ParseItemID(value string) (int, error) {
	value = strings.TrimSpace(value)
	if id, err := positiveID(value); err == nil {
		return id, nil
	}
	u, err := url.Parse(value)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && u.Port() == "" {
		switch strings.ToLower(u.Host) {
		case "kino.watch", "www.kino.watch", "kino.pub", "www.kino.pub":
			if path, ok := strings.CutPrefix(u.Path, "/item/view/"); ok {
				return positiveID(strings.TrimSuffix(path, "/"))
			}
		}
	}
	return 0, errors.New("expected a positive item ID or a kino.watch/kino.pub item URL")
}

func positiveID(value string) (int, error) {
	id, err := strconv.Atoi(value)
	if err != nil || id <= 0 || strings.HasPrefix(value, "+") {
		return 0, errors.New("expected a positive numeric item ID")
	}
	return id, nil
}

func (c *Client) Search(ctx context.Context, title string, page PageRequest) (ItemsPage, error) {
	var out ItemsPage
	title = strings.TrimSpace(title)
	if title == "" {
		return out, errors.New("search title must not be empty")
	}
	query, err := page.query()
	if err != nil {
		return out, err
	}
	query.Set("q", title)
	query.Set("field", "title")
	err = c.call(ctx, http.MethodGet, "items/search", query, nil, &out)
	out.setLinks()
	return out, err
}

func (c *Client) Item(ctx context.Context, id int) (ItemDetails, error) {
	var out struct {
		Item ItemDetails `json:"item"`
	}
	err := c.call(ctx, http.MethodGet, "items/"+strconv.Itoa(id), nil, nil, &out)
	if err == nil && out.Item.ID != id {
		err = errors.New("KinoPub API did not return the requested title")
	}
	out.Item.setLink()
	return out.Item, err
}
