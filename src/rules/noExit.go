package rules

import (
	"regexp"

	"github.com/Consoneo/linters/src/config"
)

// exitCall matches exit or die (its alias): both are reserved words, so a match is a call, a
// statement (`exit;`) or an expression (`default => exit,`), unless notCall excludes it.
var exitCall = regexp.MustCompile(`(?i)\b(exit|die)\b`)

type NoExit struct {
}

func (o *NoExit) Execute(config config.Config) (string, error) {
	return callsOutput(o.ExecuteDetailed(config))
}

// ExecuteDetailed returns a result per call, with its file and line (see FindPhpCalls).
func (o *NoExit) ExecuteDetailed(c config.Config) ([]LintResult, error) {
	return FindPhpCalls(c.Path, o.Slug(), exitCall, "exit", "die")
}

func (o *NoExit) Name() string {
	return "Check for exit or die in code"
}

func (o *NoExit) Slug() string {
	return "no-exit"
}

func (o *NoExit) CanFix() bool {
	return false
}

func (o *NoExit) Fix(config config.Config) (string, error) {
	return "", nil
}
