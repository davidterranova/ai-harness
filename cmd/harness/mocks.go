package main

import (
	"log/slog"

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
