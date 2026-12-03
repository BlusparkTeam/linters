package rules

import (
	"os/exec"

	"github.com/Consoneo/linters/src/config"
)

type EsLint struct {
}

func (o *EsLint) Execute(c config.Config) (string, error) {
	return runCommand(exec.Command("docker", "run", "--rm", "--quiet", "--workdir=/data", "-v", c.Path+":/data", "node:"+c.Version+"-alpine", "node_modules/.bin/eslint", "/data"))
}

func (o *EsLint) Name() string {
	return "Run ESLint"
}

func (o *EsLint) Slug() string {
	return "eslint"
}

func (o *EsLint) CanFix() bool {
	return false
}

func (o *EsLint) Fix(config config.Config) (string, error) {
	return "", nil
}
