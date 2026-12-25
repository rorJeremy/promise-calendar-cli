package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rorJeremy/promise-calendar-cli/internal/output"
	"github.com/rorJeremy/promise-calendar-cli/skills"
)

// These check what the README and the embedded skill say about commands,
// flags, exit codes, and JSON keys against the real ones. The README has to
// keep its exit code table and its two lists of JSON keys. Nothing checks the
// rest of the prose here.

// userDocs returns the docs that ship to people and agents, by name.
func userDocs(t *testing.T) map[string]string {
	t.Helper()
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	require.NoError(t, err)
	return map[string]string{"README.md": string(readme), "SKILL.md": string(skills.Skill)}
}

var (
	codeFence  = regexp.MustCompile("(?s)```[a-z]*\n(.*?)```")
	inlineCode = regexp.MustCompile("`([^`\n]+)`")
	// docWord is a word of a command line: a quoted string counts as one.
	docWord = regexp.MustCompile(`"[^"]*"|'[^']*'|\S+`)
)

// commandStart is where a pcal command starts in a line: at its beginning, or
// after a pipe, a semicolon, or an &. A shell prompt and any variables set for
// the command can come first.
var commandStart = regexp.MustCompile(`(?:^|[|;&])\s*(?:[$%]\s+)?(?:\w+=\S*\s+)*(pcal )`)

