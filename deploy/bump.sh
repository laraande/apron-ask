#!/bin/sh
# Sets the commits in deploy/sources.env to the heads of the sources' main
# branches, and says what changed. Commit the file and publish a new
# version of apron-ask to put them in an image.
set -eu
cd "$(dirname "$0")/.."
. deploy/sources.env

head_of() { GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 git ls-remote "$1" HEAD | cut -f1; }
set_ref() {
    new=$(head_of "$2")
    echo "$new" | grep -Eq '^[0-9a-f]{40}$' || { echo "could not read the head of $2" >&2; exit 1; }
    if [ "$new" = "$3" ]; then
        echo "$1 is at the head already: $3"
        return
    fi
    sed "s/^$1=.*/$1=$new/" deploy/sources.env > deploy/sources.env.new && mv deploy/sources.env.new deploy/sources.env
    echo "$1: $3 -> $new"
}
set_ref TUI_REF "$TUI_REPO" "$TUI_REF"
set_ref SERVER_REF "$SERVER_REPO" "$SERVER_REF"
