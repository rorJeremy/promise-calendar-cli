package commands

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func installWebsiteToken(t *testing.T, cal *fakeCalendar) {
	t.Helper()
	cal.route("GET /api_token", cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
		cal.serve(w, http.StatusOK, "api_token.json")
	}))
	cal.route("POST /api_token", cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
		cal.serve(w, http.StatusCreated, "api_token_rotated.json")
	}))
}

func TestWebsiteTokenShow(t *testing.T) {
	cal := newFakeCalendar(t)
	installWebsiteToken(t, cal)
	h := eventsHarness(t, cal)
	cacheZone(t, h, "America/Chicago")

	r := h.run("website-token", "show")

	require.Equal(t, 0, r.code, r.stdout)
	require.JSONEq(t, string(golden(t, "api_token.json")), string(decodeEnvelope(t, r.stdout).Data))
	require.Equal(t, "The website token exists.", decodeEnvelope(t, r.stdout).Summary)
	require.Equal(t, "GET", findRequest(t, cal, "GET", "/api_token").Method)
}

func TestWebsiteTokenRotate(t *testing.T) {
	cal := newFakeCalendar(t)
	installWebsiteToken(t, cal)
	h := eventsHarness(t, cal)
	cacheZone(t, h, "America/Chicago")
	// TERM=dumb makes a prompt that this guard must not reach answer from
	// the empty reader. A drawn form would wait for a window instead.
	h.env["TERM"] = "dumb"

	skipped := h.run("website-token", "rotate")
	require.Equal(t, 1, skipped.code)
	require.Contains(t, decodeError(t, skipped.stdout).Error.Message, "--yes wasn't set")
	require.Empty(t, cal.requests())

	yes := h.run("--yes", "website-token", "rotate")
	require.Equal(t, 0, yes.code, yes.stdout)
	require.JSONEq(t, string(golden(t, "api_token_rotated.json")), string(decodeEnvelope(t, yes.stdout).Data))
	require.Equal(t, "Rotated the website token.", decodeEnvelope(t, yes.stdout).Summary)
	require.Contains(t, yes.stderr, "Update the church website now.")
	require.Equal(t, 1, countMethod(cal, "POST", "/api_token"))
	token := "0000000000000000000000000000000000000000000000000000000000000000"
	require.Equal(t, 1, strings.Count(yes.stdout, token))
	require.Zero(t, strings.Count(yes.stderr, token))

	h.inTTY = true
	h.errTTY = true
	h.env["TERM"] = "dumb"
	h.env["NO_COLOR"] = "1"
	h.stdin = strings.NewReader("n\n")
	no := h.run("website-token", "rotate")
	require.Equal(t, 0, no.code, no.stderr)
	require.Contains(t, no.stdout, `"rotated": false`)
	require.Equal(t, "The website token wasn't changed.", decodeEnvelope(t, no.stdout).Summary)
	require.Equal(t, 1, countMethod(cal, "POST", "/api_token"))

	h.stdin = strings.NewReader("\x1b")
	h.env["ACCESSIBLE"] = "1"
	esc := h.run("website-token", "rotate")
	require.Equal(t, 130, esc.code, "stdout: %s\nstderr: %s", esc.stdout, esc.stderr)
	require.Empty(t, esc.stdout)
	require.Contains(t, esc.stderr, "Canceled. The website token wasn't changed.")
	require.Equal(t, 1, countMethod(cal, "POST", "/api_token"))
}

