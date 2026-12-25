package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// release.sh logs in to production and publishes, so it must stop before
// running anything when it's misconfigured, or when no person is there to
// run it. The tools it calls are replaced with ones that leave a mark.
func TestReleaseScriptStopsBeforeDoingAnything(t *testing.T) {
	image := filepath.Join(t.TempDir(), "test.png")
	if err := os.WriteFile(image, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	ready := []string{"VERSION=9.9.9", "IMAGE=" + image}

	const origin = "https://github.com/rorJeremy/promise-calendar-cli.git"
	script, err := filepath.Abs("release.sh")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		env    []string
		origin string // the address to fetch from, and after a space the one to push to if it's another
		want   string
	}{
		{"no version", []string{"IMAGE=" + image}, origin, "VERSION: set it to the new version"},
		{"no image", []string{"VERSION=9.9.9"}, origin, "IMAGE: set it to a real image"},
		{"a version with a v", []string{"VERSION=v9.9.9", "IMAGE=" + image}, origin, "leave the v off"},
		{"an image that isn't there", []string{"VERSION=9.9.9", "IMAGE=/nonexistent.png"}, origin, "no image at /nonexistent.png"},
		{"PCAL_TOKEN is set", append([]string{"PCAL_TOKEN="}, ready...), origin, "PCAL_TOKEN is set"},
		{"PCAL_URL is set", append([]string{"PCAL_URL=http://127.0.0.1"}, ready...), origin, "PCAL_URL is set"},
		{"a fork", ready, "https://github.com/someone/promise-calendar-cli.git", "origin has to be"},
		{"another repo", ready, "git@github.com:rorJeremy/promise-calendar-cli-notes.git", "origin has to be"},
		{"another place to push", ready, origin + " https://github.com/someone/promise-calendar-cli.git", "origin has to be"},
		{"another host, with this repo's address in its path", ready, "https://evil.example/@github.com/rorJeremy/promise-calendar-cli", "origin has to be"},
		{"another GitHub repo, with this one's address in its path", ready, "https://github.com/evil/@github.com/rorJeremy/promise-calendar-cli", "origin has to be"},
		{"another host, with this repo's address in its query", ready, "https://evil.example?@github.com/rorJeremy/promise-calendar-cli", "origin has to be"},
		{"another host, with this repo's address in its fragment", ready, "https://evil.example#@github.com/rorJeremy/promise-calendar-cli", "origin has to be"},
		{"another host to push to", ready, origin + " https://evil.example/@github.com/rorJeremy/promise-calendar-cli", "origin has to be"},
		{"no terminal, as when an agent runs it", ready, origin, "a person has to run it, in a terminal"},
		{"no terminal, over SSH", ready, "git@github.com:rorJeremy/promise-calendar-cli.git", "a person has to run it, in a terminal"},
		{"no terminal, with a name in the address", ready, "https://rorJeremy@github.com/rorJeremy/promise-calendar-cli/", "a person has to run it, in a terminal"},
		{"no terminal, with a name and a token in the address", ready, "https://x-access-token:github_pat_1aB@github.com/rorJeremy/promise-calendar-cli.git", "a person has to run it, in a terminal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			mark := filepath.Join(bin, "called")
			for _, tool := range []string{"git", "mise", "gh", "brew", "make", "go"} {
				stub := "#!/bin/sh\necho \"$0 $*\" >>'" + mark + "'\nexit 1\n"
				if tool == "git" {
					// Reading origin's address changes nothing. It has to be
					// this repo's, wherever the script was started from.
					fetch, push, ok := strings.Cut(tt.origin, " ")
					if !ok {
						push = fetch
					}
					stub = "#!/bin/sh\nif [ -f internal/release/release.sh ]; then case \"$*\" in\n" +
						"'remote get-url origin') echo '" + fetch + "'; exit ;;\n" +
						"'remote get-url --push origin') echo '" + push + "'; exit ;;\nesac; fi\n" +
						strings.TrimPrefix(stub, "#!/bin/sh\n")
				}
				if err := os.WriteFile(filepath.Join(bin, tool), []byte(stub), 0o700); err != nil { //nolint:gosec // a stub has to be executable
					t.Fatal(err)
				}
			}
			cmd := exec.Command("/bin/sh", script)
			cmd.Dir = t.TempDir()
			cmd.Env = append([]string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + t.TempDir()}, tt.env...)

			out, err := cmd.CombinedOutput()

			if err == nil {
				t.Fatalf("release.sh exited 0:\n%s", out)
			}
			if !strings.Contains(string(out), tt.want) {
				t.Errorf("output doesn't say %q:\n%s", tt.want, out)
			}
			if called, err := os.ReadFile(mark); err == nil {
				t.Errorf("release.sh ran something first:\n%s", called)
			}
		})
	}
}
