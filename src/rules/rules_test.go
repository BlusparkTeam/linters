package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Consoneo/linters/src/config"
)

// fakeDocker puts on the PATH a docker that runs the given shell script body.
func fakeDocker(t *testing.T, body string) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// writeFiles creates the given files, with their folders, under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGrepRulesReportMatches(t *testing.T) {
	for _, tc := range []struct {
		rule    Rule
		content string
	}{
		{&NoDump{}, "<?php dump($a);\n"},
		{&NoExit{}, "<?php exit;\n"},
	} {
		// a space in the path must not split it
		dir := filepath.Join(t.TempDir(), "my project")
		writeFiles(t, dir, map[string]string{
			"clean.php":                "<?php echo 1;\n",
			"vendor/lib/a.php":         tc.content,
			"front/node_modules/b.php": tc.content,
		})
		c := config.Config{Path: dir}

		if _, err := tc.rule.Execute(c); err != nil {
			t.Fatalf("%s on a clean folder: %v", tc.rule.Slug(), err)
		}

		writeFiles(t, dir, map[string]string{"bad.php": tc.content})
		_, err := tc.rule.Execute(c)
		if err == nil || err.Error() != "found in: "+filepath.Join(dir, "bad.php")+":1" {
			t.Fatalf("%s: err = %v, want an error naming bad.php only", tc.rule.Slug(), err)
		}
	}
}

// no-dump and no-exit report calls of the PHP functions only, not methods, declarations or comments.
func TestGrepRulesPatterns(t *testing.T) {
	for _, tc := range []struct {
		rule    Rule
		matches []string
		ignores []string
	}{
		{&NoDump{}, []string{
			"dump($a);", "var_dump($a);", "dd($a);", "DD($a);", "Var_Dump ($a);", "\\dump($a);", "if ($x) { dump($a); }",
			"xdebug_var_dump($a);", "debug_zval_dump($a);", "bdump($a);", "VarDumper::dump($a);", "\\Tracy\\Debugger::dump($a);",
			"/** @var Foo $x */ $x = dd($y);", "/* debug */ dump($a);", "/*\n*/ dump($a);", "$x = 2\n    * dump($b);",
			"#[Attr] function f() { dd($a); }", "$s = 'http://x'; dump($a);", "$s = \"it's\"; dump($a);",
			"$s = <<<EOT\ndon't\nEOT;\ndump($a);", "?><p>don't</p><?php dump($a);",
			"\\Tracy\\Debugger::barDump($a);", "\\Tracy\\Dumper::dump($a);", "Kint::dump($a);", "Debug::dump($a);",
			"dd ($a);", "dd\n($a);", "dd/* x */($a);", "dd // x\n($a);", "dd # x\n($a);", "dd\r\n($a);",
			"#[Attr] dump($a);", "#[A([1, 2])] function f() { dump($a); }",
			"#[A(static function () { dump($a); })] function f() {}",
			"VarDumper :: dump($a);", "barDump($a);", "$s = <<<ÉOT\ndon't\nÉOT;\ndump($a);",
		}, []string{
			"Yaml::dump($a);", "$dumper->dump($a);", "$dumper?->dump($a);", "$this-> dump($a);", "$dump($a);",
			"public function dump($a) {}", "function &dd() {}", "my_dump($a);", "Foo\\dump($a);", "$add($a);",
			"// dump($a);", "# dd($a);", "/* var_dump($a); */", "/*\n  dump($a);\n*/",
			"new Dump($a);", "$résuméDump($a);", "$x->barDump($a);",
			"#[Dump(1)] class A {}", "#[A, Dump(1)] function f() {}", "#[A([1, ']'], new Dump(2))]\nfunction f() {}", "#[Dump(static function () {})] class A {}",
			"function /* " + strings.Repeat("-", 70) + " */ dump($a) {}", "$this-> /* " + strings.Repeat("-", 70) + " */ dump($a);", "echo \"dump($a)\";", "$s = <<<'EOT'\ndump($a);\nEOT;", "?><p>dump($a);</p>",
		}},
		{&NoExit{}, []string{
			"exit;", "exit(1);", "exit (0);", "die;", "die('x');", "Die();", "$ok or die;", "if ($x) { exit; }",
			"exit ?>", "if (!$ok) die ?>", "$v = match($y) { default => exit, };", "$x ? exit : 1;", "f($a ?: die);", "[exit]", "#[Attr] function f() { exit; }", "/*\n*/ exit;",
			"f($x ? exit : 1);", "f($x ?: exit);", "f(a: exit);", "#[A(static function () { exit; })] class A {}",
		}, []string{
			"$this->exit();", "Foo::die();", "public function exit() {}", "$exit = 1;", "return self::EXIT;",
			"$this->addOption('exit');", "echo 'exit';", "// exit;", "# die();", "/* exit; */",
			"enum A { case Die; }", "$exit_code = 1;", "exit_now();", "echo 'exit;';", "$s = <<<EOT\nexit;\nEOT;",
			"const EXIT = 1;", "const int DIE = 1;", "const ?int EXIT = 1;", "const int|string EXIT = 1;",
			"const int | string DIE = 1;", "const (A&B)|null EXIT = null;", "const \\Foo\\Bar EXIT = null;",
			"foo(exit: true);", "foo($a, die : 1);", "#[Exit(die: true)] class A {}",
		}},
	} {
		for _, line := range tc.matches {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a.php": "<?php\n" + line + "\n"})
			if _, err := tc.rule.Execute(config.Config{Path: dir}); err == nil {
				t.Errorf("%s: %q not reported", tc.rule.Slug(), line)
			}
		}
		for _, line := range tc.ignores {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"a.php": "<?php\n" + line + "\n"})
			if _, err := tc.rule.Execute(config.Config{Path: dir}); err != nil {
				t.Errorf("%s: %q reported: %v", tc.rule.Slug(), line, err)
			}
		}
	}
}

