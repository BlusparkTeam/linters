package rules

import (
	"regexp"

	"github.com/Consoneo/linters/src/config"
)

// exitCall matches exit or die (its alias), with or without arguments, ending a statement or a
// PHP block.
var exitCall = regexp.MustCompile(`(?i)\b(exit|die)\s*([;(]|\?>)`)

type NoExit struct {
}

func (o *NoExit) Execute(config config.Config) (string, error) {
	return FindPhpCalls(config.Path, exitCall, "exit", "die")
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
