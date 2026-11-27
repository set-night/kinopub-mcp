package kinopub

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type Folder struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Count *int   `json:"count,omitempty"`
}

type Folders struct {
	Items []Folder `json:"items"`
}

func (c *Client) Folders(ctx context.Context) (Folders, error) {
	out := Folders{Items: []Folder{}}
	err := c.call(ctx, http.MethodGet, "bookmarks", nil, nil, &out)
	return out, err
}

func (c *Client) FolderItems(ctx context.Context, folder int, page PageRequest) (ItemsPage, error) {
	var out ItemsPage
	if folder <= 0 {
		return out, errors.New("folder ID must be positive")
	}
	query, err := page.query()
	if err != nil {
		return out, err
	}
	err = c.call(ctx, http.MethodGet, "bookmarks/"+strconv.Itoa(folder), query, nil, &out)
	out.setLinks()
	return out, err
}

func (c *Client) ItemFolders(ctx context.Context, item int) (Folders, error) {
	out := struct {
		Folders []Folder `json:"folders"`
	}{Folders: []Folder{}}
	query := url.Values{"item": {strconv.Itoa(item)}}
	err := c.call(ctx, http.MethodGet, "bookmarks/get-item-folders", query, nil, &out)
	return Folders{Items: out.Folders}, err
}

func (c *Client) CreateFolder(ctx context.Context, title string) (Folder, error) {
	var out struct {
		Folder Folder `json:"folder"`
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return out.Folder, errors.New("folder title must not be empty")
	}
	form := url.Values{"title": {title}}
	err := c.call(ctx, http.MethodPost, "bookmarks/create", nil, form, &out)
	if err == nil && out.Folder.ID <= 0 {
		err = errors.New("KinoPub API did not return the new folder ID; check the folder list before retrying")
	}
	return out.Folder, err
}

func (c *Client) DeleteFolder(ctx context.Context, folder int) error {
	if folder <= 0 {
		return errors.New("folder ID must be positive")
	}
	form := url.Values{"folder": {strconv.Itoa(folder)}}
	return c.call(ctx, http.MethodPost, "bookmarks/remove-folder", nil, form, nil)
}

func (c *Client) SetBookmark(ctx context.Context, folder, item int, add bool) error {
	if folder <= 0 {
		return errors.New("folder ID must be positive")
	}
	action := "remove-item"
	if add {
		action = "add"
	}
	form := url.Values{"folder": {strconv.Itoa(folder)}, "item": {strconv.Itoa(item)}}
	return c.call(ctx, http.MethodPost, "bookmarks/"+action, nil, form, nil)
}