// no-dump and no-exit report each call with its file and line.
func TestGrepRulesReportLines(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.php": "<?php\n// dump($a);\n$s = <<<EOT\nexit;\nEOT;\ndump($a); dd($b);\n\n  exit;\n"})
	a := filepath.Join(dir, "a.php")
	for _, tc := range []struct {
		rule DetailedRule
		want []LintResult
	}{
		{&NoDump{}, []LintResult{
			{Rule: "no-dump", File: a, Line: 6, Message: "dump call", Severity: "error"},
			{Rule: "no-dump", File: a, Line: 6, Message: "dd call", Severity: "error"},
		}},
		{&NoExit{}, []LintResult{{Rule: "no-exit", File: a, Line: 8, Message: "exit call", Severity: "error"}}},
	} {
		results, err := tc.rule.ExecuteDetailed(config.Config{Path: dir})
		if err == nil || fmt.Sprint(results) != fmt.Sprint(tc.want) {
			t.Errorf("%s: results = %v, err = %v, want %v", tc.rule.Slug(), results, err, tc.want)
		}
	}
	if _, err := (&NoDump{}).Execute(config.Config{Path: dir}); err == nil || err.Error() != "found in: "+a+":6, "+a+":6" {
		t.Errorf("no-dump: err = %v, want both lines", err)
	}
}

// no-dump reads only the files with a line where a call may start, not every file holding `dd`.
func TestNoDumpSkipsFilesWithoutCalls(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.php": "<?php\nf($address);\n"})
	if _, err := FindPhpCalls(dir, "no-dump", regexp.MustCompile(`f\(`), dumpLines...); err != nil {
		t.Errorf("a.php read: %v", err)
	}
}

// When grep cannot read a file and no listed file holds a call, the error is grep's own: the files
// it listed only hold a word, not a call.
func TestGrepRulesReportGrepFailureWithoutCalls(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"b.php": "<?php $x->add($a);\n", "locked.php": "<?php\n"})
	if err := os.Chmod(filepath.Join(dir, "locked.php"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "locked.php"), 0644) })
	if _, err := os.ReadFile(filepath.Join(dir, "locked.php")); err == nil {
		t.Skip("running as root: locked.php stays readable")
	}

	_, err := (&NoDump{}).Execute(config.Config{Path: dir})
	if err == nil || !strings.Contains(err.Error(), "Permission denied") || strings.Contains(err.Error(), "b.php") {
		t.Fatalf("err = %v, want grep's error only", err)
	}
}

// A file grep listed but that cannot be read is an error.
func TestGrepRulesReportReadFailure(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "grep"), []byte("#!/bin/sh\necho /does/not/exist.php\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, err := (&NoDump{}).Execute(config.Config{Path: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "/does/not/exist.php") {
		t.Fatalf("err = %v, want the read error", err)
	}
}

// A long line of method calls is scanned in linear time.
func TestGrepRulesScanLongLines(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.php": "<?php " + strings.Repeat("$d->dump($x); ", 20000) + "\n"})
	start := time.Now()
	if _, err := (&NoDump{}).Execute(config.Config{Path: dir}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("scan took %s", elapsed)
	}
}

