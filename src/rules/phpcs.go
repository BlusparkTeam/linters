package rules

import (
	"github.com/Consoneo/linters/src/config"
)

type PhpCS struct {
}

func (o *PhpCS) Execute(c config.Config) (string, error) {
	return runFixer(c, "check", "@PSR12")
}

func (o *PhpCS) Name() string {
	return "Run PHP CS Fixer"
}

func (o *PhpCS) Slug() string {
	return "phpcs"
}

func (o *PhpCS) CanFix() bool {
	return true
}

func (o *PhpCS) Fix(c config.Config) (string, error) {
	return runFixer(c, "fix", "@PSR12")
}
