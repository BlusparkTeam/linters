package rules

import (
	"fmt"

	"github.com/Consoneo/linters/src/config"
)

type Psr1 struct {
}

func (o *Psr1) ExecuteDetailed(c config.Config) ([]LintResult, error) {
	return fixerDryRun(c, "@PSR1", o.Slug(), "PSR-1")
}

func (o *Psr1) Execute(c config.Config) (string, error) {
	results, err := o.ExecuteDetailed(c)
	if err != nil {
		return fmt.Sprintf("%d violations", len(results)), err
	}
	return "", nil
}

func (o *Psr1) Name() string {
	return "Check for PSR1 compliance"
}

func (o *Psr1) Slug() string {
	return "psr1"
}

func (o *Psr1) CanFix() bool {
	return true
}

func (o *Psr1) Fix(c config.Config) (string, error) {
	return runFixer(c, "fix", "@PSR1")
}

