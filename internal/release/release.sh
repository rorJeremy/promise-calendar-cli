#!/bin/sh
# Release a new version of pcal: check it, smoke-test it against the
# production calendar, then tag it. release.yml publishes the tag.
#
#   VERSION=0.2.1 IMAGE=~/Pictures/test.png sh internal/release/release.sh
#
# IMAGE is any real image, 10 MB or smaller. Merge everything the release
# needs into main on GitHub first. Nothing is tagged until you type the tag.
#
# If a smoke-test step fails, delete the draft event it printed the ID of:
#   bin/pcal events delete ID --yes
#
# If the release run fails uploading the cask, HOMEBREW_TAP_TOKEN has
# expired. Make a fine-grained token with Contents read and write on
# rorJeremy/homebrew-tap only, and run this, which asks for it:
#   gh secret set HOMEBREW_TAP_TOKEN --repo rorJeremy/promise-calendar-cli
#
# A prerelease such as 0.3.0-rc.1 doesn't update the cask, so the Homebrew
# check stops the script there. Run the `mise use` line by hand.
set -eu
unset CDPATH # with it set, cd can print a path into $(…)

stop() {
	echo "$1" >&2
	exit 1
}

# The whole script is in a function, so sh has read all of it before
# `git checkout` can replace this file.
release() {
	: "${VERSION:?set it to the new version, such as 0.2.1}"
	: "${IMAGE:?set it to a real image, 10 MB or smaller}"
	case "$VERSION" in v*) stop "VERSION starts with v; leave the v off" ;; esac
	[ -f "$IMAGE" ] || stop "no image at $IMAGE"
	[ -z "${PCAL_TOKEN+x}" ] || stop "PCAL_TOKEN is set; unset it, so the smoke test logs in as you would"
	[ -z "${PCAL_URL+x}" ] || stop "PCAL_URL is set; unset it, so the smoke test uses the production calendar"

	# Work in the repo this script is in, wherever it was started from.
	IMAGE="$(cd "$(dirname "$IMAGE")" && pwd)/$(basename "$IMAGE")"
	cd "$(dirname "$0")/../.."
	REPO=rorJeremy/promise-calendar-cli
	for url in "$(git remote get-url origin)" "$(git remote get-url --push origin)"; do
		url=${url%/}
		case "${url%.git}" in
		# A / before the @ (or a ?, or a #) ends the host's name, so the host is another one.
		"https://"*[!A-Za-z0-9._~%:-]*"@github.com/$REPO") url= ;;
		"https://github.com/$REPO" | "https://"*"@github.com/$REPO" | "git@github.com:$REPO" | "ssh://git@github.com/$REPO") ;;
		*) url= ;;
		esac
		[ -n "$url" ] || stop "origin has to be https://github.com/$REPO or git@github.com:$REPO, to fetch and to push"
	done
	[ -t 0 ] || stop "this logs in to production and publishes a release, so a person has to run it, in a terminal"

	TAG="v$VERSION"
	git fetch --tags origin
	git checkout main
	git pull --ff-only origin main
	[ -z "$(git status --porcelain)" ] || stop "the tree isn't clean"
	[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || stop "main has commits that aren't on GitHub"
	if git rev-parse -q --verify "refs/tags/$TAG" >/dev/null; then stop "$TAG already exists"; fi
	mise exec -- make check
	mise exec -- make test-snapshot

	unset PCAL_NO_KEYRING
	mise exec -- go build -o bin/pcal ./cmd/pcal
	bin/pcal login
	bin/pcal whoami
	bin/pcal events list
	ID=$(bin/pcal events create --title "pcal test event (delete me)" --date "next sun" --draft --jq .data.id)
	echo "test event: $ID"
	bin/pcal events update "$ID" --description "pcal smoke update"
	bin/pcal events image set "$ID" "$IMAGE"
	bin/pcal events image rm "$ID"
	bin/pcal events delete "$ID" --yes
	# This login revokes the last one's token, and logout revokes this one's:
	# neither should be left in /my/access_tokens.
	bin/pcal login --read-only
	status=0
	bin/pcal events create --title "pcal read-only must fail" --date "next sun" --draft || status=$?
	[ "$status" -eq 4 ] || stop "read-only create exited $status, want 4"
	bin/pcal logout
	# If login changed, also try this over SSH before typing the tag:
	#   bin/pcal login --remote

	printf 'The smoke test passed. Type %s to tag and publish it: ' "$TAG"
	read -r answer
	[ "$answer" = "$TAG" ] || stop "not tagged"
	git tag -a "$TAG" -m "$TAG"
	git push origin "$TAG"
	# Found by its tag, so this can't watch the previous release's run.
	RUN=
	while [ -z "$RUN" ]; do
		sleep 5
		RUN=$(gh run list --repo "$REPO" --workflow Release --branch "$TAG" --limit 1 --json databaseId --jq '.[0].databaseId // empty')
	done
	gh run watch "$RUN" --repo "$REPO" --exit-status

	brew update
	brew upgrade rorJeremy/tap/pcal
	got=$("$(brew --prefix)/bin/pcal" version --jq .data.version)
	[ "$got" = "$VERSION" ] || stop "Homebrew's pcal is $got, want $VERSION"
	mise use -g "github:$REPO@$VERSION"
	got=$(mise exec "github:$REPO@$VERSION" -- pcal version --jq .data.version)
	[ "$got" = "$VERSION" ] || stop "mise's pcal is $got, want $VERSION"
	echo "$TAG is out. Write its notes: gh release edit $TAG --repo $REPO --notes-file FILE"
}

release