// Symbolic links are followed, as grep -R does: a src folder linked or holding linked folders.
func TestGrepRulesFollowSymlinks(t *testing.T) {
	real := t.TempDir()
	writeFiles(t, real, map[string]string{"a.php": "<?php dump($a);\n"})
	root := t.TempDir()
	if err := os.Symlink(real, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, "linked"), root} {
		if _, err := (&NoDump{}).Execute(config.Config{Path: path}); err == nil || !strings.Contains(err.Error(), "a.php") {
			t.Errorf("%s: err = %v, want a.php reported", path, err)
		}
	}
}

// Only .php files are searched.
func TestGrepRulesSkipOtherFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.txt": "<?php dump($a);\n", "b.php.dist": "<?php exit;\n"})
	for _, rule := range []Rule{&NoDump{}, &NoExit{}} {
		if _, err := rule.Execute(config.Config{Path: dir}); err != nil {
			t.Errorf("%s: %v", rule.Slug(), err)
		}
	}
}

// grep exits 2 when it cannot read a file: the files it found are still reported.
func TestGrepRulesReportMatchesDespiteUnreadableFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"bad.php": "<?php dump($a);\n", "locked.php": "<?php\n"})
	if err := os.Chmod(filepath.Join(dir, "locked.php"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "locked.php"), 0644) })
	if _, err := os.ReadFile(filepath.Join(dir, "locked.php")); err == nil {
		t.Skip("running as root: locked.php stays readable")
	}

	_, err := (&NoDump{}).Execute(config.Config{Path: dir})
	if err == nil || err.Error() != "found in: "+filepath.Join(dir, "bad.php")+":1" {
		t.Fatalf("err = %v, want an error naming bad.php", err)
	}
}

func TestGrepRulesReportGrepFailure(t *testing.T) {
	_, err := (&NoDump{}).Execute(config.Config{Path: "/does/not/exist"})
	if err == nil || !strings.Contains(err.Error(), "No such file or directory") {
		t.Fatalf("err = %v, want grep's error for a missing folder", err)
	}
}

// The fake docker runs the container script in the mounted folder, with a fake php -l that prints a
// Deprecated notice for valid files and fails on files containing SYNTAX.
func TestNoSyntaxError(t *testing.T) {
	fakeDocker(t, `for arg; do case "$arg" in *:/data) mount="${arg%:/data}" ;; esac; script="$arg"; done
cd "$mount" && sh -c "$(echo "$script" | sed 's#/data#.#')"`)
	bin := t.TempDir()
	php := `#!/bin/sh
echo "Deprecated: some notice in $2"
if grep -q SYNTAX "$2"; then echo "PHP Parse error: syntax error in $2 on line 2"; echo "Errors parsing $2"; exit 255; fi
echo "No syntax errors detected in $2"
`
	if err := os.WriteFile(filepath.Join(bin, "php"), []byte(php), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	// a space in the path must not split it
	project := filepath.Join(t.TempDir(), "my project")
	if err := os.Mkdir(project, 0755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, project, map[string]string{
		"ok.php":             "<?php echo 1;\n",
		"vendor/lib/a.php":   "<?php SYNTAX\n",
		"node_modules/b.php": "<?php SYNTAX\n",
	})
	c := config.Config{Path: project, Version: "8.3"}

	if _, err := (&NoSyntaxError{}).Execute(c); err != nil {
		t.Fatalf("valid code: err = %v, want nil", err)
	}

	writeFiles(t, project, map[string]string{"bad.php": "<?php SYNTAX\n"})
	_, err := (&NoSyntaxError{}).Execute(c)
	if err == nil || !strings.Contains(err.Error(), "syntax error in ./bad.php on line 2") || strings.Contains(err.Error(), "ok.php") || strings.Contains(err.Error(), "a.php") || strings.Contains(err.Error(), "b.php") {
		t.Fatalf("err = %v, want the bad.php parse error only", err)
	}
}

func TestNoSyntaxErrorReportsDockerFailure(t *testing.T) {
	fakeDocker(t, `echo "manifest unknown" >&2; exit 125`)

	_, err := (&NoSyntaxError{}).Execute(config.Config{Path: "/project", Version: "8.3"})
	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatalf("err = %v, want the docker error", err)
	}
}

const fixerDiff = `{"files":[{"name":"/app/Foo.php","diff":"@@ -3,1 +3,1 @@\n-bad\n+good\n"}]}`

