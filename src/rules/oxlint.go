package rules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Consoneo/linters/src/config"
)

// OxLint runs oxlint in a Node container (node:<version>-slim, Debian-based: glibc binding).
// It first runs the project's node_modules/.bin/oxlint. oxlint ships a native binding per OS/libc,
// so node_modules installed on macOS, Windows or a musl host may lack the Linux one: only when the
// binary is missing or fails with "Cannot find native binding" does it fall back to npx, which
// installs the same oxlint version (see oxlintVersion) and its Linux binding once per version in the
// linters-npm-cache Docker volume. Lint errors (exit 1 with diagnostics) never trigger the fallback.
// npx runs from / because, from the project, it would reuse the project's own oxlint package.
// An interrupted npx install leaves a cache entry without the oxlint binary, and npx then exits 127
// ("oxlint: not found") on every run: such entries are removed and npx is run once more.
// That install/repair step holds a flock in the volume, so parallel containers (several src)
// never remove an install still in progress; the lint itself then runs without the lock.
// --quiet drops warnings and --format=unix prints nothing when there is no error:
// a clean run exits 0, an error exits non-zero with one "file:line:column: message" line per error.
type OxLint struct {
}

// oxlintUnixLine matches "path:line:column: message [Severity/rule]".
var oxlintUnixLine = regexp.MustCompile(`^(.+?):(\d+):(\d+): (.*)$`)

// oxlintVersion returns the exact oxlint version installed in node_modules/oxlint/package.json,
// or "" when oxlint is not installed. The npx fallback only runs that exact version: no range nor
// "latest" freshly pulled from the registry.
func oxlintVersion(path string) string {
	var installed struct {
		Version string `json:"version"`
	}
	data, err := os.ReadFile(filepath.Join(path, "node_modules", "oxlint", "package.json"))
	if err != nil || json.Unmarshal(data, &installed) != nil {
		return ""
	}
	return installed.Version
}

func (o *OxLint) run(c config.Config, options string) (bytes.Buffer, bytes.Buffer, error) {
	var stdout, stderr bytes.Buffer
	version := oxlintVersion(c.Path)
	if version == "" {
		stderr.WriteString("oxlint is not installed in node_modules: run `yarn install` (or `npm install`) first")
		return stdout, stderr, fmt.Errorf("oxlint is not installed")
	}

	// node_modules is only ignored through .gitignore, which may sit above the linted folder
	oxlintArgs := " --quiet --format=unix --ignore-pattern='**/node_modules/**' --no-error-on-unmatched-pattern" + options
	script := `cd /data
if [ -x node_modules/.bin/oxlint ]; then
	node_modules/.bin/oxlint` + oxlintArgs + ` 2>/tmp/oxlint.err
	code=$?
	if [ $code -eq 0 ] || ! grep -q "Cannot find native binding" /tmp/oxlint.err; then
		cat /tmp/oxlint.err >&2
		exit $code
	fi
fi
npx_oxlint() {
	cd / && npx --yes --package="oxlint@$OXLINT_VERSION" -c "$1"
}
# Install (or repair) under a lock: parallel containers share the cache volume
exec 9>/root/.npm/oxlint.lock
flock 9
npx_oxlint "oxlint --version" >/dev/null 2>&1
if [ $? -eq 127 ]; then
	for entry in /root/.npm/_npx/*/; do
		# the volume only holds oxlint: an entry without its binary is a broken install
		if [ ! -e "$entry/node_modules/.bin/oxlint" ]; then
			rm -rf "$entry"
		fi
	done
	npx_oxlint "oxlint --version" >/dev/null 2>&1
fi
flock -u 9
npx_oxlint "cd /data && oxlint` + oxlintArgs + `"`
	cmd := exec.Command("docker", "run", "--rm", "--quiet",
		"-v", c.Path+":/data", "-v", "linters-npm-cache:/root/.npm",
		"-e", "OXLINT_VERSION="+version,
		"node:"+c.Version+"-slim", "sh", "-c", script)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout, stderr, err
}

func (o *OxLint) ExecuteDetailed(c config.Config) ([]LintResult, error) {
	stdout, stderr, err := o.run(c, "")
	if err == nil {
		return []LintResult{}, nil
	}

	results := []LintResult{}
	for _, line := range strings.Split(stdout.String(), "\n") {
		m := oxlintUnixLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		lineNum, _ := strconv.Atoi(m[2])
		column, _ := strconv.Atoi(m[3])
		// m[1] is relative to /data, the mounted src folder: located in it, so that src folders stay apart
		results = append(results, LintResult{
			Rule:     o.Slug(),
			File:     filepath.Join(c.Path, strings.TrimPrefix(m[1], "/data/")),
			Line:     lineNum,
			Column:   column,
			Message:  m[4],
			Severity: "error",
		})
	}

	// No parseable diagnostic (missing node_modules, native binding, docker...): show the raw output
	if len(results) == 0 {
		raw := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
		results = append(results, LintResult{
			Rule:     o.Slug(),
			File:     c.Path,
			Message:  "oxlint: " + shortOutput(raw),
			Severity: "error",
		})
	}

	return results, fmt.Errorf("oxlint errors found")
}

func (o *OxLint) Execute(c config.Config) (string, error) {
	results, err := o.ExecuteDetailed(c)
	if err != nil {
		return fmt.Sprintf("%d errors", len(results)), err
	}
	return "", nil
}

func (o *OxLint) Name() string {
	return "Run oxlint"
}

func (o *OxLint) Slug() string {
	return "oxlint"
}

func (o *OxLint) CanFix() bool {
	return true
}

// Fix applies oxlint's safe fixes; it fails when errors remain that oxlint cannot fix.
func (o *OxLint) Fix(c config.Config) (string, error) {
	stdout, stderr, err := o.run(c, " --fix")
	if err != nil {
		// the errors left are on stdout
		if msg := strings.TrimSpace(stdout.String() + "\n" + stderr.String()); msg != "" {
			err = fmt.Errorf("%w: %s", err, shortOutput(msg))
		}
	}
	return stdout.String(), err
}
