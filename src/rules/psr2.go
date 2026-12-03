package rules

import (
	"fmt"

	"github.com/Consoneo/linters/src/config"
)

type Psr2 struct {
}

func (o *Psr2) ExecuteDetailed(c config.Config) ([]LintResult, error) {
	return fixerDryRun(c, "@PSR2", o.Slug(), "PSR-2")
}

func (o *Psr2) Execute(c config.Config) (string, error) {
	results, err := o.ExecuteDetailed(c)
	if err != nil {
		return fmt.Sprintf("%d violations", len(results)), err
	}
	return "", nil
}

func (o *Psr2) Name() string {
	return "Check for PSR2 compliance"
}

func (o *Psr2) Slug() string {
	return "psr2"
}

func (o *Psr2) CanFix() bool {
	return true
}

func (o *Psr2) Fix(config config.Config) (string, error) {
	command := "docker run --rm -v " + config.Path + ":/code ghcr.io/php-cs-fixer/php-cs-fixer:${FIXER_VERSION:-3-php" + config.Version + "} fix --rules=@PSR2 ."
	return ExecuteCommandAndExpectNoResultToBeCorrect(command)
}

