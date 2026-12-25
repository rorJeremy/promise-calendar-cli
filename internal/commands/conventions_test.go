package commands

import (
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"

	"github.com/rorJeremy/promise-calendar-cli/internal/output"
	"github.com/rorJeremy/promise-calendar-cli/internal/parse"
)

// The rules every pcal command follows, checked by walking the command
// tree, so a new command is held to them without anyone having to know them.

// everyCommand returns every command under pcal's root, with the words that
// reach it ("events", "image", "set").
func everyCommand(t *testing.T) map[*cobra.Command][]string {
	t.Helper()
	found := map[*cobra.Command][]string{}
	var walk func(cmd *cobra.Command, path []string)
	walk = func(cmd *cobra.Command, path []string) {
		for _, sub := range cmd.Commands() {
			words := append(append([]string(nil), path...), sub.Name())
			found[sub] = words
			walk(sub, words)
		}
	}
	walk(newRootCmd(&app{getenv: env(nil)}), nil)
	require.Greater(t, len(found), 30, "the walk missed most of the tree")
	return found
}

// everyList makes cal answer each list a command looks a name up in, so an
// unknown name gets as far as "no event", "no tag", or "no token".
func everyList(t *testing.T, cal *fakeCalendar) {
	t.Helper()
	installEvents(t, cal, golden(t, "events.json"))
	installTags(t, cal, golden(t, "tags.json"))
	for path, body := range map[string]string{
		"GET /my/access_tokens":                    "access_tokens.json",
		"GET /events/" + worshipNightID + "/rsvps": "rsvps.json",
	} {
		cal.route(path, cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
			cal.serve(w, http.StatusOK, body)
		}))
	}
}

// A token typed on the command line is in the shell's history already. No
// error repeats it into logs and scrollback too, whatever the command, and
// whether it was typed as an argument, a flag's value, or a flag.
func TestNoErrorRepeatsATokenTypedOnTheCommandLine(t *testing.T) {
	const secret = "pcal_secret"
	failed := 0
	for cmd, words := range everyCommand(t) {
		lines := [][]string{
			{secret}, {secret, secret}, {secret, secret, secret},
			{"--yes", secret}, {"--yes", worshipNightID, secret}, {"--verbose", secret},
			{"--" + secret}, {"--" + secret + "=1"},
		}
		addFlag := func(f *pflag.Flag) {
			line := []string{"--" + f.Name + "=" + secret}
			for range strings.Fields(cmd.Use)[1:] {
				line = append(line, worshipNightID)
			}
			lines = append(lines, line)
		}
		cmd.LocalFlags().VisitAll(addFlag)
		cmd.Root().PersistentFlags().VisitAll(addFlag)
		for _, line := range lines {
			args := append(append([]string(nil), words...), line...)
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				cal := newFakeCalendar(t)
				everyList(t, cal)
				h := newHarness(t, cal.URL())
				h.env["PCAL_TOKEN"] = goodToken

				if r := h.run(args...); r.code != 0 {
					failed++
					require.NotContains(t, r.stdout+r.stderr, secret)
				}
			})
		}
	}
	require.Greater(t, failed, 300, "too few of these failed to prove anything")
}

// The message, the hint, and a 422's fields can each quote what was typed.
func TestWithoutTokensCleansTheWholeError(t *testing.T) {
	const token = "pcal_0123456789abcdef"
	typed := &output.Error{
		Code:    output.CodeValidation,
		Message: "Name \"" + token + "\" is taken",
		Hint:    "try `pcal tags show " + token + "`",
		Fields:  map[string][]string{"name": {"\"" + token + "\" is taken"}},
	}

	clean := withoutTokens(typed)

	require.Equal(t, "Name \"pcal_…\" is taken", clean.Message)
	require.Equal(t, "try `pcal tags show pcal_…`", clean.Hint)
	require.Equal(t, map[string][]string{"name": {"\"pcal_…\" is taken"}}, clean.Fields)
	require.Contains(t, typed.Fields["name"][0], token, "the error itself is left as it was")
}

