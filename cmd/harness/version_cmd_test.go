package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestRunVersion(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantText   string
		wantJSON   bool
		wantErr    string
		wantStderr bool
	}{
		{name: "text", args: []string{"version"}, wantText: Version + "\n"},
		{name: "json", args: []string{"version", "--json"}, wantJSON: true},
		{name: "single dash", args: []string{"version", "-json"}, wantJSON: true},
		{name: "json true", args: []string{"version", "--json=true"}, wantJSON: true},
		{name: "json false", args: []string{"version", "--json=false"}, wantText: Version + "\n"},
		{name: "unknown flag", args: []string{"version", "--yaml"}, wantErr: "yaml", wantStderr: true},
		{name: "positional", args: []string{"version", "json"}, wantErr: `"json"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := run(context.Background(), tt.args, &stdout, &stderr, func(string) string { return "" })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error()+stderr.String(), tt.wantErr) {
					t.Fatalf("err = %v, stderr = %q, want mention of %s", err, stderr.String(), tt.wantErr)
				}
				if stdout.Len() != 0 {
					t.Fatalf("stdout = %q, want empty", stdout.String())
				}
				if tt.wantStderr && stderr.Len() == 0 {
					t.Fatal("stderr is empty, want the flag error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantJSON {
				out := stdout.String()
				if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
					t.Fatalf("stdout = %q, want exactly one line", out)
				}
				var got map[string]any
				if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
					t.Fatalf("stdout is not JSON: %v", err)
				}
				if v, ok := got["version"].(string); !ok || v != Version {
					t.Fatalf("version = %v, want %q", got["version"], Version)
				}
				return
			}
			if stdout.String() != tt.wantText {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tt.wantText)
			}
		})
	}
}

func TestRunVersionWriteError(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"version", "--json"}} {
		err := run(context.Background(), args, failWriter{}, &bytes.Buffer{}, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), "broken pipe") {
			t.Fatalf("%v: err = %v, want the write error", args, err)
		}
	}
}
