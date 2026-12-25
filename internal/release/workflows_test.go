package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type workflow struct {
	On          yaml.Node         `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Env         map[string]string `yaml:"env"`
	Jobs        map[string]job    `yaml:"jobs"`
}

type job struct {
	Uses            string            `yaml:"uses"`
	If              string            `yaml:"if"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Permissions     map[string]string `yaml:"permissions"`
	Env             map[string]string `yaml:"env"`
	Steps           []step            `yaml:"steps"`
}

type step struct {
	If              string            `yaml:"if"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Uses            string            `yaml:"uses"`
	Run             string            `yaml:"run"`
	Shell           string            `yaml:"shell"`
	With            map[string]string `yaml:"with"`
}

// gates returns the make and goreleaser commands j runs, in order, without
// "mise exec -- ". A step that may be skipped, may fail without failing the
// job, or runs in some other shell isn't a gate.
func (j job) gates() []string {
	mayFail := func(setting any) bool { return setting != nil && setting != false }
	if j.If != "" || mayFail(j.ContinueOnError) {
		return nil
	}
	var commands []string
	for _, step := range j.Steps {
		command := strings.TrimPrefix(strings.TrimSpace(step.Run), "mise exec -- ")
		isGate := strings.HasPrefix(command, "make ") || strings.HasPrefix(command, "goreleaser ")
		if isGate && step.If == "" && step.Shell == "" && !mayFail(step.ContinueOnError) {
			commands = append(commands, command)
		}
	}
	return commands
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
// commit, the same one everywhere. Only the release job may write.
func TestWorkflowRules(t *testing.T) {
	pinned := regexp.MustCompile(`^([\w./-]+)@([0-9a-f]{40})$`)
	allowed := []string{"actions/checkout", "jdx/mise-action"}
	commits := map[string]string{}
	paths, err := filepath.Glob("../../.github/workflows/*.y*ml")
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
			if job.Uses != "" && !pinned.MatchString(job.Uses) {
				t.Errorf("%s: job %s: %s isn't pinned to a commit", name, id, job.Uses)
			}
			for _, key := range []string{"MISE_LOCKED", "PCAL_NO_KEYRING"} {
				value, ok := job.Env[key]
				if !ok {
					value = w.Env[key]
				}
				if value != "1" {
					t.Errorf("%s: job %s doesn't set %s=1", name, id, key)
				}
			}
			for scope, access := range job.Permissions {
				if access == "write" && (name != "release.yml" || id != "release" || scope != "contents") {
					t.Errorf("%s: job %s has %s: write; only the release job writes, and only contents", name, id, scope)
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
					t.Errorf("%s: %s is new here: a tool belongs in mise.toml, and any other action you trust goes in this test's list", name, match[1])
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

// CI runs make check on every pull request and every push to main, in a step
// that fails the job when it fails.
func TestCIRunsMakeCheck(t *testing.T) {
	var w workflow
	readYAML(t, ".github/workflows/test.yml", &w)
	var on struct {
		Push struct {
			Branches []string `yaml:"branches"`
		} `yaml:"push"`
	}
	if err := w.On.Decode(&on); err != nil {
		t.Fatal(err)
	}
	var triggers map[string]any
	if err := w.On.Decode(&triggers); err != nil {
		t.Fatal(err)
	}
	if _, ok := triggers["pull_request"]; !ok || triggers["pull_request"] != nil || !slices.Contains(on.Push.Branches, "main") {
		t.Errorf("test.yml should run on every pull request and on pushes to main, not %v", triggers)
	}
	if got := w.Jobs["check"].gates(); !slices.Equal(got, []string{"make check"}) {
		t.Errorf("test.yml's check job is gated by %q, want make check", got)
	}
}

// The release job publishes, so only a v* tag starts it, it doesn't restore a
// cache another run wrote, and both checks have to pass before goreleaser.
func TestReleaseWorkflow(t *testing.T) {
	var w workflow
	readYAML(t, ".github/workflows/release.yml", &w)
	var on map[string]any
	if err := w.On.Decode(&on); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"push": map[string]any{"tags": []any{"v*"}}}; !reflect.DeepEqual(on, want) {
		t.Errorf("release.yml should run on v* tags only, not %v", on)
	}
	for _, step := range w.Jobs["release"].Steps {
		if strings.HasPrefix(step.Uses, "jdx/mise-action@") && step.With["cache"] != "false" {
			t.Error("the release job restores the Actions cache")
		}
	}
	want := []string{"make check", "make test-snapshot", "goreleaser release --clean"}
	if got := w.Jobs["release"].gates(); !slices.Equal(got, want) {
		t.Errorf("the release job is gated by %q, want %q", got, want)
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
	var completions string
	for _, hook := range config.Before.Hooks {
		if strings.Contains(hook, "completion") {
			completions = hook
		}
	}
	for script, want := range map[string]bool{"echo script": true, "true": false, "echo script; exit 1": false} {
		if out, ok := runHook(t, completions, "go", script); ok != want {
			t.Errorf("completions hook, when pcal runs %q: passed is %t, want %t\n%s", script, ok, want, out)
		}
	}

	if len(config.Builds) == 0 {
		t.Error("no builds")
	}
	for i, build := range config.Builds {
		if len(build.Hooks.Post) == 0 {
			t.Errorf("builds[%d] doesn't check the stamped version", i)
			continue
		}
		for script, want := range map[string]bool{
			"echo 1.2.3; echo abc123; echo 2026-12-24":                                    true,
			"echo dev; echo abc123; echo 2026-12-24":                                      false,
			"echo 0.0.0-20261224050607-abcdef123456; echo abc123; echo 2026-12-24":        false,
			"echo 1.2.3; echo none; echo 2026-12-24":                                      false,
			"echo 1.2.3; echo abc123; echo unknown":                                       false,
			"echo 1.2.3; echo abc123; echo now; exit 1":                                   false,
			"echo 1.2.4-0.20261225063614-d5789eb67c55; echo abc123; echo 2026-12-24":      false,
			"echo 1.2.3-rc.1.0.20261225063614-d5789eb67c55; echo abc123; echo 2026-12-24": false,
			"echo 1.2.3+dirty; echo abc123; echo 2026-12-24":                              false,
			"echo 1.2.2; echo abc123; echo 2026-12-24":                                    false,
			"exit 0":                             false,
			"echo":                               false,
			"echo; echo abc123; echo 2026-12-24": false,
			"echo 1.2.3; echo; echo 2026-12-24":  false,
			"echo 1.2.3; echo abc123; echo":      false,
			"echo 1.2.3":                         false,
			"echo 1.2.3; echo abc123":            false,
		} {
			if out, ok := runHook(t, build.Hooks.Post[0].Cmd, "pcal", script); ok != want {
				t.Errorf("builds[%d] version hook, when pcal runs %q: passed is %t, want %t\n%s", i, script, ok, want, out)
			}
		}
	}

	if len(config.Casks) == 0 {
		t.Error("no Homebrew cask")
	}
	for i, cask := range config.Casks {
		if cask.SkipUpload != "auto" {
			t.Errorf("homebrew_casks[%d]: skip_upload is %q, want auto", i, cask.SkipUpload)
		}
	}
}

// runHook runs a GoReleaser hook in an empty directory, with script as the
// program it calls, and reports whether it passed.
func runHook(t *testing.T, hook, program, script string) (string, bool) {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, program)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // a stub has to be executable
		t.Fatal(err)
	}
	hook = strings.NewReplacer("{{ .Path }}", path, "{{ .Version }}", "1.2.3", "{{ .Os }}", "os", "{{ .Runtime.Goos }}", "os",
		"{{ .Arch }}", "arch", "{{ .Runtime.Goarch }}", "arch").Replace(hook)
	cmd := exec.Command("/bin/sh", "-c", hook) //nolint:gosec // the hook is this repo's own
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}