func TestFixerDryRun(t *testing.T) {
	for _, tc := range []struct {
		name       string
		docker     string
		violations int // results located in a file
		failure    string
	}{
		{"clean", `echo '{"files":[]}'`, 0, ""},
		{"violations", `printf '%s' '` + fixerDiff + `'; exit 8`, 1, ""},
		{"unparsable files", `echo '{"files":[]}'; yes banner | head -100 >&2; echo "Files that were not fixed due to errors" >&2; exit 4`, 0, "Files that were not fixed"},
		{"violations and unparsable files", `printf '%s' '` + fixerDiff + `'; echo "Files that were not fixed due to errors" >&2; exit 12`, 1, "Files that were not fixed"},
		{"docker failure", `echo "pull access denied" >&2; exit 125`, 0, "pull access denied"},
		// the files php-cs-fixer lists are reported on one line, without its banner
		{"listed unparsable files", `echo '{"files":[]}'; yes banner | head -100 >&2; printf 'Files that were not fixed due to errors reported during linting before fixing:\n   1) /app/broken.php\n   2) /app/sub/new.php\n' >&2; exit 4`, 0, "not parsable, not checked: /project/broken.php, /project/sub/new.php"},
		{"violation and listed unparsable files", `printf '%s' '` + fixerDiff + `'; printf 'banner\nFiles that were not fixed due to errors reported during linting before fixing:\n   1) /app/a.php\n   2) /app/b.php\n' >&2; exit 12`, 1, "not parsable, not checked: /project/a.php, /project/b.php"},
		{"many listed unparsable files", `echo '{"files":[]}'; echo 'Files that were not fixed due to errors reported during linting before fixing:' >&2; for i in $(seq 1 12); do echo "   $i) /app/$i.php" >&2; done; exit 4`, 0, "/project/10.php, and 2 more"},
		// another error: the raw output, which lists the files, is reported, not the files twice
		{"error and listed unparsable files", `echo '{"files":[]}'; printf 'Files that were not fixed due to errors reported during linting before fixing:\n   1) /app/broken.php\n' >&2; exit 68`, 0, "1) /app/broken.php"},
		{"violations and listed unparsable files", `printf '%s' '` + fixerDiff + `'; printf 'banner\nFiles that were not fixed due to errors reported during linting before fixing:\n   1) /app/broken.php\n' >&2; exit 12`, 1, "not parsable, not checked: /project/broken.php"},
	} {
		fakeDocker(t, tc.docker)
		for _, rule := range []DetailedRule{&Psr1{}, &Psr2{}, &Psr12{}} {
			results, err := rule.ExecuteDetailed(config.Config{Path: "/project", Version: "8.3"})

			violations, failures := 0, 0
			for _, r := range results {
				if r.Line > 0 {
					violations++
				} else if strings.Contains(r.Message, tc.failure) {
					failures++
				}
			}
			wantFailures := 0
			if tc.failure != "" {
				wantFailures = 1
			}
			if violations != tc.violations || failures != wantFailures || len(results) != violations+failures {
				t.Errorf("%s / %s: results = %+v, want %d violation(s) and %d failure with %q", tc.name, rule.Slug(), results, tc.violations, wantFailures, tc.failure)
			}
			for _, r := range results {
				if tc.name == "unparsable files" && (!strings.Contains(r.Message, truncatedHint+"docker run ") || !strings.Contains(r.Message, "(exit status 4): ...\nbanner\n")) {
					t.Errorf("%s / %s: %q does not keep the end of the output only, with how to see it all", tc.name, rule.Slug(), r.Message)
				}
				if strings.Contains(tc.failure, "not parsable") && strings.Contains(r.Message, "banner") {
					t.Errorf("%s / %s: %q repeats the banner", tc.name, rule.Slug(), r.Message)
				}
			}
			if (err != nil) != (len(results) > 0) {
				t.Errorf("%s / %s: err = %v with %d result(s)", tc.name, rule.Slug(), err, len(results))
			}
		}
	}
}

func TestFixerDryRunKeepsSrcFolder(t *testing.T) {
	fakeDocker(t, `printf '%s' '`+fixerDiff+`'; exit 8`)

	for _, path := range []string{"/project/front-a", "/project/front-b"} {
		results, _ := (&Psr12{}).ExecuteDetailed(config.Config{Path: path, Version: "8.3"})
		if len(results) != 1 || results[0].File != path+"/Foo.php" {
			t.Errorf("results = %+v, want %s/Foo.php", results, path)
		}
	}
}

