---
name: pcal
description: |
  Use the pcal CLI for the Promise Church calendar: events, tags, RSVPs,
  images, personal access tokens, and the website token. Prefer this skill
  whenever a task is about that calendar.
---

# pcal

pcal talks to the Promise Church calendar. People see tables. Scripts see a JSON envelope. Do not put a token in an argument or in a shell command that would land in history. Use `PCAL_TOKEN` or `pcal login --with-token`, which reads stdin.

## How to call it

- Pass `--json` when you need the envelope, or `--jq` to filter it. `--jq` implies `--json`. Do not pipe pcal to an external `jq`.
- `--quiet` prints only `data`.
- A list command accepts `--csv`. A cell that starts with `=`, `+`, `-`, or `@` is prefixed with `'`. Control characters in a cell are shown as escapes, in a pipe and in a terminal.
- Human dates and times are in the calendar's time zone. JSON keeps the server's values.
- pcal asks before a delete, a revoke, or rotating the website token. The question opens on No. Pass `--yes` to skip it. Esc cancels (exit 130) and changes nothing.

## IDs

- An event argument accepts a UUID, an exact title, or a unique title prefix. An exact title wins over a prefix. Several matches is exit 8. Events outside today−1 year through today+2 years need the UUID. A series also stops after 365 occurrences from its start, so an old daily series needs the UUID.
- `tags update` and `tags delete` take an ID or a name: exact case, then a unique case-insensitive match. Two names that differ only by case is exit 8. No match is exit 2.
- `rsvps delete` takes the RSVP's ID, not the person's name. `tokens revoke` takes the token's ID, not its description.
- `--tag` takes tag names and resolves them to IDs.

## Who you are

`pcal whoami --json` returns `id`, `name`, `email_address`, `role`, `permission`, and `time_zone`. `role` is the person's (`admin` or `member`). `permission` is the token's (`read` or `write`). `pcal login --json` returns the same object. A calendar from before roles sends no role, and then `role` is left out.

`pcal auth status --json` returns `url`, `name`, `email_address`, `role`, `permission`, `store`, and `source`. It asks the calendar each time, as `whoami` does, so `role` is current. A calendar from before roles sends no role, and then `role` is left out. `store` is where the token is kept (`keyring`, `file`, or `env`). `source` is how pcal got it (`browser`, `imported`, or `env`).

The website token is admin only. Check `permission` as well as `role` first, because the calendar checks the token's permission before the role. `website-token rotate` with a `read` token exits 4 with code `forbidden` and the message `token is read-only`, for an admin or a member. `pcal login` without `--read-only` fixes that part: an admin can then rotate. For a member, `website-token show` (with either permission) and `rotate` with a `write` token exit 4 with code `forbidden` and the message `the website token is admin only`. Do not retry that one or run `pcal login` again. The calendar's 403 body says `admin_only` there (older calendars say `forbidden`); pcal prints the same message for both. Any other command refused as admin only exits 4 with code `forbidden`: the message is `only a calendar admin can do this` when the calendar answers `admin_only`, but an older calendar's `forbidden` stays `forbidden`.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | OK, including a confirmation answered No |
| 1 | Usage, 400, or 422 |
| 2 | Not found |
| 3 | Not logged in, or the token was rejected |
| 4 | Forbidden: a read-only token, or the person's role doesn't allow it (the website token is admin only). Only the read-only case is fixed by `pcal login` |
| 5 | Rate limited |
| 6 | Network |
| 7 | Server or unexpected error |
| 8 | Ambiguous name or title |
| 130 | Canceled with Esc or Ctrl-C |
| 143 | Stopped by SIGTERM |

With `--json`, the error envelope goes to stdout. A human terminal or `--csv` writes the error to stderr. Exits 130 and 143 print one line on stderr and no envelope.

## Commands

```
pcal login [--read-only] [--remote]
pcal whoami
pcal auth status
pcal events list [--from D --to D --tag NAME --search Q]
pcal events show EVENT
pcal events create --title T --date D [--start 6pm --end 7:30pm --repeat "weekly on sun"]
pcal events update EVENT [--date D --start 10am]
pcal events delete EVENT [--yes]
pcal tags list
pcal tags create NAME [--color #RRGGBB]
pcal rsvps list EVENT [--date D]
pcal rsvps add EVENT --name N --email E [--date D]
pcal tokens list
pcal tokens revoke ID [--yes]
pcal website-token show
pcal website-token rotate [--yes]
pcal version
```
