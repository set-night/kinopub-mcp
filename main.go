package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/set-night/kinopub-mcp/internal/kinopub"
	"github.com/set-night/kinopub-mcp/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	command := "serve"
	if len(args) == 1 {
		command = args[0]
	}
	if len(args) > 1 {
		return errors.New("usage: kinopub-mcp [serve|login|--help]")
	}
	if command == "-h" || command == "--help" {
		fmt.Println("Usage: kinopub-mcp [serve|login]\n  serve  Start the local MCP server (stdio, default)\n  login  Authorize with a KinoPub device code")
		return nil
	}
	if command == "serve" {
		if token := strings.TrimSpace(os.Getenv("KINOPUB_ACCESS_TOKEN")); token != "" {
			return serve(ctx, func(context.Context) (string, error) { return token, nil })
		}
	} else if command != "login" {
		return errors.New("usage: kinopub-mcp [serve|login|--help]")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("locate user config directory: %w", err)
	}
	store := kinopub.SessionStore{
		Path:    filepath.Join(dir, "kinopub-mcp", "session.json"),
		BaseURL: kinopub.BaseURL,
	}
	if command == "serve" {
		return serve(ctx, store.Token)
	}
	clientID := strings.TrimSpace(os.Getenv("KINOPUB_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("KINOPUB_CLIENT_SECRET"))
	if clientID == "" || clientSecret == "" {
		return errors.New("set KINOPUB_CLIENT_ID and KINOPUB_CLIENT_SECRET before running login")
	}
	return store.Login(ctx, clientID, clientSecret, os.Stderr)
}

func serve(ctx context.Context, token func(context.Context) (string, error)) error {
	client := kinopub.NewClient(kinopub.BaseURL, token)
	return server.New(client).Run(ctx, &mcp.StdioTransport{})
}
