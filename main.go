package main

import (
	"bufio"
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
	"golang.org/x/term"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const usage = "usage: kinopub-mcp [serve|login [--oauth|--token]|check|--help]"

func run(ctx context.Context, args []string) error {
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	importToken := command == "login" && len(args) == 2 && args[1] == "--token"
	oauth := command == "login" && len(args) == 2 && args[1] == "--oauth"
	if len(args) > 1 && !importToken && !oauth {
		return errors.New(usage)
	}
	switch command {
	case "-h", "--help":
		fmt.Println(usage + "\n  serve          Start the local MCP server (stdio, default)\n  login          Sign in on kino.watch in a browser\n  login --oauth  Authorize with a KinoPub device code\n  login --token  Save an existing KinoPub API token\n  check          Check access to the account's history")
		return nil
	case "serve", "login", "check":
	default:
		return errors.New(usage)
	}

	if command != "login" {
		if token := strings.TrimSpace(os.Getenv("KINOPUB_ACCESS_TOKEN")); token != "" {
			return runClient(ctx, command, kinopub.NewClient(kinopub.BaseURL, func(context.Context) (string, error) { return token, nil }))
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("locate user config directory: %w", err)
	}
	store := kinopub.SessionStore{
		Path:    filepath.Join(dir, "kinopub-mcp", "session.json"),
		BaseURL: kinopub.BaseURL,
	}
	if command != "login" {
		return runClient(ctx, command, store.Client())
	}

	if importToken {
		token, err := secretInput("Access token", "KINOPUB_ACCESS_TOKEN")
		if err != nil {
			return err
		}
		if err := store.ImportToken(ctx, token); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Токен сохранён. История просмотров доступна.")
		return nil
	}
	if !oauth {
		return store.LoginBrowser(ctx, strings.TrimSpace(os.Getenv("KINOPUB_BROWSER")), os.Stderr)
	}
	clientID := strings.TrimSpace(os.Getenv("KINOPUB_CLIENT_ID"))
	if clientID == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return errors.New("run login in a terminal or set KINOPUB_CLIENT_ID and KINOPUB_CLIENT_SECRET")
		}
		fmt.Fprintln(os.Stderr, "OAuth-данные клиента можно получить через support@kino.pub.")
		fmt.Fprint(os.Stderr, "Client ID: ")
		value, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			return errors.New("could not read client ID")
		}
		clientID = strings.TrimSpace(value)
		if clientID == "" {
			return errors.New("client ID is required")
		}
	}
	clientSecret, err := secretInput("Client secret", "KINOPUB_CLIENT_SECRET")
	if err != nil {
		return err
	}
	return store.Login(ctx, clientID, clientSecret, os.Stderr)
}

func secretInput(prompt, envName string) (string, error) {
	if value := strings.TrimSpace(os.Getenv(envName)); value != "" {
		return value, nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("run in a terminal or set %s", envName)
	}
	fmt.Fprintf(os.Stderr, "%s: ", prompt)
	data, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	value := strings.TrimSpace(string(data))
	clear(data)
	if err != nil {
		return "", fmt.Errorf("could not read %s", prompt)
	}
	if value == "" {
		return "", fmt.Errorf("%s is required", prompt)
	}
	return value, nil
}

func runClient(ctx context.Context, command string, client *kinopub.Client) error {
	if command == "check" {
		if err := client.CheckConnection(ctx); err != nil {
			return err
		}
		fmt.Println("KinoPub подключён. История просмотров доступна.")
		return nil
	}
	return server.New(client).Run(ctx, &mcp.StdioTransport{})
}