func TestFixReportsStderr(t *testing.T) {
	fakeDocker(t, `echo "Cannot write to /code/Foo.php" >&2; exit 1`)
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "node_modules", "oxlint"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "node_modules", "oxlint", "package.json"), []byte(`{"version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}

	for _, rule := range []Rule{&Psr1{}, &Psr2{}, &Psr12{}, &PhpCS{}, &Symfony{}, &OxLint{}} {
		_, err := rule.Fix(config.Config{Path: project, Version: "8.3"})
		if err == nil || !strings.Contains(err.Error(), "Cannot write to ") || !strings.Contains(err.Error(), "/Foo.php") {
			t.Errorf("%s: err = %v, want the fixer stderr", rule.Slug(), err)
		}
	}
}

// fakeAstMetricsRelease serves the given binary as the ast-metrics release, with the given sha256
// (the binary's own when empty), and uses an empty cache folder. It returns the download counter.
func fakeAstMetricsRelease(t *testing.T, binary, checksum string) *atomic.Int32 {
	downloads := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+astMetricsAsset() {
			http.NotFound(w, r)
			return
		}
		downloads.Add(1)
		time.Sleep(100 * time.Millisecond)
		io.WriteString(w, binary)
	}))
	t.Cleanup(server.Close)

	if checksum == "" {
		sum := sha256.Sum256([]byte(binary))
		checksum = hex.EncodeToString(sum[:])
	}
	url, checksums := astMetricsURL, astMetricsChecksums
	astMetricsURL, astMetricsChecksums = server.URL+"/", map[string]string{astMetricsAsset(): checksum}
	t.Cleanup(func() { astMetricsURL, astMetricsChecksums = url, checksums })
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	return downloads
}

// Several src folders: ast-metrics is downloaded once and each folder gets its own report.
func TestAstMetricsSeveralSrcFolders(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls.log")
	downloads := fakeAstMetricsRelease(t, "#!/bin/sh\necho \"$*\" >> \""+calls+"\"\n", "")
	project := t.TempDir()
	chdir(t, project)

	var wg sync.WaitGroup
	for _, src := range []string{"front-a", "front b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := (&AstMetrics{}).Execute(config.Config{Path: filepath.Join(project, src)}); err != nil {
				t.Errorf("%s: %v", src, err)
			}
		}()
	}
	wg.Wait()

	if downloads.Load() != 1 {
		t.Errorf("downloaded %d time(s), want 1", downloads.Load())
	}
	log, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--report-html=build/linters/astmetrics/front-a " + project + "/front-a\n",
		"--report-html=build/linters/astmetrics/front b " + project + "/front b\n",
	} {
		if strings.Count(string(log), want) != 1 {
			t.Errorf("want %q once in calls:\n%s", want, log)
		}
	}
}

// A binary whose sha256 is not the release's is neither run nor kept.
func TestAstMetricsRejectsUnverifiedBinary(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	downloads := fakeAstMetricsRelease(t, "#!/bin/sh\ntouch \""+ran+"\"\n", strings.Repeat("0", 64))

	for i := 0; i < 2; i++ {
		_, err := (&AstMetrics{}).Execute(config.Config{Path: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("err = %v, want a checksum error", err)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the unverified binary ran")
	}
	if downloads.Load() != 2 {
		t.Fatalf("downloaded %d time(s), want 2: a rejected binary must not be cached", downloads.Load())
	}
}

// A cached binary that is not the release's any more is downloaded again before it runs.
func TestAstMetricsReplacesCorruptedCache(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls.log")
	downloads := fakeAstMetricsRelease(t, "#!/bin/sh\necho ran >> \""+calls+"\"\n", "")
	c := config.Config{Path: t.TempDir()}
	if _, err := (&AstMetrics{}).Execute(c); err != nil {
		t.Fatal(err)
	}
	binaryPath, err := downloadAstMetrics()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binaryPath, []byte("#!/bin/sh\necho corrupted >> \""+calls+"\"\n"), 0755); err != nil {
		t.Fatal(err)
	}

	if _, err := (&AstMetrics{}).Execute(c); err != nil {
		t.Fatal(err)
	}
	if log, _ := os.ReadFile(calls); string(log) != "ran\nran\n" || downloads.Load() != 2 {
		t.Fatalf("calls = %q after %d download(s), want the release binary run twice, downloaded twice", log, downloads.Load())
	}
}

func TestAstMetricsReportsDownloadFailure(t *testing.T) {
	fakeAstMetricsRelease(t, "", "")
	astMetricsURL += "missing/"

	if _, err := (&AstMetrics{}).Execute(config.Config{Path: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want the HTTP 404", err)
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

func TestAstMetricsReport(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		wd:                                       "build/linters/astmetrics/_root",
		filepath.Join(wd, "front"):               "build/linters/astmetrics/front",
		filepath.Join(wd, "data"):                "build/linters/astmetrics/data",
		filepath.Join(wd, "front", "data"):       "build/linters/astmetrics/front_data",
		filepath.Join(wd, ".."):                  "build/linters/astmetrics/_outside/up",
		filepath.Join(wd, "..", ".."):            "build/linters/astmetrics/_outside/up_up",
		filepath.Join(wd, "..", "shared", "lib"): "build/linters/astmetrics/_outside/up_shared_lib",
	} {
		if got := astMetricsReport(path); got != want {
			t.Errorf("astMetricsReport(%q) = %q, want %q", path, got, want)
		}
	}
}

// A rule checks with the rule set it fixes with: code that passes lint is left alone by fix.
func TestFixerRulesCheckAndFixWithTheSameRuleSet(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls.log")
	fakeDocker(t, `for arg; do case "$arg" in --rules=*) echo "$arg" >> "`+calls+`" ;; esac; done`)

	for _, rule := range []Rule{&Psr1{}, &Psr2{}, &Psr12{}, &PhpCS{}, &Symfony{}} {
		os.Remove(calls)
		c := config.Config{Path: t.TempDir(), Version: "8.3"}
		rule.Execute(c)
		rule.Fix(c)

		log, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(log)), "\n")
		if len(lines) != 2 || lines[0] != lines[1] {
			t.Errorf("%s: rule sets = %q, want the same for check and fix", rule.Slug(), lines)
		}
	}
}

// A space in the src path must not split the docker mount.
func TestDockerRulesMountPathsWithSpaces(t *testing.T) {
	mounts := filepath.Join(t.TempDir(), "mounts.log")
	fakeDocker(t, `while [ $# -gt 0 ]; do [ "$1" = -v ] && echo "$2" >> "`+mounts+`"; shift; done`)
	path := filepath.Join(t.TempDir(), "my project")

	run := map[string]func(config.Config) (string, error){
		"psr1 fix": (&Psr1{}).Fix, "psr2 fix": (&Psr2{}).Fix, "psr12 fix": (&Psr12{}).Fix,
		"phpcs": (&PhpCS{}).Execute, "phpcs fix": (&PhpCS{}).Fix,
		"symfony": (&Symfony{}).Execute, "symfony fix": (&Symfony{}).Fix,
		"phpstan": (&PhpStan{}).Execute, "eslint": (&EsLint{}).Execute,
	}
	for name, execute := range run {
		os.Remove(mounts)
		execute(config.Config{Path: path, Version: "8.3"})

		log, _ := os.ReadFile(mounts)
		if mount := strings.TrimSpace(string(log)); !strings.HasPrefix(mount, path+":/") {
			t.Errorf("%s: mount = %q, want %s mounted", name, mount, path)
		}
	}
}

