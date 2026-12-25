package commands

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rorJeremy/promise-calendar-cli/internal/output"
	"github.com/rorJeremy/promise-calendar-cli/skills"
)

// The calendar checks a token's permission before the person's role, so
// a read token on `website-token rotate` gets "token is read-only" (fixed
// by `pcal login`), even for a member. The README must not
// say every member gets "admin only" or that logging in never helps.
func TestReadmeQualifiesTheAdminOnlyMessage(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "README.md"))
	require.NoError(t, err)
	readme := string(body)
	require.Contains(t, readme, "`pcal whoami` shows your role and your token's permission")
	require.Contains(t, readme, "`rotate` with a read token exits 4 with `token is read-only`, for an admin or a member. `pcal login` without `--read-only` fixes that part.")
	require.Contains(t, readme, "For a member, `website-token show`, and `rotate` with a write token, exit 4 with `the website token is admin only`.")
	require.NotContains(t, readme, "For a member, `website-token show` and `rotate` exit 4")
}

// The calendar's 403 body says admin_only for an admin-only refusal, and
// older calendars say forbidden. pcal prints "the website token is admin
// only" for both on the website token, so the README says
// pcal treats them the same there. Any other command differs: the client
// words admin_only as "only a calendar admin can do this", but an older
// calendar's forbidden stays "forbidden" (client.go errorFor). Neither the
// README nor the skill may claim anything else about a refusal.
func TestReadmeAndSkillDescribeTheAdminOnlyCode(t *testing.T) {
	admin := otherCommandRefusal(t, "error_admin_only.json").Error
	older := otherCommandRefusal(t, "error_forbidden.json").Error
	require.Equal(t, admin.Code, older.Code)
	require.NotEqual(t, admin.Message, older.Message)

	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "README.md"))
	require.NoError(t, err)
	readme := string(body)
	require.Contains(t, readme, "The calendar answers `admin_only` there, and older calendars answer `forbidden`; pcal says the same for both.")

	// A sentence that names either refusal message pcal prints, says one
	// message for both bodies, or ties older calendars to a refusal must be
	// one of these. Then a false claim can't come back in a sentence added
	// next to the true ones, however it is worded, as long as it names the
	// message or the older calendar's refusal. Older calendars and roles
	// ("sends no role") aren't about refusals and are left alone.
	websiteToken := adminOnly(&output.Error{Code: output.CodeForbidden, Message: older.Message}).(*output.Error).Message
	messages := []string{admin.Message, websiteToken}
	allowed := map[string][]string{
		"SKILL.md": {
			"The website token is admin only",
			"For a member, `website-token show` (with either permission) and `rotate` with a `write` token exit 4 with code `forbidden` and the message `" + websiteToken + "`",
			"The calendar's 403 body says `admin_only` there (older calendars say `forbidden`); pcal prints the same message for both",
			fmt.Sprintf("Any other command refused as admin only exits 4 with code `%s`: the message is `%s` when the calendar answers `admin_only`, but an older calendar's `forbidden` stays `%s`",
				admin.Code, admin.Message, older.Message),
			"| 4 | Forbidden: a read-only token, or the person's role doesn't allow it (the website token is admin only)",
		},
		"README.md": {
			"For a member, `website-token show`, and `rotate` with a write token, exit 4 with `" + websiteToken + "`",
			"The calendar answers `admin_only` there, and older calendars answer `forbidden`; pcal says the same for both",
			"| 4 | Forbidden: a read-only token, or your role doesn't allow it (the website token is admin only) |",
		},
	}
	for name, text := range map[string]string{"SKILL.md": string(skills.Skill), "README.md": readme} {
		sentences := docSentences(text)
		for _, sentence := range sentences {
			if aboutRefusalMessages(sentence, messages) {
				require.Contains(t, allowed[name], sentence, "%s: a sentence about the refusal messages that isn't one of the known true ones", name)
			}
		}
		// The README keeps every one of its sentences. The skill may say
		// less, but nothing else.
		if name != "README.md" {
			continue
		}
		for _, sentence := range allowed[name] {
			require.Contains(t, sentences, sentence, "%s: an allowed sentence is gone", name)
		}
	}
}

// docSentences splits Markdown into sentences: each table row stands
// alone, the other lines of a paragraph are joined, and a sentence ends
// at ". ". Runs of spaces become one, and the final period is dropped.
func docSentences(text string) []string {
	var units []string
	for _, block := range strings.Split(text, "\n\n") {
		var paragraph []string
		for _, line := range strings.Split(block, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "|") {
				units = append(units, line)
			} else {
				paragraph = append(paragraph, line)
			}
		}
		units = append(units, strings.Join(paragraph, " "))
	}
	var sentences []string
	for _, unit := range units {
		for _, s := range strings.Split(strings.Join(strings.Fields(unit), " "), ". ") {
			if s = strings.TrimSuffix(s, "."); s != "" {
				sentences = append(sentences, s)
			}
		}
	}
	return sentences
}

