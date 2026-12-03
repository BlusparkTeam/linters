package rules

import (
	"errors"
	"fmt"
	"os/exec"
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
		return "", withStderr(err)
	}

	log.Debug("Command output: ", string(stdout))

	// if stdout is empty, returns OK
	if string(stdout) == "" {
		return "", nil
	}

	// if stdout is not empty, returns the output
	return string(command), nil
}

// GrepPhpFilesAndExpectNoMatch lists the PHP files under path containing pattern (case-insensitive,
// vendor and node_modules excluded). No match is correct; matching files are an error listing them,
// even when grep also failed on some file (exit 2); a failure without any match is returned as is.
func GrepPhpFilesAndExpectNoMatch(pattern, path string) (string, error) {
	cmd := exec.Command("grep", "-lRiF", "--include=*.php", "--exclude-dir=vendor", "--exclude-dir=node_modules", "-e", pattern, "--", path)
	log.Debug("Running command: ", cmd.String())
	stdout, err := cmd.Output()

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return "", nil
	}
	files := strings.TrimSpace(string(stdout))
	if files == "" {
		if err == nil {
			err = fmt.Errorf("grep matched but listed no file")
		}
		return "", withStderr(err)
	}
	return files, fmt.Errorf("found in: %s", strings.ReplaceAll(files, "\n", ", "))
}

// withStderr adds the stderr captured by exec.Cmd.Output to err, so that a failure says why.
func withStderr(err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
			return fmt.Errorf("%w: %s", err, stderr)
		}
	}
	return err
}

// runCommand runs cmd, its arguments passed as is (no shell), and returns its stdout.
func runCommand(cmd *exec.Cmd) (string, error) {
	log.Debug("Running command: ", cmd.String())
	stdout, err := cmd.Output()
	if err != nil {
		return string(stdout), withStderr(err)
	}
	return string(stdout), nil
}

func CheckIfDockerIsInstalled() (string, error) {
	return ExecuteCommandAndExpectNoResultToBeCorrect("docker --version")
}
