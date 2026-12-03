package rules

import (
	"regexp"

	"github.com/Consoneo/linters/src/config"
)

// dumpCall matches a call of var_dump, xdebug_var_dump, debug_zval_dump, dump (Symfony), bdump and
// barDump (Tracy) or dd (Symfony, Laravel).
var dumpCall = regexp.MustCompile(`(?i)\b(var_dump|xdebug_var_dump|debug_zval_dump|dump|bdump|bardump|dd)\s*\(`)

// dumpLines are the grep patterns of the lines a dumpCall starts on: `dd` followed by `(`, or by the
// end of the line or a comment before which `(` may come, so that `$address` is not read.
var dumpLines = []string{`dump`, `dd[[:space:]]*($|\(|/[*/]|#)`}

type NoDump struct {
}

func (o *NoDump) Execute(config config.Config) (string, error) {
	return callsOutput(o.ExecuteDetailed(config))
}

// ExecuteDetailed returns a result per call, with its file and line (see FindPhpCalls).
func (o *NoDump) ExecuteDetailed(c config.Config) ([]LintResult, error) {
	return FindPhpCalls(c.Path, o.Slug(), dumpCall, dumpLines...)
}

func (o *NoDump) Name() string {
	return "Check for var_dump, dump or dd in code"
}

func (o *NoDump) Slug() string {
	return "no-dump"
}

func (o *NoDump) CanFix() bool {
	return false
}

func (o *NoDump) Fix(config config.Config) (string, error) {
	return "", nil
}
