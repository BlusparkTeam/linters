package rules

import (
	"os/exec"

	"github.com/Consoneo/linters/src/config"
)

type PhpStan struct {
}

func (o *PhpStan) Execute(c config.Config) (string, error) {
	return runCommand(exec.Command("docker", "run", "--rm", "--quiet", "-v", c.Path+":/app", "ghcr.io/phpstan/phpstan", "analyse", "."))
}

func (o *PhpStan) Name() string {
	return "Run PHPStan analysis"
}

func (o *PhpStan) Slug() string {
	return "phpstan"
}

func (o *PhpStan) CanFix() bool {
	return false
}

func (o *PhpStan) Fix(config config.Config) (string, error) {
	return "", nil
}

