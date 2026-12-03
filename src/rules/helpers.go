package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Consoneo/linters/src/config"
	log "github.com/sirupsen/logrus"
)

// fixerFileOutput represents a file entry in PHP-CS-Fixer JSON output
type fixerFileOutput struct {
	Name string `json:"name"`
	Diff string `json:"diff"`
}

// fixerJsonOutput represents the full PHP-CS-Fixer JSON output
type fixerJsonOutput struct {
	Files []fixerFileOutput `json:"files"`
}

// diffHunk represents a single hunk extracted from a diff
type diffHunk struct {
	Line    int
	Context string
}

// extractHunksFromDiff parses a unified diff and returns hunks with line numbers and diff context
func extractHunksFromDiff(diff string) []diffHunk {
	hunks := []diffHunk{}
	lines := strings.Split(diff, "\n")

	for i, line := range lines {
		if !strings.HasPrefix(line, "@@") {
			continue
		}

		// Parse "@@ -10,5 +10,6 @@" format
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		lineInfo := strings.TrimPrefix(parts[1], "-")
		lineNum := 0
		fmt.Sscanf(lineInfo, "%d", &lineNum)
		if lineNum <= 0 {
			continue
		}

		// Collect changed lines for this hunk (until next @@ or end)
		var hunkLines []string
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], "@@") {
				break
			}
			if strings.HasPrefix(lines[j], "-") || strings.HasPrefix(lines[j], "+") {
				hunkLines = append(hunkLines, lines[j])
			}
		}

		context := strings.Join(hunkLines, "\n")
		if context == "" {
			context = "style violation"
		}

		hunks = append(hunks, diffHunk{
			Line:    lineNum,
			Context: context,
		})
	}
	return hunks
}

// fixerImage returns the php-cs-fixer image of the PHP version, or of the FIXER_VERSION tag when set.
func fixerImage(version string) string {
	tag := os.Getenv("FIXER_VERSION")
	if tag == "" {
		tag = "3-php" + version
	}
	return "ghcr.io/php-cs-fixer/php-cs-fixer:" + tag
}

// containerPath matches /code/ at the start of a path: a path in the container of runFixer.
var containerPath = regexp.MustCompile(`(^|[\s'"(=:])/code/`)

// runFixer runs `php-cs-fixer <action> --rules=<ruleSet>` (action: check or fix) on c.Path, without
// cache: php-cs-fixer would write it in its working folder /code, the src folder, owned by root.
// Without --dry-run, php-cs-fixer exits 0 when it skips files it cannot parse: the list of files
// it did not fix, on stderr, makes the run fail too. A failure names the files by their path in
// c.Path, not in the container.
func runFixer(c config.Config, action, ruleSet string) (string, error) {
	cmd := exec.Command("docker", "run", "--rm", "--quiet", "-v", c.Path+":/code", fixerImage(c.Version), action, "--rules="+ruleSet, "--using-cache=no", ".")
	log.Debug("Running command: ", cmd.String())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil && strings.Contains(stderr.String(), "not fixed due to errors") {
		err = errors.New("some files were not fixed")
	}
	if err != nil {
		output := containerPath.ReplaceAllStringFunc(stdout.String()+"\n"+stderr.String(), func(path string) string {
			return strings.TrimSuffix(path, "/code/") + c.Path + "/"
		})
		return stdout.String(), withOutput(err, []byte(output), shellCommand(cmd.Args))
	}
	return stdout.String(), nil
}

// fixerDryRun runs php-cs-fixer in dry-run with the given rule set and returns one result per hunk to fix.
// Its exit code is a bit mask: 8 means some files need fixing; any other bit (4: files it could not
// parse, e.g. syntax newer than the PHP version; 1, 16, 32, 64: errors), a docker failure or no
// parsed violation means some files were not checked, reported as an error with stderr.
func fixerDryRun(c config.Config, ruleSet, ruleSlug, ruleName string) ([]LintResult, error) {
	cmd := exec.Command(
		"docker", "run", "--rm", "--quiet",
		"-v", c.Path+":/app",
		fixerImage(c.Version),
		"fix", "/app",
		"--rules="+ruleSet,
		"--dry-run",
		"--format=json",
		"--diff",
		"--using-cache=no",
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	if err == nil {
		return []LintResult{}, nil
	}

	results, jsonErr := parseFixerJsonOutput(stdout.Bytes(), ruleSlug, ruleName, c.Path)

	var exitErr *exec.ExitError
	if jsonErr != nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != 8 || len(results) == 0 {
		rawOutput := strings.TrimSpace(stderr.String())
		if rawOutput == "" {
			rawOutput = strings.TrimSpace(stdout.String())
		}
		// keep the end: php-cs-fixer prints its banner first and the files it could not parse last
		rawOutput = lastOutput(rawOutput)
		results = append(results, LintResult{
			Rule:     ruleSlug,
			File:     c.Path,
			Line:     0,
			Message:  fmt.Sprintf("%s (%s): %s", ruleName, err, rawOutput),
			Severity: "error",
		})
	}

	return results, fmt.Errorf("%s violations found", ruleName)
}

// parseFixerJsonOutput parses PHP-CS-Fixer JSON stdout and returns detailed LintResults, located
// in path (the folder mounted on /app) so that files of several src folders stay apart.
func parseFixerJsonOutput(stdout []byte, ruleSlug, ruleName, path string) ([]LintResult, error) {
	results := []LintResult{}

	var fixerOutput fixerJsonOutput
	if err := json.Unmarshal(stdout, &fixerOutput); err != nil {
		return results, err
	}

	for _, file := range fixerOutput.Files {
		cleanFile := filepath.Join(path, strings.TrimPrefix(file.Name, "/app/"))
		hunks := extractHunksFromDiff(file.Diff)

		if len(hunks) == 0 {
			// File has violations but no parseable hunks
			results = append(results, LintResult{
				Rule:     ruleSlug,
				File:     cleanFile,
				Line:     0,
				Column:   0,
				Message:  fmt.Sprintf("%s violation detected", ruleName),
				Severity: "error",
			})
			continue
		}

		for _, hunk := range hunks {
			results = append(results, LintResult{
				Rule:     ruleSlug,
				File:     cleanFile,
				Line:     hunk.Line,
				Column:   0,
				Message:  fmt.Sprintf("%s: %s", ruleName, hunk.Context),
				Severity: "error",
			})
		}
	}

	return results, nil
}
