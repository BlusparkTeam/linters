package rules

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/Consoneo/linters/src/config"
	log "github.com/sirupsen/logrus"
)

type NoSyntaxError struct {
}

// noSyntaxErrorScript runs `php -l` on each PHP file (vendor and node_modules excluded) and prints its output only when it fails:
// php -l exits non-zero on a syntax error, while a valid file may still print notices (Deprecated...).
const noSyntaxErrorScript = `find /data \( -name vendor -o -name node_modules \) -prune -o -name '*.php' -exec sh -c 'for f; do out=$(php -l "$f" 2>&1) || echo "$out"; done' sh {} +`

// Execute reports the output of php -l for each file with a syntax error. A non-zero exit comes from
// docker or find, not from a syntax error.
func (o *NoSyntaxError) Execute(config config.Config) (string, error) {
	cmd := exec.Command("docker", "run", "--rm", "--quiet", "-v", config.Path+":/data", "php:"+config.Version+"-cli", "sh", "-c", noSyntaxErrorScript)
	log.Debug("Running command: ", cmd.String())
	// stdout only: stderr also holds docker's image pull progress
	output, err := cmd.Output()
	if err != nil {
		return string(output), withOutput(err, output, shellCommand(cmd.Args))
	}

	var failures []string
	for _, line := range strings.Split(string(output), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			failures = append(failures, line)
		}
	}
	if len(failures) > 0 {
		return strings.Join(failures, "\n"), fmt.Errorf("syntax errors: %s", strings.Join(failures, "; "))
	}
	return "", nil
}

func (o *NoSyntaxError) Name() string {
	return "Check for syntax errors in PHP files"
}

func (o *NoSyntaxError) Slug() string {
	return "no-syntax-error"
}

func (o *NoSyntaxError) CanFix() bool {
	return false
}

func (o *NoSyntaxError) Fix(config config.Config) (string, error) {
	return "", nil
}