// FIXER_VERSION replaces the php-cs-fixer image tag, for lint as for fix.
func TestFixerVersionOverride(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls.log")
	fakeDocker(t, `echo "$*" >> "`+calls+`"`)
	c := config.Config{Path: t.TempDir(), Version: "8.3"}

	for _, run := range []func(config.Config) (string, error){(&PhpCS{}).Execute, (&Psr12{}).Execute, (&Psr12{}).Fix} {
		os.Remove(calls)
		t.Setenv("FIXER_VERSION", "")
		run(c)
		t.Setenv("FIXER_VERSION", "3.64-php8.3")
		run(c)

		log, _ := os.ReadFile(calls)
		if lines := strings.Split(strings.TrimSpace(string(log)), "\n"); len(lines) != 2 ||
			!strings.Contains(lines[0], "php-cs-fixer:3-php8.3 ") || !strings.Contains(lines[1], "php-cs-fixer:3.64-php8.3 ") {
			t.Errorf("docker calls = %q, want the default tag then FIXER_VERSION", lines)
		}
	}
}

// Tools that print their diagnostics on stdout: a failure still says why, even when docker first
// pulls the image (its progress, on stderr, is silenced by --quiet).
func TestFailuresReportStdout(t *testing.T) {
	fakeDocker(t, `quiet=; for arg; do [ "$arg" = --quiet ] && quiet=1; done
[ -n "$quiet" ] || yes "abc123: Pulling fs layer" | head -100 >&2
echo "Foo.php:3 Undefined variable"; exit 1`)
	project := t.TempDir()
	writeFiles(t, project, map[string]string{"node_modules/oxlint/package.json": `{"version":"1.0.0"}`})
	c := config.Config{Path: project, Version: "8.3"}

	run := map[string]func() (string, error){
		"custom command":  (&CustomCommand{Command: `echo "Foo.php:3 Undefined variable"; exit 1`}).Execute,
		"phpstan":         func() (string, error) { return (&PhpStan{}).Execute(c) },
		"eslint":          func() (string, error) { return (&EsLint{}).Execute(c) },
		"phpcs fix":       func() (string, error) { return (&PhpCS{}).Fix(c) },
		"oxlint fix":      func() (string, error) { return (&OxLint{}).Fix(c) },
		"no-syntax-error": func() (string, error) { return (&NoSyntaxError{}).Execute(c) },
		"oxlint lint": func() (string, error) {
			results, err := (&OxLint{}).ExecuteDetailed(c)
			if len(results) == 1 {
				err = errors.New(results[0].Message)
			}
			return "", err
		},
	}
	for name, execute := range run {
		if _, err := execute(); err == nil || !strings.Contains(err.Error(), "Foo.php:3 Undefined variable") {
			t.Errorf("%s: err = %v, want the stdout diagnostic", name, err)
		}
	}
}