// aboutRefusalMessages reports whether a doc sentence makes a claim about
// what pcal prints for a refusal: it names one of the messages (quoted or
// not, any case), says one message for both bodies, or mentions an older
// calendar (or one from before roles) together with a refusal word.
func aboutRefusalMessages(sentence string, messages []string) bool {
	lower := strings.ToLower(sentence)
	for _, m := range messages {
		if strings.Contains(lower, strings.ToLower(m)) {
			return true
		}
	}
	if strings.Contains(lower, "same message") || strings.Contains(lower, "same for both") {
		return true
	}
	if !strings.Contains(lower, "older calendar") && !strings.Contains(lower, "before roles") {
		return false
	}
	for _, word := range []string{"forbidden", "admin_only", "admin only", "message", "refus", "403", "exit"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// otherCommandRefusal runs `pcal tags create` against a calendar that
// answers 403 with the golden body, and returns the error pcal prints.
func otherCommandRefusal(t *testing.T, body string) errorEnvelope {
	t.Helper()
	cal := newFakeCalendar(t)
	installTags(t, cal, golden(t, "tags.json"))
	cal.route("POST /tags", cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
		cal.serve(w, http.StatusForbidden, body)
	}))
	r := tagsHarness(t, cal).run("tags", "create", "Missions")
	require.Equal(t, 4, r.code, r.stdout)
	return decodeError(t, r.stdout)
}

// auth status shows the role from the same live /my/identity call as
// whoami, and leaves it out for a calendar from before roles. The README
// must say so, with the JSON keys in their real order.
func TestReadmeDescribesAuthStatus(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "README.md"))
	require.NoError(t, err)
	readme := string(body)
	require.Contains(t, readme, "`pcal auth status` also shows your role, your token's permission, and where pcal keeps the token. Like `whoami`, it asks the calendar each time.")
	require.Contains(t, readme, "Its `--json` gives `url`, `name`, `email_address`, `role`, `permission`, `store`, and `source`; a calendar from before roles sends no role, and then `role` is left out.")
	// The example card has the Role row between User and Permission, as
	// TestAuthStatusCard renders it.
	require.Contains(t, readme, "   User        Admin User <admin@example.com>\n"+
		"   Role        admin\n"+
		"   Permission  write\n"+
		"   Token       in the system keyring, from `pcal login`\n")
}

// The README says whoami (and login --json) leaves role out
// for a calendar from before roles, as TestWhoamiOnACalendarWithoutRoles
// checks, and the README's example card matches TestWhoamiCard.
func TestReadmeDescribesWhoami(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "README.md"))
	require.NoError(t, err)
	readme := string(body)
	require.Contains(t, readme, "`--json` gives `id`, `name`, `email_address`, `role`, `permission`, and `time_zone`. `pcal login --json` prints the same object. A calendar from before roles sends no role; then `role` is left out of the JSON and the card has no Role row.")
	require.Contains(t, readme, "   Name        Admin User\n"+
		"   Email       admin@example.com\n"+
		"   Role        admin\n"+
		"   Permission  write\n"+
		"   Time zone   America/Chicago\n"+
		"   ID          ae6c10d0-0b13-554c-b976-a05d8a18f0cc\n")
}

func TestSkillInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "skills", "pcal", "SKILL.md")

	first := runPcal(t, "skill", "install")
	require.Equal(t, 0, first.code, first.stdout)
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	text := string(body)
	require.Equal(t, string(skills.Skill), text)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o644), info.Mode().Perm())

	again := runPcal(t, "skill", "install")
	require.Equal(t, 1, again.code)
	require.Contains(t, decodeError(t, again.stdout).Error.Message, "--yes wasn't set")
	unchanged, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, text, string(unchanged))

	yes := runPcal(t, "--yes", "skill", "install")
	require.Equal(t, 0, yes.code, yes.stdout)
	rewritten, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, text, string(rewritten))
}

func TestSkillInstallConfirm(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "skills", "pcal", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("old skill\n"), 0o644))

	h := newHarness(t, "http://127.0.0.1")
	h.inTTY = true
	h.errTTY = true
	h.env["TERM"] = "dumb"
	h.env["NO_COLOR"] = "1"
	h.stdin = strings.NewReader("n\n")

	no := h.run("skill", "install")
	require.Equal(t, 0, no.code, no.stderr)
	require.Contains(t, no.stdout, `"installed": false`)
	kept, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "old skill\n", string(kept))

	h.stdin = strings.NewReader("\x1b")
	h.env["ACCESSIBLE"] = "1"
	esc := h.run("skill", "install")
	require.Equal(t, 130, esc.code, esc.stderr)
	require.Empty(t, esc.stdout)
	require.Contains(t, esc.stderr, "Canceled. The skill wasn't changed.")
	kept, err = os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "old skill\n", string(kept))
}
