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
// directory with "/" replaced by "_": build/astmetrics/<path> for a src inside it (front/app gives
// front_app, "." gives _root), build/astmetrics/_outside/<path with ".." as "up"> for one outside it
// (../shared/lib gives _outside/up_shared_lib). Reports are never nested: ast-metrics writes
// subfolders (data...) in each report.
func astMetricsReport(path string) string {
	wd, err := os.Getwd()
	if err != nil {
		return filepath.Join("build", "astmetrics", filepath.Base(path))
	}
	rel, err := filepath.Rel(wd, path)
	if err != nil {
		return filepath.Join("build", "astmetrics", filepath.Base(path))
	}
	segments := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case rel == ".":
		segments = []string{"_root"}
	case !filepath.IsLocal(rel):
		// ".." would take the report out of build/astmetrics
		for i, segment := range segments {
			if segment == ".." {
				segments[i] = "up"
			}
		}
		return filepath.Join("build", "astmetrics", "_outside", strings.Join(segments, "_"))
	}
	return filepath.Join("build", "astmetrics", strings.Join(segments, "_"))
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
