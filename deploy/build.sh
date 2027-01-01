#!/bin/sh
# Builds the image of this version of apron-ask and prints its name. It
# publishes nothing.
#
# The image is named after the version: the tag on the commit, such as
# apron-ask:v0.3.0, or the commit where it has no tag. Everything in the
# image is fixed by that commit (see the Dockerfile), so a name always
# means the same image, and newer docs and code are a new version:
# deploy/bump.sh, commit, tag, build.
#
# A working tree with changes that are not committed is built as
# apron-ask:dev, to try here: that name is not one to publish.
set -eu
cd "$(dirname "$0")/.."

engine=${ENGINE:-}
if [ -z "$engine" ]; then
    engine=docker
    docker info >/dev/null 2>&1 || engine=podman
fi

. deploy/sources.env
for commit in "$TUI_REF" "$SERVER_REF"; do
    echo "$commit" | grep -Eq '^[0-9a-f]{40}$' || { echo "deploy/sources.env: \"$commit\" is not a commit" >&2; exit 1; }
done

if revision=$(git rev-parse --verify -q HEAD) && [ -z "$(git status --porcelain)" ]; then
    version=$(git describe --tags --exact-match 2>/dev/null || git rev-parse --short=12 HEAD)
else
    revision=uncommitted
    version=dev
    echo "the working tree has changes that are not committed: building apron-ask:dev, which is not for publishing" >&2
fi

# A version with a tag says what is new in it where it first runs.
case $version in
v[0-9]*)
    grep -qx "## $version" cmd/apron-ask/CHANGES.md 2>/dev/null ||
        echo "cmd/apron-ask/CHANGES.md has no part for $version: the bot will say its version without what is new" >&2
    ;;
esac

"$engine" build -q -t "apron-ask:$version" \
    --build-arg VERSION="$version" \
    --label org.opencontainers.image.version="$version" \
    --label org.opencontainers.image.revision="$revision" \
    --label chat.apron.ask.source.apron-tui="$TUI_REF" \
    --label chat.apron.ask.source.apron-server-go="$SERVER_REF" . >/dev/null
echo "apron-ask:$version"
