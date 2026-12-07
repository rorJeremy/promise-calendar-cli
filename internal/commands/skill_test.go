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

	"github.com/rorJeremy/promise-calendar-cli/skills"
)

// The skill is embedded, so this pins the sentence an agent reads.
// With --json the error envelope goes to stdout. A human terminal or
// --csv writes the error to stderr (Gate 4c, G4b-F5).
func TestSkillSaysWhereTheErrorGoes(t *testing.T) {
	text := string(skills.Skill)
	require.Contains(t, text, "With `--json`, the error envelope goes to stdout. A human terminal or `--csv` writes the error to stderr.")
	require.Contains(t, text, "Exits 130 and 143 print one line on stderr and no envelope.")
	require.NotContains(t, text, "A non-zero exit still has the error envelope on stdout, except 130 and 143")
}

// The calendar checks a token's permission before the person's role, so
// a read token on `website-token rotate` gets "token is read-only" (fixed
// by `pcal login`), even for a member. The README and the skill must not
// say every member gets "admin only" or that logging in never helps.
func TestReadmeAndSkillQualifyTheAdminOnlyMessage(t *testing.T) {
	skill := string(skills.Skill)
	require.Contains(t, skill, "Check `permission` as well as `role` first, because the calendar checks the token's permission before the role.")
	require.Contains(t, skill, "`website-token rotate` with a `read` token exits 4 with code `forbidden` and the message `token is read-only`, for an admin or a member. `pcal login` without `--read-only` fixes that part")
	require.Contains(t, skill, "For a member, `website-token show` (with either permission) and `rotate` with a `write` token exit 4 with code `forbidden` and the message `the website token is admin only`.")
	require.NotContains(t, skill, "For a member, `website-token show` and `rotate` exit 4")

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
// only" for both on the website token, so the README and the skill say
// pcal treats them the same there. Any other command differs: the client
// words admin_only as "only a calendar admin can do this", but an older
// calendar's forbidden stays "forbidden" (client.go errorFor). The skill's
// sentence is built from what pcal prints for each body, and no other
// sentence may claim the same message for older calendars.
func TestReadmeAndSkillDescribeTheAdminOnlyCode(t *testing.T) {
	skill := string(skills.Skill)
	require.Contains(t, skill, "The calendar's 403 body says `admin_only` there (older calendars say `forbidden`); pcal prints the same message for both.")

	adminOnly := otherCommandRefusal(t, "error_admin_only.json").Error
	older := otherCommandRefusal(t, "error_forbidden.json").Error
	require.Equal(t, adminOnly.Code, older.Code)
	require.NotEqual(t, adminOnly.Message, older.Message)
	require.Contains(t, skill, fmt.Sprintf(
		"Any other command refused as admin only exits 4 with code `%s`: the message is `%s` when the calendar answers `admin_only`, but an older calendar's `forbidden` stays `%s`.",
		adminOnly.Code, adminOnly.Message, older.Message))

	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "README.md"))
	require.NoError(t, err)
	readme := string(body)
	require.Contains(t, readme, "The calendar answers `admin_only` there, and older calendars answer `forbidden`; pcal says the same for both.")

	// Only these sentences may talk about older calendars or one message
	// for both bodies, so a claim that every command prints the same
	// message for an older calendar can't come back in another sentence.
	allowed := []string{
		"The calendar's 403 body says `admin_only` there (older calendars say `forbidden`); pcal prints the same message for both",
		"Any other command refused as admin only exits 4 with code `forbidden`: the message is `only a calendar admin can do this` when the calendar answers `admin_only`, but an older calendar's `forbidden` stays `forbidden`",
		"The calendar answers `admin_only` there, and older calendars answer `forbidden`; pcal says the same for both",
	}
	for name, text := range map[string]string{"SKILL.md": skill, "README.md": readme} {
		for _, sentence := range strings.Split(strings.ReplaceAll(text, "\n", " "), ". ") {
			sentence = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sentence), "."))
			lower := strings.ToLower(sentence)
			if strings.Contains(lower, "older calendar") || strings.Contains(lower, "same message") || strings.Contains(lower, "same for both") {
				require.Contains(t, allowed, sentence, "%s: a sentence about older calendars or one message for both", name)
			}
		}
	}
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
// and the skill must say so, with the JSON keys in their real order.
func TestReadmeAndSkillDescribeAuthStatus(t *testing.T) {
	skill := string(skills.Skill)
	require.Contains(t, skill, "`pcal auth status --json` returns `url`, `name`, `email_address`, `role`, `permission`, `store`, and `source`.")
	require.Contains(t, skill, "It asks the calendar each time, as `whoami` does, so `role` is current. A calendar from before roles sends no role, and then `role` is left out.")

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

// The README and the skill say whoami (and login --json) leaves role out
// for a calendar from before roles, as TestWhoamiOnACalendarWithoutRoles
// checks, and the README's example card matches TestWhoamiCard.
func TestReadmeAndSkillDescribeWhoami(t *testing.T) {
	skill := string(skills.Skill)
	require.Contains(t, skill, "`pcal whoami --json` returns `id`, `name`, `email_address`, `role`, `permission`, and `time_zone`.")
	require.Contains(t, skill, "`pcal login --json` returns the same object. A calendar from before roles sends no role, and then `role` is left out.")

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
	require.Contains(t, text, "--json")
	require.Contains(t, text, "exit")
	require.Contains(t, text, "title")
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
