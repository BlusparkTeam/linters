package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDownloadURL runs download.sh with a fake uname and curl: each supported system downloads its
// asset of the release (the names of the v0.1.0 assets, from .goreleaser.yaml's name_template).
func TestDownloadURL(t *testing.T) {
	script, err := filepath.Abs("download.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ os, arch, asset string }{
		{"Linux", "x86_64", "linters_Linux_x86_64"},
		{"Linux", "i686", "linters_Linux_i386"},
		{"Linux", "aarch64", "linters_Linux_arm64"},
		{"Darwin", "x86_64", "linters_Darwin_x86_64"},
		{"Darwin", "arm64", "linters_Darwin_arm64"},
		{"MINGW64_NT-10.0-19045", "x86_64", "linters_Windows_x86_64.exe"},
		{"MINGW32_NT-10.0-19045", "i686", "linters_Windows_i386.exe"},
		{"MSYS_NT-10.0-19045", "x86_64", "linters_Windows_x86_64.exe"},
		{"CYGWIN_NT-10.0-19045", "x86_64", "linters_Windows_x86_64.exe"},
		{"MINGW64_NT-10.0-26100", "aarch64", "linters_Windows_arm64.exe"},
		{"Linux", "riscv64", ""},
		{"MINGW64_NT-10.0-19045", "riscv64", ""},
		{"SunOS", "x86_64", ""},
	} {
		bin, dir := t.TempDir(), t.TempDir()
		fakes := map[string]string{
			"uname": "case $1 in -s) echo '" + tc.os + "';; -m) echo '" + tc.arch + "';; esac",
			// the API call prints the tag; the download records its URL
			"curl": `case "$*" in *api.github.com*) echo '"tag_name": "v0.1.0",';; *) echo "${@: -1}" > url;; esac`,
		}
		for name, body := range fakes {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/bash\n"+body+"\n"), 0755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("bash", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		output, err := cmd.CombinedOutput()
		url, _ := os.ReadFile(filepath.Join(dir, "url"))

		if tc.asset == "" {
			if err == nil || len(url) > 0 {
				t.Errorf("%s %s: downloaded %q, want an unsupported system: %s", tc.os, tc.arch, url, output)
			}
			continue
		}
		want := "https://github.com/BlusparkTeam/linters/releases/download/v0.1.0/" + tc.asset
		if err != nil || strings.TrimSpace(string(url)) != want {
			t.Errorf("%s %s: downloaded %q (err %v), want %s: %s", tc.os, tc.arch, url, err, want, output)
		}
	}
}