// A failure keeps the head and the tail of a long output, whole lines only, not all of it.
func TestFailuresTruncateOutput(t *testing.T) {
	long := `echo first-line; yes é | head -2000; echo "Fatal: the real error"; exit 1`
	fakeDocker(t, long)
	project := t.TempDir()
	writeFiles(t, project, map[string]string{"node_modules/oxlint/package.json": `{"version":"1.0.0"}`})
	c := config.Config{Path: project, Version: "8.3"}

	run := map[string]func() (string, error){
		"custom command": (&CustomCommand{Command: long}).Execute,
		"phpstan":        func() (string, error) { return (&PhpStan{}).Execute(c) },
		"oxlint fix":     func() (string, error) { return (&OxLint{}).Fix(c) },
		"oxlint lint": func() (string, error) {
			results, err := (&OxLint{}).ExecuteDetailed(c)
			if len(results) == 1 {
				err = errors.New(results[0].Message)
			}
			return "", err
		},
	}
	for name, execute := range run {
		_, err := execute()
		output, _, _ := strings.Cut(fmt.Sprint(err), truncatedHint)
		_, kept, _ := strings.Cut(output, "first-line\n")
		if err == nil || !strings.HasSuffix(output, "Fatal: the real error") || !strings.Contains(kept, "\n...\n") ||
			len(output) > 600 || !utf8.ValidString(output) {
			t.Errorf("%s: err = %q (%d bytes), want the head and the tail of the output", name, err, len(output))
		}
		// no line is cut
		for _, line := range strings.Split(kept, "\n") {
			if line != "é" && line != "..." && line != "Fatal: the real error" {
				t.Errorf("%s: line %q cut", name, line)
				break
			}
		}
	}
}

const truncatedHint = "\n(output truncated, run: "

// A cut that falls on a line end keeps that whole line.
func TestShortOutputKeepsLinesCutAtTheirEnd(t *testing.T) {
	head := "x\n" + strings.Repeat("a", maxOutput/2-2)
	tail := strings.Repeat("a", maxOutput/2-2) + "\ny"
	output := head + "\n" + strings.Repeat("b\n", maxOutput) + tail
	if got, want := shortOutput(output), head+"\n...\n"+tail; got != want {
		t.Errorf("shortOutput = %q, want %q", got, want)
	}
}

