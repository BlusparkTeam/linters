package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/Consoneo/linters/src/rules"
)

// language is the validated configuration of one language of .linters.yaml.
type language struct {
	name     string
	version  string
	pattern  string
	src      []string
	rules    []string
	commands []string
}

var languagePatterns = map[string]string{
	"php":        "*.php",
	"javascript": "*.js",
	"css":        "*.css",
	"html":       "*.html",
}

// phpVersionRules are the PHP rules whose Docker image is tagged with the PHP version.
var phpVersionRules = map[string]bool{
	"psr1": true, "psr2": true, "psr12": true, "phpcs": true, "symfony": true, "no-syntax-error": true,
}

// languageKeys are the keys a language of .linters.yaml may hold.
var languageKeys = map[string]bool{"version": true, "src": true, "rules": true, "commands": true}

// parseLanguages validates the decoded .linters.yaml and returns its configured languages, in the
// order php, javascript, css, html, with src folders made absolute from wd. A malformed value is an
// error, never a panic. So is an unknown language, key or rule, or a src folder that does not exist:
// a typo must not silently disable a check.
func parseLanguages(linters map[string]interface{}, wd string) ([]language, error) {
	lints, ok := linters["lints"].(map[interface{}]interface{})
	if !ok {
		return nil, fmt.Errorf("lints: missing or not a map")
	}
	for _, name := range sortedKeys(lints) {
		if _, ok := languagePatterns[name]; !ok {
			return nil, fmt.Errorf("lints.%s: unknown language, expected php, javascript, css or html", name)
		}
	}

	var languages []language
	for _, name := range []string{"php", "javascript", "css", "html"} {
		value, ok := lints[name]
		if !ok {
			continue
		}
		yamlConfig, ok := value.(map[interface{}]interface{})
		if !ok {
			return nil, fmt.Errorf("lints.%s: not a map", name)
		}

		for _, key := range sortedKeys(yamlConfig) {
			if !languageKeys[key] {
				return nil, fmt.Errorf("lints.%s.%s: unknown key, expected version, src, rules or commands", name, key)
			}
		}

		lang := language{name: name, pattern: languagePatterns[name]}
		var err error

		if _, ok := yamlConfig["src"]; !ok {
			return nil, fmt.Errorf("lints.%s.src: missing", name)
		}
		if lang.src, err = stringList(yamlConfig, "src"); err != nil {
			return nil, fmt.Errorf("lints.%s.%w", name, err)
		}
		for i, dir := range lang.src {
			if !filepath.IsAbs(dir) {
				lang.src[i] = filepath.Join(wd, dir)
			}
			if info, err := os.Stat(lang.src[i]); err != nil || !info.IsDir() {
				return nil, fmt.Errorf("lints.%s.src: %s is not a folder", name, dir)
			}
		}
		if lang.rules, err = stringList(yamlConfig, "rules"); err != nil {
			return nil, fmt.Errorf("lints.%s.%w", name, err)
		}
		for _, rule := range lang.rules {
			if !isRule(rule) {
				return nil, fmt.Errorf("lints.%s.rules: unknown rule %s, see `linters rules`", name, rule)
			}
		}
		if lang.commands, err = stringList(yamlConfig, "commands"); err != nil {
			return nil, fmt.Errorf("lints.%s.%w", name, err)
		}

		// if key version exists
		lang.version = "latest"
		switch version := yamlConfig["version"].(type) {
		case nil:
			// PHP images have no "latest" tag (php-cs-fixer:3-phplatest does not exist)
			if name == "php" {
				for _, rule := range lang.rules {
					if phpVersionRules[rule] {
						return nil, fmt.Errorf("lints.php.version: missing, required by %s: set the project PHP version, e.g. \"8.4\"", rule)
					}
				}
			}
		case string:
			lang.version = version
		case int:
			lang.version = strconv.Itoa(version)
		default:
			// a YAML float would lose its trailing zeros: 8.10 would become 8.1
			return nil, fmt.Errorf("lints.%s.version: %v is not a string, quote it, e.g. \"8.4\"", name, version)
		}
		if name == "javascript" && lang.version == "latest" {
			lang.version = "22"
		}

		languages = append(languages, lang)
	}

	return languages, nil
}

// stringList returns the list of non-empty strings under key, or nil when key is absent.
func stringList(yamlConfig map[interface{}]interface{}, key string) ([]string, error) {
	value, ok := yamlConfig[key]
	if !ok {
		return nil, nil
	}
	items, ok := value.([]interface{})
	if !ok {
		return nil, fmt.Errorf("%s: not a list", key)
	}
	list := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok || s == "" {
			return nil, fmt.Errorf("%s: %v is not a non-empty string", key, item)
		}
		list = append(list, s)
	}
	return list, nil
}

// sortedKeys returns the keys of a YAML map as strings, sorted so that errors are reproducible.
func sortedKeys(m map[interface{}]interface{}) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, fmt.Sprint(key))
	}
	sort.Strings(keys)
	return keys
}

func isRule(slug string) bool {
	for _, rule := range rules.Rules() {
		if rule.Slug() == slug {
			return true
		}
	}
	return false
}