func TestWebsiteTokenNone(t *testing.T) {
	cal := newFakeCalendar(t)
	installWebsiteToken(t, cal)
	cal.route("GET /api_token", cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"exists":false,"description":null,"last_used_at":null,"created_at":null}`))
	}))
	h := eventsHarness(t, cal)
	cacheZone(t, h, "America/Chicago")

	r := h.run("website-token", "show")

	require.Equal(t, 0, r.code, r.stdout)
	require.Equal(t, "No website token.", decodeEnvelope(t, r.stdout).Summary)
	require.Contains(t, string(decodeEnvelope(t, r.stdout).Data), `"exists": false`)
}

func TestWebsiteTokenRotateSignals(t *testing.T) {
	tests := []struct {
		name string
		stop func(*harness)
		code int
	}{
		{"Ctrl-C", func(h *harness) { h.interrupt = canceledContext }, 130},
		{"SIGTERM", func(h *harness) { h.interrupt = terminatedContext }, 143},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cal := newFakeCalendar(t)
			installWebsiteToken(t, cal)
			h := eventsHarness(t, cal)
			cacheZone(t, h, "America/Chicago")
			h.inTTY = true
			h.errTTY = true
			h.env["NO_COLOR"] = "1"
			h.stdin = strings.NewReader("y\n")
			tt.stop(h)

			r := h.run("website-token", "rotate")

			require.Equal(t, tt.code, r.code, "stdout: %s\nstderr: %s", r.stdout, r.stderr)
			require.Empty(t, r.stdout)
			require.Contains(t, r.stderr, "Canceled. The website token wasn't changed.")
			require.NotContains(t, r.stderr, "Nothing was deleted")
			require.Empty(t, cal.requests())
		})
	}
}

// TestWebsiteTokenForbidden pins what a refused website-token show or rotate
// says, in the JSON envelope and on a terminal. The website token is admin
// only: the calendar answers {"error":"admin_only"}, older calendars
// {"error":"forbidden"}, and a proxy may send another body, HTML, or
// nothing. Any 403 there other than read_only_token says so, with exit 4
// and the code "forbidden". A read-only token keeps its own message and
// hint, and a 401 or a 404 is unchanged.
func TestWebsiteTokenForbidden(t *testing.T) {
	const (
		adminOnly     = "the website token is admin only"
		adminOnlyHint = "Ask a calendar admin to show or rotate it. `pcal login` won't change that."
		readOnlyHint  = "Run `pcal login` (without --read-only) for a token that can make changes."
	)
	show := []string{"website-token", "show"}
	rotate := []string{"--yes", "website-token", "rotate"}
	tests := []struct {
		name     string
		args     []string
		status   int
		body     string
		wantCode string
		wantExit int
		wantMsg  string
		wantHint string
	}{
		{"member shows", show, http.StatusForbidden, string(golden(t, "error_admin_only.json")), "forbidden", 4, adminOnly, adminOnlyHint},
		{"member rotates", rotate, http.StatusForbidden, string(golden(t, "error_admin_only.json")), "forbidden", 4, adminOnly, adminOnlyHint},
		{"member shows, older calendar", show, http.StatusForbidden, string(golden(t, "error_forbidden.json")), "forbidden", 4, adminOnly, adminOnlyHint},
		{"member rotates, older calendar", rotate, http.StatusForbidden, string(golden(t, "error_forbidden.json")), "forbidden", 4, adminOnly, adminOnlyHint},
		{"another 403 body", show, http.StatusForbidden, `{"error":"not_allowed"}`, "forbidden", 4, adminOnly, adminOnlyHint},
		{"an unknown 403 string on rotate", rotate, http.StatusForbidden, `{"error":"nope"}`, "forbidden", 4, adminOnly, adminOnlyHint},
		{"a 403 with an empty body", rotate, http.StatusForbidden, "", "forbidden", 4, adminOnly, adminOnlyHint},
		{"a 403 from a proxy, not JSON", show, http.StatusForbidden, "<html><body>403 Forbidden</body></html>", "forbidden", 4, adminOnly, adminOnlyHint},
		{"read-only token rotates", rotate, http.StatusForbidden, string(golden(t, "error_read_only_token.json")), "forbidden", 4, "token is read-only", readOnlyHint},
		{"401 on show", show, http.StatusUnauthorized, string(golden(t, "error_unauthorized.json")), "auth_required", 3, "unauthorized", "Run `pcal login`."},
		{"404 on rotate", rotate, http.StatusNotFound, string(golden(t, "error_not_found.json")), "not_found", 2, "not_found", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cal := newFakeCalendar(t)
			deny := cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			})
			cal.route("GET /api_token", deny)
			cal.route("POST /api_token", deny)
			h := eventsHarness(t, cal)
			cacheZone(t, h, "America/Chicago")

			r := h.run(tt.args...)

			require.Equal(t, tt.wantExit, r.code, r.stdout)
			env := decodeError(t, r.stdout)
			require.Equal(t, tt.wantCode, env.Error.Code)
			require.Equal(t, tt.wantMsg, env.Error.Message)
			require.Equal(t, tt.wantHint, env.Error.Hint)
			require.Empty(t, r.stderr)

			h.outTTY = true
			h.env["NO_COLOR"] = "1"
			human := h.run(tt.args...)

			want := "Error: " + tt.wantMsg + "\n"
			if tt.wantHint != "" {
				want += tt.wantHint + "\n"
			}
			require.Equal(t, tt.wantExit, human.code, human.stderr)
			require.Empty(t, human.stdout)
			require.Equal(t, want, human.stderr)
		})
	}
}

// TestWebsiteTokenChecksPermissionBeforeRole serves /api_token the way the
// calendar checks a member: the token's permission first (a read token's
// non-GET is read_only_token), then the role (admin_only). So a member's
// show gets "admin only" with either permission, and so does rotate with a
// write token, but rotate with a read token gets "token is read-only".
func TestWebsiteTokenChecksPermissionBeforeRole(t *testing.T) {
	const (
		readToken     = "pcal_read"
		adminOnly     = "the website token is admin only"
		adminOnlyHint = "Ask a calendar admin to show or rotate it. `pcal login` won't change that."
		readOnlyHint  = "Run `pcal login` (without --read-only) for a token that can make changes."
	)
	tests := []struct {
		name     string
		token    string
		args     []string
		wantMsg  string
		wantHint string
	}{
		{"member shows with a read token", readToken, []string{"website-token", "show"}, adminOnly, adminOnlyHint},
		{"member shows with a write token", goodToken, []string{"website-token", "show"}, adminOnly, adminOnlyHint},
		{"member rotates with a write token", goodToken, []string{"--yes", "website-token", "rotate"}, adminOnly, adminOnlyHint},
		{"member rotates with a read token", readToken, []string{"--yes", "website-token", "rotate"}, "token is read-only", readOnlyHint},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cal := newFakeCalendar(t)
			member := cal.withToken([]string{goodToken, readToken}, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet && r.Header.Get("Authorization") == "Bearer "+readToken {
					cal.serve(w, http.StatusForbidden, "error_read_only_token.json")
					return
				}
				cal.serve(w, http.StatusForbidden, "error_admin_only.json")
			})
			cal.route("GET /api_token", member)
			cal.route("POST /api_token", member)
			h := eventsHarness(t, cal)
			h.env["PCAL_TOKEN"] = tt.token
			cacheZone(t, h, "America/Chicago")

			r := h.run(tt.args...)

			require.Equal(t, 4, r.code, r.stdout)
			env := decodeError(t, r.stdout)
			require.Equal(t, "forbidden", env.Error.Code)
			require.Equal(t, tt.wantMsg, env.Error.Message)
			require.Equal(t, tt.wantHint, env.Error.Hint)
			require.Len(t, cal.requests(), 1)
		})
	}
}

// TestAdminOnlyElsewhereKeepsTheRoleHint: the calendar sends admin_only
// for tokens only on /api_token, but if another command gets it, the
// message says what was refused, with the generic role hint (exit 4, code
// "forbidden"), not the raw string.
func TestAdminOnlyElsewhereKeepsTheRoleHint(t *testing.T) {
	const roleHint = "Ask a calendar admin: your role doesn't allow this, and `pcal login` won't change that."
	cal := newFakeCalendar(t)
	installTags(t, cal, golden(t, "tags.json"))
	cal.route("POST /tags", cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
		cal.serve(w, http.StatusForbidden, "error_admin_only.json")
	}))
	h := tagsHarness(t, cal)

	r := h.run("tags", "create", "Missions")

	require.Equal(t, 4, r.code, r.stdout)
	env := decodeError(t, r.stdout)
	require.Equal(t, "forbidden", env.Error.Code)
	require.Equal(t, "only a calendar admin can do this", env.Error.Message)
	require.Equal(t, roleHint, env.Error.Hint)

	h.outTTY = true
	h.env["NO_COLOR"] = "1"
	human := h.run("tags", "create", "Missions")

	require.Equal(t, 4, human.code, human.stderr)
	require.Equal(t, "Error: only a calendar admin can do this\n"+roleHint+"\n", human.stderr)
}

// TestForbiddenElsewhereKeepsTheRoleHint: only the website token says
// "admin only". A role 403 from any other command keeps the server's
// message and the generic hint.
func TestForbiddenElsewhereKeepsTheRoleHint(t *testing.T) {
	const roleHint = "Ask a calendar admin: your role doesn't allow this, and `pcal login` won't change that."
	cal := newFakeCalendar(t)
	installTags(t, cal, golden(t, "tags.json"))
	cal.route("POST /tags", cal.withToken([]string{goodToken}, func(w http.ResponseWriter, _ *http.Request) {
		cal.serve(w, http.StatusForbidden, "error_forbidden.json")
	}))
	h := tagsHarness(t, cal)

	r := h.run("tags", "create", "Missions")

	require.Equal(t, 4, r.code, r.stdout)
	env := decodeError(t, r.stdout)
	require.Equal(t, "forbidden", env.Error.Code)
	require.Equal(t, "forbidden", env.Error.Message)
	require.Equal(t, roleHint, env.Error.Hint)

	h.outTTY = true
	h.env["NO_COLOR"] = "1"
	human := h.run("tags", "create", "Missions")

	require.Equal(t, 4, human.code, human.stderr)
	require.Equal(t, "Error: forbidden\n"+roleHint+"\n", human.stderr)
}
