package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Consoneo/linters/src/config"
	log "github.com/sirupsen/logrus"
)

type AstMetrics struct {
}

// astMetricsVersion is the ast-metrics release run by the rule. To upgrade it, update the checksums
// with the release's asset digests:
// gh api repos/ast-metrics/ast-metrics/releases/tags/<version> -q '.assets[] | "\(.name) \(.digest)"'
const astMetricsVersion = "v0.44.0"

// astMetricsURL is the folder of the release's binaries; replaced in tests.
var astMetricsURL = "https://github.com/ast-metrics/ast-metrics/releases/download/" + astMetricsVersion + "/"

// astMetricsChecksums are the sha256 of the release's binaries, by asset name.
var astMetricsChecksums = map[string]string{
	"ast-metrics_Linux_x86_64":       "b1f412033425385fd4496910882d51de4192686840bda379b63be95180e2e401",
	"ast-metrics_Linux_arm64":        "e90b26be012daa743956e47094a87b2145e23a3004c1737f8d71d317c8e2e6d1",
	"ast-metrics_Darwin_x86_64":      "bc7e5a46d1abc9cdba4034fdd309404f3905baba9cbd5ee1a249359bf2d327e6",
	"ast-metrics_Darwin_arm64":       "ae7dcf246928c1995c584b920c2fbee4048455f44fa17701369fbdfdcb1adb72",
	"ast-metrics_Windows_x86_64.exe": "0e9abc1a24a4548a0ff8504951717243990da16816efc902fe6b96fe453cacdd",
}

// astMetricsAsset is the name of the release's binary for this OS and architecture.
func astMetricsAsset() string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "arm64"}[runtime.GOARCH]
	name := "ast-metrics_" + strings.ToUpper(runtime.GOOS[:1]) + runtime.GOOS[1:] + "_" + arch
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// astMetricsDownload serializes the binary download: rules of several src folders run in parallel.
var astMetricsDownload sync.Mutex

func (o *AstMetrics) Execute(c config.Config) (string, error) {
	binaryPath, err := downloadAstMetrics()
	if err != nil {
		return "", err
	}

	return runCommand(exec.Command(binaryPath, "analyze", "--non-interactive", "--report-html="+astMetricsReport(c.Path), c.Path))
}

// astMetricsClient downloads the binary: a stalled download must not hang a git hook forever.
var astMetricsClient = &http.Client{Timeout: 10 * time.Minute}

// downloadAstMetrics returns the path of the pinned ast-metrics binary, in the user's cache folder,
// once its sha256 is the release's. The cached binary is checked on every run, and downloaded
// again when it does not match (corrupted, or replaced).
func downloadAstMetrics() (string, error) {
	astMetricsDownload.Lock()
	defer astMetricsDownload.Unlock()

	asset := astMetricsAsset()
	checksum, ok := astMetricsChecksums[asset]
	if !ok {
		return "", fmt.Errorf("ast-metrics %s has no binary for %s/%s", astMetricsVersion, runtime.GOOS, runtime.GOARCH)
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cacheDir, "linters", "ast-metrics", astMetricsVersion)
	binaryPath := filepath.Join(dir, asset)
	if fileSha256(binaryPath) == checksum {
		return binaryPath, nil
	}

	log.Debug("Downloading ", astMetricsURL+asset)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	// written aside, then renamed: an interrupted or rejected download never takes binaryPath
	tmp, err := os.CreateTemp(dir, "ast-metrics-*.download")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	resp, err := astMetricsClient.Get(astMetricsURL + asset)
	if err != nil {
		return "", fmt.Errorf("downloading ast-metrics: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading ast-metrics: %s", resp.Status)
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, hash), resp.Body); err != nil {
		return "", fmt.Errorf("downloading ast-metrics: %w", err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != checksum {
		return "", fmt.Errorf("downloading ast-metrics: sha256 %s, want %s", got, checksum)
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), binaryPath); err != nil {
		return "", err
	}
	return binaryPath, nil
}

// fileSha256 returns the hex sha256 of a file, or "" when it cannot be read.
func fileSha256(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return ""
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// astMetricsReport returns the report folder of a src folder, from its path relative to the current
// directory with "/" replaced by "_": build/linters/astmetrics/<path> for a src inside it (front/app gives
// front_app, "." gives _root), build/linters/astmetrics/_outside/<path with ".." as "up"> for one outside it
// (../shared/lib gives _outside/up_shared_lib). Reports are never nested: ast-metrics writes
// subfolders (data...) in each report.
func astMetricsReport(path string) string {
	wd, err := os.Getwd()
	if err != nil {
		return filepath.Join(ReportDir, "astmetrics", filepath.Base(path))
	}
	rel, err := filepath.Rel(wd, path)
	if err != nil {
		return filepath.Join(ReportDir, "astmetrics", filepath.Base(path))
	}
	segments := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case rel == ".":
		segments = []string{"_root"}
	case !filepath.IsLocal(rel):
		// ".." would take the report out of build/linters/astmetrics
		for i, segment := range segments {
			if segment == ".." {
				segments[i] = "up"
			}
		}
		return filepath.Join(ReportDir, "astmetrics", "_outside", strings.Join(segments, "_"))
	}
	return filepath.Join(ReportDir, "astmetrics", strings.Join(segments, "_"))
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