// documentedCommands returns every `pcal …` command in text, from fenced
// blocks and inline code, without the brackets around optional parts. Each
// runs to the end of its line, so the first of two joined by a pipe includes
// the second.
func documentedCommands(text string) []string {
	var lines []string
	for _, block := range codeFence.FindAllStringSubmatch(text, -1) {
		for _, line := range strings.Split(block[1], "\n") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	for _, span := range inlineCode.FindAllStringSubmatch(codeFence.ReplaceAllString(text, ""), -1) {
		lines = append(lines, span[1])
	}
	var commands []string
	for _, line := range lines {
		for _, match := range commandStart.FindAllStringSubmatchIndex(line, -1) {
			commands = append(commands, strings.NewReplacer("[", "", "]", "").Replace(line[match[2]:]))
		}
	}
	return commands
}

// checkDocumentedCommand returns what's wrong with a documented command
// line, or "": a word that isn't a subcommand, or a flag the command
// doesn't have.
func checkDocumentedCommand(line string) string {
	cmd := newRootCmd(&app{getenv: env(nil)})
	inArgs := false
	for _, word := range docWord.FindAllString(line, -1)[1:] {
		if word == ">" || word == "<" || word == "|" || word == "#" {
			break
		}
		if strings.HasPrefix(word, "--") {
			name, _, _ := strings.Cut(strings.TrimPrefix(word, "--"), "=")
			if cmd.Flag(name) == nil && name != "help" {
				return cmd.CommandPath() + " has no --" + name
			}
			inArgs = true
			continue
		}
		if inArgs || !cmd.HasSubCommands() {
			continue
		}
		next := cmd
		for _, sub := range cmd.Commands() {
			if sub.Name() == word {
				next = sub
			}
		}
		if next == cmd {
			return cmd.CommandPath() + " has no subcommand " + word
		}
		cmd = next
	}
	return ""
}

func TestDocumentedCommandsAreFound(t *testing.T) {
	text := "Run `pcal login` or `$ pcal logout`, not `brew install pcal`.\n\n" +
		"```sh\n" +
		"pcal events show [ID]\n" +
		"  $ pcal events lst\n" +
		"% pcal whoami\n" +
		"PCAL_URL=http://127.0.0.1 pcal tags list\n" +
		"echo token | pcal login --with-token\n" +
		"pcal tokens list | pcal rsvps lst\n" +
		"brew install rorJeremy/tap/pcal\n" +
		"```\n"

	require.Equal(t, []string{
		"pcal events show ID",
		"pcal events lst",
		"pcal whoami",
		"pcal tags list",
		"pcal login --with-token",
		"pcal tokens list | pcal rsvps lst",
		"pcal rsvps lst",
		"pcal login",
		"pcal logout",
	}, documentedCommands(text))
}

func TestDocumentedCommandsExist(t *testing.T) {
	require.Equal(t, "pcal events has no subcommand lst", checkDocumentedCommand("pcal events lst"))
	require.Equal(t, "pcal events show has no --csv", checkDocumentedCommand(`pcal events show "A --nope title" --csv`))
	require.Empty(t, checkDocumentedCommand("pcal events list --from D --csv"))

	for name, text := range userDocs(t) {
		commands := documentedCommands(text)
		require.NotEmpty(t, commands, "found no pcal commands in %s", name)
		for _, line := range commands {
			require.Empty(t, checkDocumentedCommand(line), "%s: %s", name, line)
		}
	}
}

// A doc with an exit code table lists exactly the codes pcal exits with.
func TestDocumentedExitCodesAreTheRealOnes(t *testing.T) {
	want := []int{
		output.ExitOK, output.ExitUsage, output.ExitNotFound, output.ExitAuth, output.ExitForbidden, output.ExitRateLimit,
		output.ExitNetwork, output.ExitAPI, output.ExitAmbiguous, output.ExitInterrupted, output.ExitTerminated,
	}
	row := regexp.MustCompile(`(?m)^\| (\d+) \|`)
	for name, text := range userDocs(t) {
		var got []int
		for _, match := range row.FindAllStringSubmatch(text, -1) {
			code, err := strconv.Atoi(match[1])
			require.NoError(t, err)
			got = append(got, code)
		}
		if len(got) > 0 || name == "README.md" {
			require.Equal(t, want, got, name)
		}
	}
}

// Where the README says "`--json` gives `a`, `b`, and `c`", those are the
// command's keys, in order.
func TestDocumentedJSONKeysAreTheRealOnes(t *testing.T) {
	// The commands the README says this about, in the order it does.
	commands := []string{"whoami", "auth status"}
	claims := regexp.MustCompile("`--json` gives ((?:(?:, |,? and )?`[a-z_]+`)+)").
		FindAllStringSubmatch(userDocs(t)["README.md"], -1)
	require.Len(t, claims, len(commands), "list the command each \"`--json` gives\" is about")

	for i, command := range commands {
		cal := newFakeCalendar(t)
		h := newHarness(t, cal.URL())
		h.env["PCAL_TOKEN"] = goodToken
		r := h.run(append(strings.Fields(command), "--json")...)
		require.Equal(t, 0, r.code, r.stdout)

		var want []string
		decoder := json.NewDecoder(strings.NewReader(string(decodeEnvelope(t, r.stdout).Data)))
		_, err := decoder.Token()
		require.NoError(t, err)
		for decoder.More() {
			key, err := decoder.Token()
			require.NoError(t, err)
			want = append(want, key.(string))
			var value json.RawMessage
			require.NoError(t, decoder.Decode(&value))
		}
		var got []string
		for _, key := range inlineCode.FindAllStringSubmatch(claims[i][1], -1) {
			got = append(got, key[1])
		}
		require.Equal(t, want, got, "%s: %s", command, claims[i][0])
	}
}

// maxSkillBytes keeps the skill a pointer to --help. Agents given a staff
// member's list of calendar chores did as well with no skill as with 4,670
// bytes of one, so a fact an agent needs goes in the help or the error of the
// command it's about, where it's read when it matters.
const maxSkillBytes = 512

// Claude Code finds a skill by its frontmatter: the name must be its
// directory's, and the description is what an agent sees before opening it.
func TestSkillFrontmatter(t *testing.T) {
	text := string(skills.Skill)
	require.LessOrEqual(t, len(text), maxSkillBytes, "put it in the command's --help or error instead")
	require.True(t, strings.HasPrefix(text, "---\nname: pcal\ndescription: "))
	header, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	require.True(t, ok)
	require.Contains(t, header, "calendar")
	require.Contains(t, body, "Run `pcal --help`", "the skill's one instruction")
}
