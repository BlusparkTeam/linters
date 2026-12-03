package engine

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Consoneo/linters/src/config"
	"github.com/chelnak/ysmrr"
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
			want := filepath.Join(dir, folder) + " --rules=" + rules
			if got[want] != 1 {
				t.Errorf("%s linted %d time(s) with %s, want 1; mounts:\n%s", folder, got[want], rules, log)
			}
		}
	}
}

type fakeRule struct {
	execErr error
	fixErr  error
}

func (r *fakeRule) Slug() string                          { return "fake" }
func (r *fakeRule) Name() string                          { return "Fake rule" }
func (r *fakeRule) Execute(config.Config) (string, error) { return "", r.execErr }
func (r *fakeRule) CanFix() bool                          { return true }
func (r *fakeRule) Fix(config.Config) (string, error)     { return "", r.fixErr }

func TestRunRuleReportsFailure(t *testing.T) {
	failures := map[string]*fakeRule{
		"lint": {execErr: errors.New("exit status 1")},
		"fix":  {fixErr: errors.New("exit status 1")},
	}
	for lintType, rule := range failures {
		results, err := runRule(rule, lintType, config.Config{Path: "/project"})

		if err == nil {
			t.Fatalf("%s: expected an error", lintType)
		}
		if len(results) != 1 {
			t.Fatalf("%s: expected 1 result, got %d", lintType, len(results))
		}
		if results[0].Rule != "fake" || results[0].File != "/project" || results[0].Severity != "error" {
			t.Fatalf("%s: unexpected result: %+v", lintType, results[0])
		}
	}
}

func TestRunRuleReportsNothingOnSuccess(t *testing.T) {
	for _, lintType := range []string{"lint", "fix"} {
		results, err := runRule(&fakeRule{}, lintType, config.Config{Path: "/project"})

		if err != nil {
			t.Fatalf("%s: unexpected error: %v", lintType, err)
		}
		if len(results) != 0 {
			t.Fatalf("%s: expected no result, got %+v", lintType, results)
		}
	}
}

// setupProject creates a project using the given .linters.yaml, with a fake docker on the PATH that
// answers --version, logs any other call to the returned file and fails.
func setupProject(t *testing.T, lintersYaml string) string {
	dockerLog := filepath.Join(t.TempDir(), "docker.log")
	setupProjectWithDocker(t, lintersYaml, "#!/bin/sh\nif [ \"$1\" = --version ]; then echo fake; exit 0; fi\necho \"$@\" >> "+dockerLog+"\nexit 1\n")
	return dockerLog
}

// setupProjectWithDocker creates a project with a src folder, using the given .linters.yaml and fake
// docker script, and makes it the current directory. It returns the project directory.
func setupProjectWithDocker(t *testing.T, lintersYaml, fakeDocker string) string {
	dir := t.TempDir()
	for _, sub := range []string{"bin", "src"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "bin", "docker"), []byte(fakeDocker), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := os.WriteFile(filepath.Join(dir, ".linters.yaml"), []byte(lintersYaml), 0644); err != nil {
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

	return dir
}

func phpConfig(rule string) string {
	return "lints:\n  php:\n    version: \"8.3\"\n    src:\n      - src\n    rules:\n      - " + rule + "\n"
}

func TestFixReportsFailedFix(t *testing.T) {
	dockerLog := setupProject(t, phpConfig("psr12"))

	if err := (&Analyse{}).Fix(); err == nil {
		t.Fatal("Fix() = nil, want an error")
	}

	calls, err := os.ReadFile(dockerLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(calls), " fix ") || strings.Contains(string(calls), "--dry-run") {
		t.Fatalf("docker calls = %q, want a fix without --dry-run", calls)
	}
}

func TestFixSkipsRulesWithoutFix(t *testing.T) {
	setupProject(t, phpConfig("phpstan"))

	if err := (&Analyse{}).Fix(); err != nil {
		t.Fatalf("Fix() = %v, want nil", err)
	}
}

func TestLintRunsRulesWithoutFix(t *testing.T) {
	setupProject(t, phpConfig("phpstan"))

	if err := (&Analyse{}).Lint(); err == nil {
		t.Fatal("Lint() = nil, want an error")
	}
}

// Custom commands run once per language, whatever the number of src folders and even without rules.
func TestLintRunsCommandsOncePerLanguage(t *testing.T) {
	for name, rules := range map[string]string{
		"with rules":    "    rules: [phpstan]\n",
		"without rules": "",
	} {
		t.Run(name, func(t *testing.T) {
			setupProject(t, "lints:\n  php:\n    version: \"8.3\"\n    src: [src, src]\n"+rules+"    commands: [echo run >> commands.log]\n")
			(&Analyse{}).Lint()

			calls, err := os.ReadFile("commands.log")
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(calls), "run"); got != 1 {
				t.Fatalf("command ran %d time(s), want 1", got)
			}
		})
	}
}

