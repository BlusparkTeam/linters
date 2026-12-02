package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// Several src folders for one language: rule goroutines must not share a mutable config.
// Only detects the data race under -race (go test -race ./...); folders are not checked.
func TestLintSeveralSrcFolders(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"bin", "front-a", "front-b"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}

	// Fake docker so the installation check passes without Docker.
	if err := os.WriteFile(filepath.Join(dir, "bin", "docker"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	config := "lints:\n  php:\n    src:\n      - ./front-a\n      - ./front-b\n    rules:\n      - no-dump\n      - no-exit\n"
	if err := os.WriteFile(filepath.Join(dir, ".linters.yaml"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })

	if err := (&Analyse{}).Lint(); err != nil {
		t.Fatalf("Lint() = %v, want nil", err)
	}
}
