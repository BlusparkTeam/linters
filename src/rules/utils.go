package rules

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	log "github.com/sirupsen/logrus"
)

func ExecuteCommandAndExpectNoResultToBeCorrect(command string) (string, error) {

	log.Debug("Running command: ", command)
	// execute the command
	cmd := exec.Command("bash", "-c", command)
	stdout, err := cmd.Output()
	if err != nil {
		log.Debug("command fails: ", command)
		return "", withOutput(err, stdout, command)
	}

	log.Debug("Command output: ", string(stdout))

	// if stdout is empty, returns OK
	if string(stdout) == "" {
		return "", nil
	}

	// if stdout is not empty, returns the output
	return string(command), nil
}

// FindPhpCalls returns a result per call, with its file and line, of a function that call matches
// in the PHP files under path (vendor and node_modules excluded), outside comments and strings (see
// callsIn), as rule slug. grep lists the files with a line matching one of patterns (extended
// regular expressions, case-insensitive), as it follows symbolic links and reports the files it
// cannot read; only those are read, so a match of call must start on a line that one of patterns
// matches. No call is correct; calls are an error listing them, even when grep also failed on some
// file (exit 2); a failure without any call is returned with grep's stderr only, as the files it
// listed hold no call, as a single result on path.
func FindPhpCalls(path, slug string, call *regexp.Regexp, patterns ...string) ([]LintResult, error) {
	args := []string{"-lRiE", "--include=*.php", "--exclude-dir=vendor", "--exclude-dir=node_modules"}
	for _, pattern := range patterns {
		args = append(args, "-e", pattern)
	}
	cmd := exec.Command("grep", append(args, "--", path)...)
	log.Debug("Running command: ", cmd.String())
	stdout, err := cmd.Output()

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return nil, nil
	}
	var results []LintResult
	var locations []string
	var readErr error
	for _, file := range strings.Split(strings.TrimSpace(string(stdout)), "\n") {
		if file == "" {
			continue
		}
		content, fileErr := os.ReadFile(file)
		if fileErr != nil {
			readErr = errors.Join(readErr, fileErr)
			continue
		}
		for _, found := range callsIn(call, string(content)) {
			results = append(results, LintResult{Rule: slug, File: file, Line: found.line, Message: found.name + " call", Severity: "error"})
			locations = append(locations, fmt.Sprintf("%s:%d", file, found.line))
		}
	}
	if len(results) > 0 {
		return results, fmt.Errorf("found in: %s", strings.Join(locations, ", "))
	}
	if err != nil {
		readErr = withOutput(err, nil, shellCommand(cmd.Args))
	}
	if readErr != nil {
		return []LintResult{{Rule: slug, File: path, Message: readErr.Error(), Severity: "error"}}, readErr
	}
	return nil, nil
}

// callsOutput returns the locations of the calls FindPhpCalls found, one per line, for Execute.
func callsOutput(results []LintResult, err error) (string, error) {
	if err != nil && len(results) > 0 && results[0].Line > 0 {
		locations := make([]string, len(results))
		for i, result := range results {
			locations[i] = fmt.Sprintf("%s:%d", result.File, result.Line)
		}
		return strings.Join(locations, "\n"), err
	}
	return "", err
}

// withOutput adds to err the stdout and the stderr (captured by exec.Cmd.Output) of the failed
// command, so that a failure says why: some tools print their diagnostics on stdout. A truncated
// output (e.g. eslint's or phpstan's list of violations) ends with the command that shows it all.
func withOutput(err error, stdout []byte, command string) error {
	output := string(stdout)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		output += "\n" + string(exitErr.Stderr)
	}
	if output = strings.TrimSpace(output); output != "" {
		if len(output) > maxOutput {
			return fmt.Errorf("%w: %s\n(output truncated, run: %s)", err, shortOutput(output), command)
		}
		return fmt.Errorf("%w: %s", err, output)
	}
	return err
}

// maxOutput is the most bytes of a tool's output a failure reports.
const maxOutput = 500

// shortOutput keeps the head (the first files a linter reports) and the tail (where tools print
// their errors, after banners and progress) of a long output, each cut at a line end, so that a
// failure does not flood the summary nor cut a line, unless a single line is longer than half of
// maxOutput.
func shortOutput(output string) string {
	if len(output) <= maxOutput {
		return output
	}
	half := maxOutput / 2
	head, tail := output[:half], output[len(output)-half:]
	// a cut just before a line end (head) or just after one (tail) keeps whole lines already
	if i := strings.LastIndex(head, "\n"); i > 0 && output[half] != '\n' {
		head = head[:i]
	}
	if i := strings.Index(tail, "\n"); i >= 0 && i < len(tail)-1 && output[len(output)-half-1] != '\n' {
		tail = tail[i+1:]
	}
	return strings.ToValidUTF8(head, "") + "\n...\n" + strings.ToValidUTF8(tail, "")
}

// tailOutput keeps the end of a long output, from a line start, for tools that print a banner first
// and their errors last.
func tailOutput(output string) string {
	if len(output) <= maxOutput {
		return output
	}
	tail := output[len(output)-maxOutput:]
	if i := strings.Index(tail, "\n"); i >= 0 && i < len(tail)-1 && output[len(output)-maxOutput-1] != '\n' {
		tail = tail[i+1:]
	}
	return "...\n" + strings.ToValidUTF8(tail, "")
}

// shellCommand returns args as a command to paste in a shell, quoting the arguments that need it.
func shellCommand(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		if arg != "" && strings.Trim(arg, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_=+.,/:@%") == "" {
			quoted[i] = arg
		} else {
			quoted[i] = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
		}
	}
	return strings.Join(quoted, " ")
}

// runCommand runs cmd, its arguments passed as is (no shell), and returns its stdout.
func runCommand(cmd *exec.Cmd) (string, error) {
	log.Debug("Running command: ", cmd.String())
	stdout, err := cmd.Output()
	if err != nil {
		return string(stdout), withOutput(err, stdout, shellCommand(cmd.Args))
	}
	return string(stdout), nil
}

func CheckIfDockerIsInstalled() (string, error) {
	return ExecuteCommandAndExpectNoResultToBeCorrect("docker --version")
}
