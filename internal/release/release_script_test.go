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

	tests := []struct {
		name string
		env  []string
		want string
	}{
		{"no version", []string{"IMAGE=" + image}, "VERSION: set it to the new version"},
		{"no image", []string{"VERSION=9.9.9"}, "IMAGE: set it to a real image"},
		{"a version with a v", []string{"VERSION=v9.9.9", "IMAGE=" + image}, "leave the v off"},
		{"an image that isn't there", []string{"VERSION=9.9.9", "IMAGE=/nonexistent.png"}, "no image at /nonexistent.png"},
		{"PCAL_TOKEN is set", append([]string{"PCAL_TOKEN="}, ready...), "PCAL_TOKEN is set"},
		{"PCAL_URL is set", append([]string{"PCAL_URL=http://127.0.0.1"}, ready...), "PCAL_URL is set"},
		{"no terminal, as when an agent runs it", ready, "a person has to run it, in a terminal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			mark := filepath.Join(bin, "called")
			for _, tool := range []string{"git", "mise", "gh", "brew", "make", "go"} {
				stub := "#!/bin/sh\necho \"$0 $*\" >>'" + mark + "'\nexit 1\n"
				if err := os.WriteFile(filepath.Join(bin, tool), []byte(stub), 0o700); err != nil { //nolint:gosec // a stub has to be executable
					t.Fatal(err)
				}
			}
			cmd := exec.Command("/bin/sh", "release.sh")
			cmd.Env = append([]string{"PATH=" + bin, "HOME=" + t.TempDir()}, tt.env...)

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
