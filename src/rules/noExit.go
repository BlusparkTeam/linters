package rules

import "github.com/Consoneo/linters/src/config"

type NoExit struct {
}

func (o *NoExit) Execute(config config.Config) (string, error) {
	return GrepPhpFilesAndExpectNoMatch("exit;", config.Path)
}

func (o *NoExit) Name() string {
	return "Check for exit() in code"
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
