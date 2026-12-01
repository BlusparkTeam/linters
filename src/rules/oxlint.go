package rules

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/Consoneo/linters/src/config"
)

// OxLint runs the project's own oxlint (node_modules/.bin/oxlint) in a Node container.
// The image is Debian-based (node:<version>-slim), not Alpine: oxlint ships a native binding
// per libc, and node_modules installed on a glibc host has no musl binding.
// --quiet drops warnings and --format=unix prints nothing when there is no error,
// so a clean run gives an empty output and exit code 0.
type OxLint struct {
}

// oxlintUnixLine matches "path:line:column: message [Severity/rule]".
var oxlintUnixLine = regexp.MustCompile(`^(.+?):(\d+):(\d+): (.*)$`)

func (o *OxLint) command(c config.Config, options string) string {
	return "docker run --rm --workdir=/data -v " + c.Path + ":/data node:" + c.Version + "-slim node_modules/.bin/oxlint --quiet --format=unix" + options
}

func (o *OxLint) ExecuteDetailed(c config.Config) ([]LintResult, error) {
	cmd := exec.Command("bash", "-c", o.command(c, ""))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	if err == nil && stdout.Len() == 0 {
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

func (o *OxLint) Fix(c config.Config) (string, error) {
	return ExecuteCommandAndExpectNoResultToBeCorrect(o.command(c, " --fix"))
}
