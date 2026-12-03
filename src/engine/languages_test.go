package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v2"
)

// projectDir creates a project with the given folders and returns its path.
func projectDir(t *testing.T, folders ...string) string {
	dir := t.TempDir()
	for _, folder := range folders {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// parseYaml parses content in a project holding the folders src and front.
func parseYaml(t *testing.T, content string) ([]language, error) {
	return parseYamlIn(t, content, projectDir(t, "src", "front"))
}

func parseYamlIn(t *testing.T, content, wd string) ([]language, error) {
	var linters map[string]interface{}
	if err := yaml.Unmarshal([]byte(content), &linters); err != nil {
		t.Fatal(err)
	}
	return parseLanguages(linters, wd)
}

func TestParseLanguagesRejectsMalformedConfig(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"other: 1\n", "lints: missing"},
		{"lints: 1\n", "lints: missing or not a map"},
		{"lints:\n  php: 1\n", "lints.php: not a map"},
		{"lints:\n  php:\n    rules: [psr12]\n", "lints.php.src: missing"},
		{"lints:\n  php:\n    version: \"8.3\"\n    src: src\n", "lints.php.src: not a list"},
		{"lints:\n  php:\n    version: \"8.3\"\n    src: [\"\"]\n", "lints.php.src:  is not a non-empty string"},
		{"lints:\n  php:\n    version: \"8.3\"\n    src: [src]\n    rules: psr12\n", "lints.php.rules: not a list"},
		{"lints:\n  php:\n    version: \"8.3\"\n    src: [src]\n    commands: [1]\n", "lints.php.commands: 1 is not a non-empty string"},
		{"lints:\n  php:\n    src: [src]\n    rules: [no-dump, psr12]\n", "lints.php.version: missing, required by psr12"},
		{"lints:\n  php:\n    src: [src]\n    version: 8.4\n", `lints.php.version: 8.4 is not a string, quote it, e.g. "8.4"`},
		// typos must not silently disable a check
		{"lints:\n  javascipt:\n    src: [front]\n", "lints.javascipt: unknown language"},
		{"lints:\n  php:\n    src: [src]\n    rule: [no-dump]\n", "lints.php.rule: unknown key"},
		{"lints:\n  php:\n    src: [src]\n    rules: [no-dump, nodump]\n", "lints.php.rules: unknown rule nodump"},
		{"lints:\n  php:\n    src: [src, scr]\n", "lints.php.src: scr is not a folder"},
	} {
		languages, err := parseYaml(t, tc.yaml)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v (languages %+v), want %q", tc.yaml, err, languages, tc.want)
		}
	}
}

func TestParseLanguages(t *testing.T) {
	wd, lib := projectDir(t, "src", "front"), projectDir(t)
	languages, err := parseYamlIn(t, "lints:\n  javascript:\n    version: 20\n    src: [front]\n  php:\n    version: \"8.3\"\n    src: [./src/, "+lib+"]\n    rules: [psr12]\n    commands: [make check]\n", wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(languages) != 2 {
		t.Fatalf("languages = %+v, want php and javascript", languages)
	}
	php, js := languages[0], languages[1]
	if php.name != "php" || php.version != "8.3" || php.pattern != "*.php" || strings.Join(php.src, ",") != filepath.Join(wd, "src")+","+lib ||
		strings.Join(php.rules, ",") != "psr12" || strings.Join(php.commands, ",") != "make check" {
		t.Errorf("php = %+v", php)
	}
	if js.name != "javascript" || js.version != "20" || js.rules != nil || js.commands != nil {
		t.Errorf("javascript = %+v", js)
	}
}

// A PHP version is only required by the rules that use it.
func TestParseLanguagesWithoutPhpVersion(t *testing.T) {
	languages, err := parseYaml(t, "lints:\n  php:\n    src: [src]\n    rules: [no-dump, no-exit, phpstan, ast-metrics]\n    commands: [make check]\n")
	if err != nil || len(languages) != 1 {
		t.Fatalf("languages = %+v, err = %v, want php without error", languages, err)
	}
}

// linters init writes a .linters.yaml indented with spaces, that the engine reads as written.
func TestInitConfigWritesValidYaml(t *testing.T) {
	dir := projectDir(t, "src", "src2", "front")
	chdir(t, dir)

	(&Analyse{}).InitConfig()

	content, err := os.ReadFile(".linters.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "\t") {
		t.Fatalf(".linters.yaml contains tabs:\n%s", content)
	}
	var linters map[string]interface{}
	if err := yaml.Unmarshal(content, &linters); err != nil {
		t.Fatalf(".linters.yaml: %v", err)
	}
	languages, err := parseLanguages(linters, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(languages) != 2 || strings.Join(languages[0].commands, ",") != "bash mycustomcommand.sh" {
		t.Fatalf("languages = %+v, want php with its command, and javascript", languages)
	}
}

// chdir makes dir the current directory for the test.
func chdir(t *testing.T, dir string) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
}