// In fix mode, fixers run one at a time, in the order of .linters.yaml: the fake docker fails if
// another fix is still running.
func TestFixRunsFixersOneAtATime(t *testing.T) {
	marks := t.TempDir()
	fixes := filepath.Join(marks, "fixes.log")
	script := `#!/bin/sh
[ "$1" = run ] || exit 0
mkdir "` + marks + `/running" || { echo overlap >> "` + fixes + `"; exit 1; }
for arg; do case "$arg" in --rules=*) echo "$arg" >> "` + fixes + `" ;; esac; done
sleep 0.2
rmdir "` + marks + `/running"
`
	setupProjectWithDocker(t, "lints:\n  php:\n    version: \"8.3\"\n    src: [src]\n    rules: [symfony, psr12, psr1]\n", script)

	if err := (&Analyse{}).Fix(); err != nil {
		t.Fatalf("Fix() = %v, want nil", err)
	}

	log, err := os.ReadFile(fixes)
	if err != nil {
		t.Fatal(err)
	}
	if want := "--rules=@Symfony\n--rules=@PSR12\n--rules=@PSR1\n"; string(log) != want {
		t.Fatalf("fixes = %q, want %q", log, want)
	}
}

type stopRecorder struct {
	ysmrr.SpinnerManager
	stopped *atomic.Bool
}

// Stop takes a while, like a real Stop rendering its last frame, so that a Stop left running in
// the background is caught.
func (s stopRecorder) Stop() {
	s.SpinnerManager.Stop()
	time.Sleep(100 * time.Millisecond)
	s.stopped.Store(true)
}

// The spinners are stopped before Lint returns, so that the summary is not printed under them and
// main's os.Exit cannot skip Stop.
func TestLintStopsSpinnersBeforeReturning(t *testing.T) {
	stopped := &atomic.Bool{}
	original := newSpinnerManager
	newSpinnerManager = func() ysmrr.SpinnerManager {
		return stopRecorder{ysmrr.NewSpinnerManager(ysmrr.WithWriter(io.Discard)), stopped}
	}
	t.Cleanup(func() { newSpinnerManager = original })
	setupProject(t, phpConfig("phpstan"))

	(&Analyse{}).Lint()

	if !stopped.Load() {
		t.Fatal("spinners still running after Lint() returned")
	}
}

// captureStdout returns what f prints on stdout.
func captureStdout(t *testing.T, f func()) string {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()

	f()
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSummaryLabels(t *testing.T) {
	results := []LintResult{{Rule: "psr12", File: "/project/src", Message: "exit status 1", Severity: "error"}}
	for lintType, want := range map[string][]string{
		"lint": {"Linting Violations", "1 violation(s) found"},
		"fix":  {"Fix Failures", "1 failure(s)"},
	} {
		out := captureStdout(t, func() { (&Analyse{}).displaySummary(results, lintType) })
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s summary = %q, want %q", lintType, out, w)
			}
		}
		if lintType == "fix" && strings.Contains(out, "Linting") {
			t.Errorf("fix summary = %q, mentions linting", out)
		}
	}
}

// In fix mode, the spinner of a rule without fix ends as skipped instead of spinning until Stop.
func TestFixCompletesSkippedSpinners(t *testing.T) {
	sm := ysmrr.NewSpinnerManager(ysmrr.WithWriter(io.Discard))
	original := newSpinnerManager
	newSpinnerManager = func() ysmrr.SpinnerManager { return sm }
	t.Cleanup(func() { newSpinnerManager = original })
	setupProject(t, phpConfig("phpstan"))

	(&Analyse{}).Fix()

	spinners := sm.GetSpinners()
	if len(spinners) != 1 || !spinners[0].IsComplete() || !strings.HasPrefix(spinners[0].GetMessage(), "skipped") {
		t.Fatalf("spinners = %+v, want one complete skipped spinner", spinners)
	}
}

func TestLintAndFixKeepOtherBuildOutputs(t *testing.T) {
	for name, run := range map[string]func(*Analyse) error{"Lint": (*Analyse).Lint, "Fix": (*Analyse).Fix} {
		t.Run(name, func(t *testing.T) {
			setupProject(t, phpConfig("phpstan"))
			for _, file := range []string{"build/coverage.xml", "build/linters/stale/report.html"} {
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, nil, 0644); err != nil {
					t.Fatal(err)
				}
			}

			run(&Analyse{})

			if _, err := os.Stat("build/coverage.xml"); err != nil {
				t.Fatalf("build/coverage.xml: %v, want it kept", err)
			}
			// no rule wrote a report: the emptied folder is not recreated
			if _, err := os.Stat("build/linters"); !os.IsNotExist(err) {
				t.Fatalf("build/linters: %v, want it removed", err)
			}
		})
	}
}

// A run whose rules write no report does not create build/.
func TestLintCreatesNoEmptyReportDir(t *testing.T) {
	setupProject(t, phpConfig("phpstan"))

	(&Analyse{}).Lint()

	if _, err := os.Stat("build"); !os.IsNotExist(err) {
		t.Fatalf("build: %v, want no folder", err)
	}
}

func TestListReportsWithoutReportDir(t *testing.T) {
	setupProject(t, phpConfig("phpstan"))

	// Would os.Exit(1) and abort the test binary if the missing folder were an error
	(&Analyse{}).ListReports()
}
