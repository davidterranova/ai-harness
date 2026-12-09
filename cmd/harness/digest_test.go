package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRegistryRepos(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"homelab__cqrs.yaml": "# comment\nrepository: homelab/cqrs\nworkflows: { feature: 3 }\n",
		"alice__tool.yaml":   "repository: alice/tool\n",
		"README.md":          "not a registry file",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := registryRepos(dir)
	if err != nil || !slices.Equal(got, []string{"alice/tool", "homelab/cqrs"}) {
		t.Fatalf("registryRepos = %v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("workflows: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registryRepos(dir); err == nil {
		t.Fatal("a registry file without a repository is an error")
	}
}
