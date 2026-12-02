package engine

import (
	"errors"
	"github.com/Consoneo/linters/src/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Several src folders for one language: each rule must lint each folder exactly once.
// The fake docker logs every mounted folder with its rule set; also run with -race.
func TestLintSeveralSrcFolders(t *testing.T) {
	dir := t.TempDir()
	folders := []string{"front-a", "front-b"}
	for _, sub := range append([]string{"bin"}, folders...) {
		if err := os.Mkdir(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}

	// Fake docker: logs "<mounted folder> <--rules=…>" for each run, reports no violation.
	mounts := filepath.Join(dir, "mounts.log")
	script := `#!/bin/sh
[ "$1" = run ] || exit 0
while [ $# -gt 0 ]; do
	case "$1" in
		-v) mount="${2%%:*}"; shift ;;
		--rules=*) rules="$1" ;;
	esac
	shift
done
echo "$mount $rules" >> "` + mounts + `"
`
	if err := os.WriteFile(filepath.Join(dir, "bin", "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	config := "lints:\n  php:\n    version: \"8.3\"\n    src:\n      - ./front-a\n      - ./front-b\n    rules:\n      - psr12\n      - psr1\n      - psr2\n"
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

	log, err := os.ReadFile(mounts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		got[line]++
	}
	for _, folder := range folders {
		for _, rules := range []string{"@PSR12", "@PSR1", "@PSR2"} {
			want := dir + "/./" + folder + " --rules=" + rules
			if got[want] != 1 {
				t.Errorf("%s linted %d time(s) with %s, want 1; mounts:\n%s", folder, got[want], rules, log)
			}
		}
	}
}

type failingFixRule struct{}

func (r *failingFixRule) Slug() string                          { return "failing-fix" }
func (r *failingFixRule) Name() string                          { return "Failing fix" }
func (r *failingFixRule) Execute(config.Config) (string, error) { return "", nil }
func (r *failingFixRule) CanFix() bool                          { return true }
func (r *failingFixRule) Fix(config.Config) (string, error) {
	return "", errors.New("exit status 1")
}

func TestRunRuleReportsFailedFix(t *testing.T) {
	results, err := runRule(&failingFixRule{}, "fix", config.Config{Path: "/project"})

	if err == nil {
		t.Fatal("expected an error")
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Rule != "failing-fix" || results[0].File != "/project" || results[0].Severity != "error" {
		t.Fatalf("unexpected result: %+v", results[0])
	}
}
