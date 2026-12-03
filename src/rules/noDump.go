package rules

import (
	"regexp"

	"github.com/Consoneo/linters/src/config"
)

// dumpCall matches a call of var_dump, xdebug_var_dump, debug_zval_dump, dump (Symfony), bdump and
// barDump (Tracy) or dd (Symfony, Laravel).
var dumpCall = regexp.MustCompile(`(?i)\b(var_dump|xdebug_var_dump|debug_zval_dump|dump|bdump|bardump|dd)\s*\(`)

type NoDump struct {
}

func (o *NoDump) Execute(config config.Config) (string, error) {
	return FindPhpCalls(config.Path, dumpCall, "dump", "dd")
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