// A script can't delete, revoke, or rotate something by forgetting --yes:
// with no terminal to ask in, the command fails before any request.
func TestDestructiveCommandsRefuseBeforeAnyRequest(t *testing.T) {
	destructive := map[string]bool{"delete": true, "revoke": true, "rotate": true}
	safe := map[string]bool{
		"add": true, "completion": true, "create": true, "install": true, "list": true, "login": true, "logout": true,
		"off": true, "on": true, "publish": true, "set": true, "show": true, "status": true,
		"unpublish": true, "update": true, "version": true, "whoami": true,
	}
	checked := 0
	for cmd, words := range everyCommand(t) {
		if cmd.HasSubCommands() {
			continue
		}
		path := strings.Join(words, " ")
		// An image can be set again, so taking one off an event doesn't ask.
		require.True(t, destructive[cmd.Name()] || safe[cmd.Name()] || path == "events image rm",
			"%s: a new verb. If it destroys something, it asks first and goes in destructive; otherwise it goes in safe", path)
		if !destructive[cmd.Name()] {
			continue
		}
		checked++
		t.Run(strings.Join(words, " "), func(t *testing.T) {
			args := append([]string(nil), words...)
			for range strings.Fields(cmd.Use)[1:] {
				args = append(args, "2c8f0476-9289-5844-9a29-c7fb20a9f3b3")
			}
			cal := newFakeCalendar(t)
			h := newHarness(t, cal.URL())
			h.env["PCAL_TOKEN"] = goodToken

			r := h.run(args...)

			require.Equal(t, 1, r.code, "stdout: %s", r.stdout)
			require.Contains(t, decodeError(t, r.stdout).Error.Message, "--yes wasn't set")
			require.Empty(t, cal.requests())
		})
	}
	require.GreaterOrEqual(t, checked, 5)
}

// cobra runs only the nearest PersistentPreRunE, so one on a subcommand
// would replace the root's, which builds the printer.
func TestOnlyTheRootHasAPersistentPreRun(t *testing.T) {
	for cmd, words := range everyCommand(t) {
		require.Nil(t, cmd.PersistentPreRunE, strings.Join(words, " "))
		require.Nil(t, cmd.PersistentPreRun, strings.Join(words, " "))
	}
}

// cobra shows help and exits 0 for a stray word after a group, unless the
// group is built with newGroupCmd.
func TestEveryGroupRejectsAStrayWord(t *testing.T) {
	for cmd, words := range everyCommand(t) {
		if !cmd.HasSubCommands() {
			continue
		}
		r := runPcal(t, append(append([]string(nil), words...), "frobnicate")...)
		require.Equal(t, 1, r.code, strings.Join(words, " "))
		require.Equal(t, "usage", decodeError(t, r.stdout).Error.Code)
	}
}

// Flags that would break a rule wherever they were added: --csv is for lists
// only, no flag takes a token (it would land in shell history), and a comma
// belongs to a tag's name, so nothing splits on one.
func TestFlagRules(t *testing.T) {
	check := func(path string, flags *pflag.FlagSet) {
		flags.VisitAll(func(f *pflag.Flag) {
			require.NotEqual(t, "stringSlice", f.Value.Type(), "%s --%s splits on commas; use StringArrayVar", path, f.Name)
			if strings.Contains(f.Name, "token") {
				require.Equal(t, "bool", f.Value.Type(), "%s --%s takes a token on the command line", path, f.Name)
			}
		})
	}
	check("pcal", newRootCmd(&app{getenv: env(nil)}).PersistentFlags())
	for cmd, words := range everyCommand(t) {
		path := strings.Join(words, " ")
		require.Equal(t, cmd.Name() == "list", cmd.Flags().Lookup("csv") != nil, "%s: --csv is on every list and nothing else", path)
		check(path, cmd.LocalFlags())
	}
}

// The help for --repeat is where a person or an agent learns which phrases
// work. When it showed only "weekly on sun, …", nine agents out of nine wrote
// an RRULE by hand for "every other Friday". So it lists a phrase of each
// kind, and every phrase it lists has to parse.
func TestRepeatHelpListsPhrasesThatWork(t *testing.T) {
	for cmd, words := range everyCommand(t) {
		flag := cmd.Flags().Lookup("repeat")
		if flag == nil {
			continue
		}
		path := strings.Join(words, " ")
		_, list, ok := strings.Cut(flag.Usage, ": ")
		require.True(t, ok, "%s --repeat lists no phrases: %s", path, flag.Usage)
		var rules []string
		for _, phrase := range strings.Split(list, ", ") {
			rule, err := parse.Repeat(phrase)
			require.NoError(t, err, "%s --repeat: %s", path, phrase)
			rules = append(rules, rule)
		}
		all := strings.Join(rules, " ")
		for _, kind := range []string{"DAILY", "WEEKLY;BYDAY", "INTERVAL", "MONTHLY;BYDAY=1", "YEARLY"} {
			require.Contains(t, all, kind, "%s --repeat", path)
		}
	}
}
