package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/mockstore"
)

// mockCleaner removes the mock-ups of closed tickets. It reports false when no store is configured.
func mockCleaner(client forge.Forge, log *slog.Logger, getenv func(string) string) (mockstore.Cleaner, bool, error) {
	cfg, ok, err := mockstore.ConfigFromEnv(getenv)
	if err != nil || !ok {
		return mockstore.Cleaner{}, false, err
	}
	return mockstore.Cleaner{Store: mockstore.New(cfg), Tickets: client, Repo: client.Repo(), Log: log}, true, nil
}

// mockPublisher publishes the designer's mock-ups; nil when no store is configured. A store that is
// half configured is logged and ignored: it must not stop the agents.
func mockPublisher(repo string, log *slog.Logger, getenv func(string) string) dispatch.Mocks {
	cfg, ok, err := mockstore.ConfigFromEnv(getenv)
	if err != nil {
		log.Warn("no mock-ups: the store is not configured", "error", err)
	}
	if err != nil || !ok {
		return nil
	}
	return publisher{store: mockstore.New(cfg), repo: repo}
}

type publisher struct {
	store *mockstore.Store
	repo  string
}

func (p publisher) Publish(ctx context.Context, ticket int64, round int, file string, html []byte) (string, error) {
	key, err := mockstore.Key(p.repo, ticket, round, file)
	if err != nil {
		return "", err
	}
	contentType := "text/html; charset=utf-8"
	if strings.HasSuffix(file, ".png") {
		contentType = "image/png"
	}
	if err := p.store.Put(ctx, key, contentType, html); err != nil {
		return "", fmt.Errorf("publish mock-up: %w", err)
	}
	return p.store.URL(key), nil
}
