package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
)

// NFR-7: the job log says that the upgrade is blocked, why, and which issue says so.
func TestPrintUpgradeSaysWhatBlocksIt(t *testing.T) {
	var out bytes.Buffer
	printUpgrade(&out, upgrade.Report{RefusedIssue: 12, Refused: &upgrade.Refusal{Cause: upgrade.CauseModelAlias, Err: errors.New("no alias huge")}})
	if want := "Blocked, as issue #12 says: no alias huge\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("log = %q, want it to end with %q", out.String(), want)
	}
}

// NFR-7: a run of the repository's own job ends with one line that says whether it merged, and why not.
func TestPrintUpgradeEndsWithTheOutcome(t *testing.T) {
	var out bytes.Buffer
	printUpgrade(&out, upgrade.Report{Opened: true, PullURL: "https://git/pulls/9", Outcome: upgrade.Outcome{Status: upgrade.OutcomeWaits, Why: "CI has not started yet."}})
	if want := "\nOutcome: waits: CI has not started yet.\n"; !strings.HasSuffix(out.String(), want) || strings.Contains(out.String(), "Next:") {
		t.Errorf("log = %q, want it to end with %q only", out.String(), want)
	}
}

func TestUpgradeArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"no repository", nil, []string{"usage: harness upgrade [flags] <owner>/<repository>"}},
		{"not owner/repo", []string{"cqrs"}, []string{"usage:"}},
		{"two repositories", []string{"o/a", "o/b"}, []string{"usage:"}},
		{"--all", []string{"--all"}, []string{"--all was removed", "docs/releases.md"}},
		{"--all with a repository", []string{"--all", "o/r"}, []string{"--all was removed"}},
		{"--registry", []string{"--registry", "projects", "o/r"}, []string{"--registry was removed", "harness upgrade <owner>/<repository>"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runUpgrade(context.Background(), tt.args, io.Discard, io.Discard, func(string) string { return "" })
			for _, w := range tt.want {
				if err == nil || !strings.Contains(err.Error(), w) {
					t.Fatalf("err = %v, want %q", err, w)
				}
			}
		})
	}
}

func TestUpgradeVersionAndTheOldImageTag(t *testing.T) {
	var stderr bytes.Buffer
	_ = runUpgrade(context.Background(), []string{"--image-tag", "v0.14.1", "o/r"}, io.Discard, &stderr, func(string) string { return "" })
	if !strings.Contains(stderr.String(), "--image-tag is deprecated and will be removed: use --version") {
		t.Errorf("--image-tag is accepted with a note, stderr = %q", stderr.String())
	}

	err := runUpgrade(context.Background(), []string{"--version", "v0.14.0", "--image-tag", "v0.15.0", "o/r"}, io.Discard, io.Discard, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("err = %v, want the two flags to differ", err)
	}

	stderr.Reset()
	_ = runUpgrade(context.Background(), []string{"--version", "v0.14.1", "o/r"}, io.Discard, &stderr, func(string) string { return "" })
	if strings.Contains(stderr.String(), "deprecated") {
		t.Errorf("--version needs no note, stderr = %q", stderr.String())
	}
}
