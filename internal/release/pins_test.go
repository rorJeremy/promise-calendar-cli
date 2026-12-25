package release_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readRepoFile returns a file from the root of the repo.
func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// CI installs only what mise.lock records, so a tool bumped in mise.toml alone
// breaks it, and so does one locked for only the computer it was bumped on.
func TestEveryToolIsLockedForEveryPlatform(t *testing.T) {
	lock := readRepoFile(t, "mise.lock")
	_, tools, _ := strings.Cut(readRepoFile(t, "mise.toml"), "[tools]\n")
	tools, _, _ = strings.Cut(tools, "\n[")
	// name = "1.2.3" or "github:owner/name" = { version = "1.2.3", … }
	line := regexp.MustCompile(`^("[^"]+"|[\w-]+) = (?:\{.*\bversion = )?"([^"]+)"`)
	checked := 0
	for _, text := range strings.Split(tools, "\n") {
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		pin := line.FindStringSubmatch(text)
		if pin == nil {
			t.Errorf("mise.toml: this test can't read %q", text)
			continue
		}
		checked++
		if !strings.Contains(lock, "[[tools."+pin[1]+"]]\nversion = \""+pin[2]+"\"\n") {
			t.Errorf("mise.lock doesn't have %s %s; run `mise lock` and commit both files", pin[1], pin[2])
		}
		for _, platform := range []string{"linux-x64", "linux-arm64", "macos-x64", "macos-arm64"} {
			if !strings.Contains(lock, "[tools."+pin[1]+".\"platforms."+platform+"\"]") {
				t.Errorf("mise.lock has no %s for %s; run `mise lock --platform linux-x64,linux-arm64,macos-x64,macos-arm64`", pin[1], platform)
			}
		}
	}
	if checked < 3 {
		t.Errorf("mise.toml has %d tools, want go, golangci-lint, and goreleaser at least", checked)
	}
}

// go.mod's go line is the oldest Go that can `go install` pcal, not the one
// mise pins for development, which `go mod init` and some tools write there.
func TestGoModKeepsItsMinimumGo(t *testing.T) {
	if mod := readRepoFile(t, "go.mod"); !strings.Contains(mod, "\ngo 1.26.0\n") {
		t.Error("go.mod's go line changed; raise it, here too, only when the code needs a newer Go")
	}
}

// bubbletea v1 asks the terminal for its background color as it's imported and
// waits up to 5 seconds for an answer, which slows every command. depguard
// stops pcal's own code from importing it; this stops a dependency.
func TestNoDependencyBringsInBubbleteaV1(t *testing.T) {
	mod := readRepoFile(t, "go.mod")
	for _, module := range []string{"github.com/charmbracelet/bubbletea ", "github.com/charmbracelet/huh "} {
		if strings.Contains(mod, module) {
			t.Errorf("go.mod has %s(v1)", module)
		}
	}
}
