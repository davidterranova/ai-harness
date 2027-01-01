package workflowfile

import (
	"slices"
	"testing"
)

// Each key of a job is read alone: one that cannot be read does not hide the others. internal/upgrade
// tests the labels and the container on the workflows of old releases.
func TestJobs(t *testing.T) {
	tests := []struct {
		name, job       string
		labels          []string
		image, options  string
		minutes         int
		labelsErr       bool
		containerErr    bool
		timeoutErr      bool
		version, absent string
	}{
		{name: "every key", job: "runs-on: [a, b]\n    timeout-minutes: 90\n    container: {image: img, options: ' --init '}\n    env: {V: v1.2.3}",
			labels: []string{"a", "b"}, image: "img", options: "--init", minutes: 90, version: "v1.2.3"},
		{name: "no key", job: "steps: []"},
		{name: "one label, a bare image", job: "runs-on: a\n    container: img", labels: []string{"a"}, image: "img"},
		{name: "aliases as the values of the keys", job: "env: {L: &l a, T: &t 90}\n    runs-on: *l\n    container: *l\n    timeout-minutes: *t",
			labels: []string{"a"}, image: "a", minutes: 90},
		{name: "aliases inside the values", job: "env: {L: &l a, O: &o --init, R: &v v1.2.3, V: *v}\n    runs-on: [*l, b]\n    container: {image: *l, options: *o}",
			labels: []string{"a", "b"}, image: "a", options: "--init", version: "v1.2.3"},
		{name: "an alias of a list as a label", job: "runs-on: [&l [a], *l]", labelsErr: true},
		{name: "a group", job: "runs-on: {group: g}\n    container: img\n    env: {V: v1.2.3}", labelsErr: true, image: "img", version: "v1.2.3"},
		{name: "a container that is a list", job: "runs-on: a\n    container: [img]", labels: []string{"a"}, containerErr: true},
		{name: "a time limit that is an expression", job: "runs-on: a\n    timeout-minutes: ${{ vars.T }}", labels: []string{"a"}, timeoutErr: true},
		{name: "a time limit that is no whole number", job: "runs-on: a\n    timeout-minutes: 1.5", labels: []string{"a"}, timeoutErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jobs, err := Jobs("on: 3\njobs:\n  j:\n    " + tt.job + "\n")
			if err != nil || len(jobs) != 1 {
				t.Fatalf("Jobs = %+v, %v; want one", jobs, err)
			}
			j := jobs["j"]
			if got, err := j.RunsOn(); !slices.Equal(got, tt.labels) || (err != nil) != tt.labelsErr {
				t.Errorf("RunsOn = %q, %v; want %q, error: %t", got, err, tt.labels, tt.labelsErr)
			}
			if image, options, err := j.Container(); image != tt.image || options != tt.options || (err != nil) != tt.containerErr {
				t.Errorf("Container = %q, %q, %v; want %q, %q, error: %t", image, options, err, tt.image, tt.options, tt.containerErr)
			}
			if got, err := j.TimeoutMinutes(); got != tt.minutes || (err != nil) != tt.timeoutErr {
				t.Errorf("TimeoutMinutes = %d, %v; want %d, error: %t", got, err, tt.minutes, tt.timeoutErr)
			}
			if got := j.Env("V"); got != tt.version {
				t.Errorf("Env = %q, want %q", got, tt.version)
			}
		})
	}
	if jobs, err := Jobs("jobs: [unclosed\n"); err == nil {
		t.Errorf("Jobs of broken YAML = %+v, want an error", jobs)
	}
}

func TestRunnerTag(t *testing.T) {
	tests := []struct {
		image, tag string
		ok         bool
	}{
		{RunnerImage + ":v0.13.0", "v0.13.0", true},
		{RunnerImage + ":v0.13.0-go", "v0.13.0-go", true},
		{RunnerImage + ":main", "main", true},
		{RunnerImage + ":v0.13.0@sha256:abc", "v0.13.0", true},
		{RunnerImage, "", false},
		{RunnerImage + ":", "", false},
		{"golang:1.27-trixie", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		tag, ok := RunnerTag(tc.image)
		if tag != tc.tag || ok != tc.ok {
			t.Errorf("RunnerTag(%q) = %q, %v; want %q, %v", tc.image, tag, ok, tc.tag, tc.ok)
		}
	}
}
