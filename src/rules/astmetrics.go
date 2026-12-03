package rules

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Consoneo/linters/src/config"
	log "github.com/sirupsen/logrus"
)

type AstMetrics struct {
}

// astMetricsDownload serializes the binary download: rules of several src folders run in parallel,
// and the download script writes ./ast-metrics in the current directory.
var astMetricsDownload sync.Mutex

func (o *AstMetrics) Execute(c config.Config) (string, error) {

	// Downloading binary if needed
	binaryPath := os.TempDir() + string(os.PathSeparator) + "ast-metrics"
	if out, err := downloadAstMetrics(binaryPath); err != nil {
		return out, err
	}

	command := binaryPath + " analyze --non-interactive --report-html=" + astMetricsReport(c.Path) + " " + c.Path
	log.Debug("Executing command: ", command)

	r, err := ExecuteCommandAndExpectNoResultToBeCorrect(command)

	return r, err
}

func downloadAstMetrics(binaryPath string) (string, error) {
	astMetricsDownload.Lock()
	defer astMetricsDownload.Unlock()

	fileExists, err := os.Stat(binaryPath)
	if err == nil && fileExists != nil {
		return "", nil
	}

	log.Debug("AstMetrics binary not found, downloading it")
	// to /tmp/ast-metrics
	command := "curl -s https://raw.githubusercontent.com/Halleck45/ast-metrics/main/scripts/download.sh|bash && chmod +x ast-metrics && mv ast-metrics " + binaryPath
	log.Debug("Executing command: ", command)
	cmd := exec.Command("sh", "-c", command)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// astMetricsReport returns the report folder of a src folder, from its path relative to the current
// directory: build/astmetrics/<path> for a src inside it (build/astmetrics itself for "."), and
// build/astmetrics/<path with "/" replaced by "_"> for one outside it (../shared/lib gives
// .._shared_lib), so that two src folders never share a report.
func astMetricsReport(path string) string {
	wd, err := os.Getwd()
	if err != nil {
		return filepath.Join("build", "astmetrics", filepath.Base(path))
	}
	rel, err := filepath.Rel(wd, path)
	if err != nil {
		return filepath.Join("build", "astmetrics", filepath.Base(path))
	}
	if !filepath.IsLocal(rel) && rel != "." {
		rel = strings.ReplaceAll(filepath.ToSlash(rel), "/", "_")
	}
	return filepath.Join("build", "astmetrics", rel)
}

func (o *AstMetrics) Name() string {
	return "Runs AstMetrics static analysis"
}

func (o *AstMetrics) Slug() string {
	return "ast-metrics"
}

func (o *AstMetrics) CanFix() bool {
	return false
}

func (o *AstMetrics) Fix(config config.Config) (string, error) {
	return "", nil
}