// eslint and phpstan print their violations on stdout: a truncated list says how to see it all.
func TestTruncatedFailuresSayHowToSeeAll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "my project")
	c := config.Config{Path: path, Version: "8.3"}
	long := `yes "Foo.php:3 Undefined variable" | head -100; exit 1`

	for _, tc := range []struct {
		name    string
		execute func() (string, error)
		command string
	}{
		{"custom command", (&CustomCommand{Command: long}).Execute, long},
		// pasted in a shell, the path with a space stays one argument
		{"phpstan", func() (string, error) { return (&PhpStan{}).Execute(c) }, "docker run --rm --quiet -v '" + path + ":/app' ghcr.io/phpstan/phpstan analyse ."},
		{"eslint", func() (string, error) { return (&EsLint{}).Execute(c) }, "docker run --rm --quiet --workdir=/data -v '" + path + ":/data' node:8.3-alpine node_modules/.bin/eslint /data"},
	} {
		fakeDocker(t, long)
		_, err := tc.execute()
		if want := truncatedHint + tc.command + ")"; err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to end with %q", tc.name, err, want)
		}

		fakeDocker(t, `echo "Foo.php:3 Undefined variable"; exit 1`)
		short := strings.Replace(long, "head -100", "head -1", 1)
		if tc.name == "custom command" {
			_, err = (&CustomCommand{Command: short}).Execute()
		} else {
			_, err = tc.execute()
		}
		if err == nil || strings.Contains(err.Error(), "truncated") {
			t.Errorf("%s: err = %v, want the whole output, without hint", tc.name, err)
		}
	}
}

// oxlint prints paths relative to /data, the mounted src folder: results are located in it.
func TestOxLintKeepsSrcFolder(t *testing.T) {
	fakeDocker(t, `echo "app/a.js:3:5: no-debugger [Error/eslint(no-debugger)]"; echo "/data/b.js:1:1: no-var [Error/eslint(no-var)]"; exit 1`)
	project := t.TempDir()
	writeFiles(t, project, map[string]string{"node_modules/oxlint/package.json": `{"version":"1.0.0"}`})

	results, _ := (&OxLint{}).ExecuteDetailed(config.Config{Path: project, Version: "22"})
	if len(results) != 2 || results[0].File != filepath.Join(project, "app/a.js") || results[1].File != filepath.Join(project, "b.js") ||
		results[0].Line != 3 || results[0].Column != 5 {
		t.Fatalf("results = %+v, want app/a.js:3:5 and b.js in %s", results, project)
	}
}

func TestShellCommand(t *testing.T) {
	got := shellCommand([]string{"docker", "-v", "/a b:/data", "it's", "", "--rules=@PSR12"})
	if want := `docker -v '/a b:/data' 'it'\''s' '' --rules=@PSR12`; got != want {
		t.Fatalf("shellCommand = %s, want %s", got, want)
	}
}

// php-cs-fixer writes its cache in its working folder, the mounted src folder, as root on Linux:
// lint and fix run without it.
func TestFixerRulesWriteNoCache(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls.log")
	fakeDocker(t, `echo "$*" >> "`+calls+`"`)
	c := config.Config{Path: t.TempDir(), Version: "8.3"}

	for _, rule := range []Rule{&Psr1{}, &Psr2{}, &Psr12{}, &PhpCS{}, &Symfony{}} {
		os.Remove(calls)
		rule.Execute(c)
		rule.Fix(c)

		log, _ := os.ReadFile(calls)
		for _, call := range strings.Split(strings.TrimSpace(string(log)), "\n") {
			if !strings.Contains(call, " --using-cache=no") {
				t.Errorf("%s: docker %s, want --using-cache=no", rule.Slug(), call)
			}
		}
	}
}

// Without --dry-run, php-cs-fixer exits 0 when it skips files it cannot parse: fix still fails,
// naming them by their path in the src folder.
func TestFixReportsFilesNotFixed(t *testing.T) {
	fakeDocker(t, `echo "Fixed 1 of 2 files"; printf '\nFiles that were not fixed due to errors reported during linting before fixing:\n   1) /code/Broken.php\n' >&2`)
	c := config.Config{Path: t.TempDir(), Version: "8.3"}

	for _, rule := range []Rule{&Psr1{}, &Psr2{}, &Psr12{}, &PhpCS{}, &Symfony{}} {
		_, err := rule.Fix(c)
		if err == nil || !strings.Contains(err.Error(), "1) "+filepath.Join(c.Path, "Broken.php")) {
			t.Errorf("%s: err = %v, want an error naming Broken.php", rule.Slug(), err)
		}
	}
}

// Only container paths are mapped to the src folder, not a host path holding /code/.
func TestFixKeepsHostPaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code", "app")
	fakeDocker(t, `echo "Mounts denied: The path `+path+` is not shared" >&2; exit 125`)

	_, err := (&Psr12{}).Fix(config.Config{Path: path, Version: "8.3"})
	if err == nil || !strings.Contains(err.Error(), "The path "+path+" is not shared") {
		t.Fatalf("err = %v, want the host path unchanged", err)
	}
}
