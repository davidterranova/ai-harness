package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultClaudeInstallerURL is the official installer of the Claude Code CLI.
	DefaultClaudeInstallerURL = "https://claude.ai/install.sh"

	installAttempts     = 3
	installAttemptLimit = 5 * time.Minute
	maxInstallerSize    = 1 << 20
)

// quietCLI keeps an installed CLI at its pinned version and off the network but for the model, as
// the runner image does.
var quietCLI = []string{"DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}

// ClaudeInstaller puts one version of the Claude Code CLI on the machine when an agent first needs
// it. Most events of a repository start no agent, and the download is large.
type ClaudeInstaller struct {
	// Version is the version to run, the catalog's cli.version.
	Version string
	// URL is the installer script; DefaultClaudeInstallerURL when empty.
	URL string
	// Home is the home directory the installer writes to (<Home>/.local/bin/claude).
	Home string
	// Env is the installer's environment. The Claude credentials are removed from it; the caller
	// leaves the platform's tokens out.
	Env []string
	// RetryWait is the pause before another attempt: the installer's CDN fails now and then.
	RetryWait time.Duration
	Log       *slog.Logger

	mu  sync.Mutex
	bin string
}

// Ensure returns the path of a claude executable of the version, installing it when neither the
// PATH nor the home directory has one.
func (i *ClaudeInstaller) Ensure(ctx context.Context) (string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.bin != "" {
		return i.bin, nil
	}
	installed := filepath.Join(i.Home, ".local", "bin", "claude")
	candidates := []string{installed}
	if onPath, err := exec.LookPath("claude"); err == nil {
		candidates = append(candidates, onPath)
	}
	for _, bin := range candidates {
		if i.reports(ctx, bin) {
			i.bin = bin
			return bin, nil
		}
	}

	start := time.Now()
	i.Log.Info("installing the Claude Code CLI", "version", i.Version)
	if err := i.install(ctx); err != nil {
		return "", fmt.Errorf("install the Claude Code CLI %s: %w", i.Version, err)
	}
	if !i.reports(ctx, installed) {
		return "", fmt.Errorf("install the Claude Code CLI %s: %s does not report that version after the installer ran", i.Version, installed)
	}
	i.Log.Info("installed the Claude Code CLI", "version", i.Version, "duration", time.Since(start).Round(time.Second).String())
	i.bin = installed
	return installed, nil
}

func (i *ClaudeInstaller) install(ctx context.Context) error {
	var err error
	for attempt := 1; attempt <= installAttempts; attempt++ {
		if err = i.attempt(ctx); err == nil {
			return nil
		}
		if attempt == installAttempts {
			break
		}
		i.Log.Warn("the Claude Code installer failed, trying again", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(i.RetryWait):
		}
	}
	return err
}

// attempt downloads the installer and runs it, with its script on stdin: no file is left behind.
func (i *ClaudeInstaller) attempt(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, installAttemptLimit)
	defer cancel()
	script, err := i.download(ctx)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "bash", "-s", "--", i.Version)
	cmd.Stdin = bytes.NewReader(script)
	cmd.Env = i.env()
	cmd.WaitDelay = DefaultWaitDelay
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the installer: %w: %s", err, tail(string(out), 500))
	}
	return nil
}

func (i *ClaudeInstaller) download(ctx context.Context) ([]byte, error) {
	url := i.URL
	if url == "" {
		url = DefaultClaudeInstallerURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download the installer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download the installer %s: %s", url, resp.Status)
	}
	script, err := io.ReadAll(io.LimitReader(resp.Body, maxInstallerSize+1))
	if err != nil {
		return nil, fmt.Errorf("download the installer: %w", err)
	}
	if len(script) > maxInstallerSize {
		return nil, errors.New("download the installer: it is larger than 1 MiB, which no installer script is")
	}
	return script, nil
}

// env is Env without any Claude credential: neither the installer nor a version check needs one.
func (i *ClaudeInstaller) env() []string {
	env := i.Env
	if env == nil {
		env = os.Environ()
	}
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(CredentialVars(), name)
	})
}

// reports says whether bin is a claude of the version.
func (i *ClaudeInstaller) reports(ctx context.Context, bin string) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Env = i.env()
	cmd.WaitDelay = DefaultWaitDelay
	out, err := cmd.Output()
	fields := strings.Fields(string(out))
	return err == nil && len(fields) > 0 && fields[0] == i.Version
}
