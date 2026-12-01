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

// OxLint runs oxlint in a Node container, at the project's oxlint version (see oxlintVersion).
// oxlint ships a native binding per OS/libc, so the project's node_modules (installed on macOS,
// Windows or a musl host) may lack the Linux one: npx installs oxlint and its Linux binding
// instead, once per version, in the linters-npm-cache Docker volume.
// npx runs from / because, from the project, it would reuse the project's own oxlint package.
// The image is Debian-based (node:<version>-slim): npx resolves the glibc binding.
// --quiet drops warnings and --format=unix prints nothing when there is no error:
// a clean run exits 0, an error exits non-zero with one "file:line:column: message" line per error.
type OxLint struct {
}

// oxlintUnixLine matches "path:line:column: message [Severity/rule]".
var oxlintUnixLine = regexp.MustCompile(`^(.+?):(\d+):(\d+): (.*)$`)

// oxlintVersion returns the installed oxlint version (node_modules/oxlint/package.json),
// else the oxlint range declared in package.json, else "latest".
func oxlintVersion(path string) string {
	var installed struct {
		Version string `json:"version"`
	}
	if data, err := os.ReadFile(filepath.Join(path, "node_modules", "oxlint", "package.json")); err == nil {
		if json.Unmarshal(data, &installed) == nil && installed.Version != "" {
			return installed.Version
		}
	}

	var project struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if data, err := os.ReadFile(filepath.Join(path, "package.json")); err == nil {
		if json.Unmarshal(data, &project) == nil {
			if v := project.DevDependencies["oxlint"]; v != "" {
				return v
			}
			if v := project.Dependencies["oxlint"]; v != "" {
				return v
			}
		}
	}

	return "latest"
}

func (o *OxLint) run(c config.Config, options string) (bytes.Buffer, bytes.Buffer, error) {
	// node_modules is only ignored through .gitignore, which may sit above the linted folder
	script := "cd /data && oxlint --quiet --format=unix --ignore-pattern='**/node_modules/**' --no-error-on-unmatched-pattern" + options
	cmd := exec.Command("docker", "run", "--rm", "--workdir=/",
		"-v", c.Path+":/data", "-v", "linters-npm-cache:/root/.npm",
		"node:"+c.Version+"-slim",
		"npx", "--yes", "--package=oxlint@"+oxlintVersion(c.Path), "-c", script)
	var stdout, stderr bytes.Buffer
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
		results = append(results, LintResult{
			Rule:     o.Slug(),
			File:     m[1],
			Line:     lineNum,
			Column:   column,
			Message:  m[4],
			Severity: "error",
		})
	}

	// No parseable diagnostic (missing node_modules, native binding, docker...): show the raw output
	if len(results) == 0 {
		raw := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
		if len(raw) > 500 {
			raw = raw[:500] + "..."
		}
		results = append(results, LintResult{
			Rule:     o.Slug(),
			File:     c.Path,
			Message:  "oxlint: " + raw,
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
	stdout, _, err := o.run(c, " --fix")
	return stdout.String(), err
}
