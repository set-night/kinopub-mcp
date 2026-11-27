package kinopub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func (s *SessionStore) LoginBrowser(ctx context.Context, executable string, terminal io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Chrome creates a temporary profile and exposes DevTools on a local port.
	options := []chromedp.ExecAllocatorOption{
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
	}
	if executable != "" {
		options = append(options, chromedp.ExecPath(executable))
	}
	allocator, closeAllocator := chromedp.NewExecAllocator(ctx, options...)
	defer closeAllocator()
	browser, closeBrowser := chromedp.NewContext(allocator, chromedp.WithErrorf(func(string, ...any) {}))
	defer closeBrowser()

	fmt.Fprintln(terminal, "Войдите на kino.watch в открывшемся окне. Подтвердите 2FA, если сайт попросит.")
	if err := chromedp.Run(browser, chromedp.Navigate(SiteURL+"/user/login")); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("KinoPub browser login: %w", ctx.Err())
		}
		return errors.New("could not open the KinoPub login window; install Chrome or Chromium or set KINOPUB_BROWSER to its executable")
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("KinoPub browser login: %w", ctx.Err())
		case <-ticker.C:
		}
		var cookies []*network.Cookie
		err := chromedp.Run(browser, chromedp.ActionFunc(func(ctx context.Context) error {
			var err error
			cookies, err = network.GetCookies().WithURLs([]string{SiteURL + "/api/v1/history"}).Do(ctx)
			return err
		}))
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("KinoPub browser login: %w", ctx.Err())
			}
			return errors.New("KinoPub login window closed before login completed")
		}

		token := browserSessionToken(cookies)
		if token == "" {
			continue
		}
		if err := s.saveBrowserSession(ctx, token); err != nil {
			return err
		}
		fmt.Fprintln(terminal, "Вход выполнен. История просмотров доступна.")
		return nil
	}
}

func browserSessionToken(cookies []*network.Cookie) string {
	for _, cookie := range cookies {
		if cookie.Name == "token" && (cookie.Domain == "kino.watch" || cookie.Domain == ".kino.watch") &&
			cookie.Secure && cookie.HTTPOnly && cookie.Value != "" &&
			(&http.Cookie{Name: cookie.Name, Value: cookie.Value}).Valid() == nil {
			return cookie.Value
		}
	}
	return ""
}

func (s *SessionStore) saveBrowserSession(ctx context.Context, token string) error {
	client := s.Client()
	client.auth = func(context.Context) (authorization, error) {
		return authorization{token: token, browser: true}, nil
	}
	if err := client.CheckConnection(ctx); err != nil {
		return fmt.Errorf("could not verify KinoPub browser login: %w", err)
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.save(session{BrowserToken: token})
}
