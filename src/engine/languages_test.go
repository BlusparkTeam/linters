package engine

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v2"
)

func parseYaml(t *testing.T, content string) ([]language, error) {
	var linters map[string]interface{}
	if err := yaml.Unmarshal([]byte(content), &linters); err != nil {
		t.Fatal(err)
	}
	return parseLanguages(linters, "/project")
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
	} {
		languages, err := parseYaml(t, tc.yaml)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v (languages %+v), want %q", tc.yaml, err, languages, tc.want)
		}
	}
}

func TestParseLanguages(t *testing.T) {
	languages, err := parseYaml(t, "lints:\n  javascript:\n    version: 20\n    src: [front]\n  php:\n    version: \"8.3\"\n    src: [./src/, /abs/lib]\n    rules: [psr12]\n    commands: [make check]\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(languages) != 2 {
		t.Fatalf("languages = %+v, want php and javascript", languages)
	}
	php, js := languages[0], languages[1]
	if php.name != "php" || php.version != "8.3" || php.pattern != "*.php" || strings.Join(php.src, ",") != "/project/src,/abs/lib" ||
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
