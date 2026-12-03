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

// FindPhpCalls lists the PHP files under path (vendor and node_modules excluded) calling a function
// that call matches, outside comments and strings (see callsIn). grep lists the files with a line
// matching one of patterns (extended regular expressions, case-insensitive), as it follows symbolic
// links and reports the files it cannot read; only those are read, so a match of call must start on
// a line that one of patterns matches. No call is correct; files with calls are an error listing
// them, even when grep also failed on some file (exit 2); a failure without any call is returned
// with grep's stderr only, as the files it listed hold no call.
func FindPhpCalls(path string, call *regexp.Regexp, patterns ...string) (string, error) {
	args := []string{"-lRiE", "--include=*.php", "--exclude-dir=vendor", "--exclude-dir=node_modules"}
	for _, pattern := range patterns {
		args = append(args, "-e", pattern)
	}
	cmd := exec.Command("grep", append(args, "--", path)...)
	log.Debug("Running command: ", cmd.String())
	stdout, err := cmd.Output()

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return "", nil
	}
	var files []string
	var readErr error
	for _, file := range strings.Split(strings.TrimSpace(string(stdout)), "\n") {
		if file == "" {
			continue
		}
		content, fileErr := os.ReadFile(file)
		if fileErr != nil {
			readErr = errors.Join(readErr, fileErr)
		} else if callsIn(call, string(content)) {
			files = append(files, file)
		}
	}
	if len(files) > 0 {
		return strings.Join(files, "\n"), fmt.Errorf("found in: %s", strings.Join(files, ", "))
	}
	if err != nil {
		return "", withOutput(err, nil, shellCommand(cmd.Args))
	}
	return "", readErr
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
			return fmt.Errorf("%w: %s\n(output truncated, run: %s)", err, lastOutput(output), command)
		}
		return fmt.Errorf("%w: %s", err, output)
	}
	return err
}

// maxOutput is the most bytes of a tool's output a failure reports.
const maxOutput = 500

// lastOutput keeps the end of a long output, where tools print their errors (after banners and
// progress), so that a failure does not flood the summary.
func lastOutput(output string) string {
	if len(output) <= maxOutput {
		return output
	}
	return "..." + strings.ToValidUTF8(output[len(output)-maxOutput:], "")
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
