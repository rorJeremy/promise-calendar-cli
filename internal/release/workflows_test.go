package release_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type workflow struct {
	On          yaml.Node         `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]struct {
		Env   map[string]string `yaml:"env"`
		Steps []struct {
			Uses string            `yaml:"uses"`
			Run  string            `yaml:"run"`
			With map[string]string `yaml:"with"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readYAML(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", path))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// Every workflow installs its tools from mise.lock, never touches a
// runner's keychain, starts with no permissions, and pins each action to a
// commit, the same one everywhere.
func TestWorkflowRules(t *testing.T) {
	pinned := regexp.MustCompile(`^([\w./-]+)@([0-9a-f]{40})$`)
	allowed := []string{"actions/checkout", "jdx/mise-action"}
	commits := map[string]string{}
	paths, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil || len(paths) < 2 {
		t.Fatalf("workflows: %v, %v", paths, err)
	}
	for _, path := range paths {
		name := filepath.Base(path)
		var w workflow
		readYAML(t, filepath.Join(".github", "workflows", name), &w)
		if w.Permissions == nil || len(w.Permissions) != 0 {
			t.Errorf("%s: want `permissions: {}` at the top, and a job's own where it needs one", name)
		}
		for id, job := range w.Jobs {
			for _, key := range []string{"MISE_LOCKED", "PCAL_NO_KEYRING"} {
				if job.Env[key] != "1" {
					t.Errorf("%s: job %s doesn't set %s=1", name, id, key)
				}
			}
			for _, step := range job.Steps {
				if step.Uses == "" {
					continue
				}
				match := pinned.FindStringSubmatch(step.Uses)
				if match == nil {
					t.Errorf("%s: %s isn't pinned to a commit", name, step.Uses)
					continue
				}
				if !slices.Contains(allowed, match[1]) {
					t.Errorf("%s: %s: tools come from mise.toml, not an action", name, match[1])
				}
				if seen := commits[match[1]]; seen != "" && seen != match[2] {
					t.Errorf("%s: %s is pinned to two commits", name, match[1])
				}
				commits[match[1]] = match[2]
				if match[1] == "actions/checkout" && step.With["persist-credentials"] != "false" {
					t.Errorf("%s: checkout leaves its token in .git/config", name)
				}
			}
		}
	}
}

// The release job publishes, so it doesn't restore a cache another run
// wrote, and it runs both checks before goreleaser.
func TestReleaseWorkflow(t *testing.T) {
	var w workflow
	readYAML(t, ".github/workflows/release.yml", &w)
	var on struct {
		Push struct {
			Tags     []string `yaml:"tags"`
			Branches []string `yaml:"branches"`
		} `yaml:"push"`
	}
	if err := w.On.Decode(&on); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(on.Push.Tags, []string{"v*"}) || on.Push.Branches != nil {
		t.Errorf("release.yml should run on v* tags only, not %+v", on.Push)
	}
	var order []string
	for _, step := range w.Jobs["release"].Steps {
		if strings.HasPrefix(step.Uses, "jdx/mise-action@") && step.With["cache"] != "false" {
			t.Error("the release job restores the Actions cache")
		}
		for _, command := range []string{"make check", "make test-snapshot", "goreleaser release --clean"} {
			if strings.HasSuffix(step.Run, command) {
				order = append(order, command)
			}
		}
	}
	if want := []string{"make check", "make test-snapshot", "goreleaser release --clean"}; !slices.Equal(order, want) {
		t.Errorf("release steps are %q, want %q", order, want)
	}
}

// A completion script that's missing or empty, or a binary with no version
// stamped into it, fails the release, and a prerelease leaves the Homebrew
// cask alone.
func TestGoReleaserFailsClosed(t *testing.T) {
	var config struct {
		Before struct {
			Hooks []string `yaml:"hooks"`
		} `yaml:"before"`
		Builds []struct {
			Hooks struct {
				Post []struct {
					Cmd string `yaml:"cmd"`
				} `yaml:"post"`
			} `yaml:"hooks"`
		} `yaml:"builds"`
		Casks []struct {
			SkipUpload string `yaml:"skip_upload"`
		} `yaml:"homebrew_casks"`
	}
	readYAML(t, ".goreleaser.yaml", &config)
	completions := ""
	for _, hook := range config.Before.Hooks {
		if strings.Contains(hook, "completion") {
			completions = hook
		}
	}
	if !strings.Contains(completions, "set -eu") || !strings.Contains(completions, "test -s completions/pcal.$s ||") {
		t.Errorf("the completions hook doesn't fail on a missing or empty script: %q", completions)
	}
	for i, build := range config.Builds {
		if len(build.Hooks.Post) == 0 || !strings.Contains(build.Hooks.Post[0].Cmd, "pcal version check failed") {
			t.Errorf("builds[%d] doesn't check the stamped version", i)
		}
	}
	for i, cask := range config.Casks {
		if cask.SkipUpload != "auto" {
			t.Errorf("homebrew_casks[%d]: skip_upload is %q, want auto", i, cask.SkipUpload)
		}
	}
}
