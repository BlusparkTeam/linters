package rules

import "github.com/Consoneo/linters/src/config"

type Symfony struct {
}

func (o *Symfony) Execute(c config.Config) (string, error) {
	return runFixer(c, "check", "@Symfony")
}

func (o *Symfony) Name() string {
	return "Check for PHPCS @Symfony rules compliance"
}

func (o *Symfony) Slug() string {
	return "symfony"
}

func (o *Symfony) CanFix() bool {
	return true
}

func (o *Symfony) Fix(c config.Config) (string, error) {
	return runFixer(c, "fix", "@Symfony")
}

