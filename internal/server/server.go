package server

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/set-night/kinopub-mcp/internal/kinopub"
)

type emptyInput struct{}

type itemInput struct {
	Item string `json:"item" jsonschema:"Numeric item ID as a string or a kino.watch/kino.pub item URL"`
}

type folderInput struct {
	FolderID int `json:"folder_id" jsonschema:"Positive bookmark folder ID"`
}

type folderItemInput struct {
	folderInput
	itemInput
}

type changeResult struct {
	FolderID int `json:"folder_id"`
	ItemID   int `json:"item_id,omitempty"`
}

func New(api *kinopub.Client) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "kinopub-mcp", Version: "0.1.0"}, nil)
	readTool(s, "check_connection", "Check whether KinoPub accepts the saved login and the account history is accessible. If login is needed, direct the user to the local terminal.", func(ctx context.Context, _ emptyInput) (struct {
		Connected bool `json:"connected"`
	}, error) {
		err := api.CheckConnection(ctx)
		return struct {
			Connected bool `json:"connected"`
		}{Connected: err == nil}, err
	})
	readTool(s, "search_titles", "Search the KinoPub catalog by title and return canonical page links.", func(ctx context.Context, in struct {
		Query string `json:"query" jsonschema:"Title to search for"`
		kinopub.PageRequest
	}) (kinopub.ItemsPage, error) {
		return api.Search(ctx, in.Query, in.PageRequest)
	})
	readTool(s, "get_title", "Get catalog metadata for a film or series from its KinoPub ID or page link.", func(ctx context.Context, in itemInput) (kinopub.ItemDetails, error) {
		id, err := kinopub.ParseItemID(in.Item)
		if err != nil {
			return kinopub.ItemDetails{}, err
		}
		return api.Item(ctx, id)
	})
	readTool(s, "get_watch_history", "Read one page of the account's watch history. Timestamps are Unix seconds and time is playback position in seconds.", api.History)
	readTool(s, "get_watch_stats", "Count media entries and unique titles in scanned history pages. Date bounds apply to each entry's last_seen. Check scan_complete before presenting whole-history totals.", api.HistoryStats)
	readTool(s, "list_bookmark_folders", "List the account's bookmark folders.", func(ctx context.Context, _ emptyInput) (kinopub.Folders, error) {
		return api.Folders(ctx)
	})
	readTool(s, "list_folder_items", "List titles in a bookmark folder.", func(ctx context.Context, in struct {
		folderInput
		kinopub.PageRequest
	}) (kinopub.ItemsPage, error) {
		return api.FolderItems(ctx, in.FolderID, in.PageRequest)
	})
	readTool(s, "list_title_folders", "List bookmark folders that contain the specified title.", func(ctx context.Context, in itemInput) (kinopub.Folders, error) {
		id, err := kinopub.ParseItemID(in.Item)
		if err != nil {
			return kinopub.Folders{}, err
		}
		return api.ItemFolders(ctx, id)
	})
	addTool(s, "create_bookmark_folder", "Create a bookmark folder with the supplied title.", mcp.ToolAnnotations{
		DestructiveHint: new(bool),
	}, func(ctx context.Context, in struct {
		Title string `json:"title" jsonschema:"Name for the new folder"`
	}) (kinopub.Folder, error) {
		return api.CreateFolder(ctx, in.Title)
	})
	addTool(s, "add_bookmark", "Add a title to the specified bookmark folder.", mcp.ToolAnnotations{
		DestructiveHint: new(bool), IdempotentHint: true,
	}, changeBookmark(api, true))
	addTool(s, "remove_bookmark", "Remove a title from the specified bookmark folder.", mcp.ToolAnnotations{
		IdempotentHint: true,
	}, changeBookmark(api, false))
	addTool(s, "delete_bookmark_folder", "Delete a bookmark folder and its memberships. Use only when the user asks to delete the folder.", mcp.ToolAnnotations{},
		func(ctx context.Context, in folderInput) (changeResult, error) {
			return changeResult{FolderID: in.FolderID}, api.DeleteFolder(ctx, in.FolderID)
		})
	return s
}

func changeBookmark(api *kinopub.Client, add bool) func(context.Context, folderItemInput) (changeResult, error) {
	return func(ctx context.Context, in folderItemInput) (changeResult, error) {
		id, err := kinopub.ParseItemID(in.Item)
		if err != nil {
			return changeResult{}, err
		}
		return changeResult{FolderID: in.FolderID, ItemID: id}, api.SetBookmark(ctx, in.FolderID, id, add)
	}
}

func readTool[In, Out any](s *mcp.Server, name, description string, handler func(context.Context, In) (Out, error)) {
	addTool(s, name, description, mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}, handler)
}

func addTool[In, Out any](s *mcp.Server, name, description string, annotations mcp.ToolAnnotations, handler func(context.Context, In) (Out, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description, Annotations: &annotations},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := handler(ctx, in)
			return nil, out, err
		})
}
