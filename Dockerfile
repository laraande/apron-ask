# syntax=docker/dockerfile:1

# The image holds the bot and, each at one commit, the docs and code it
# answers about, so it needs no git access when it runs.
#
# An image that is published does not change, and one version of apron-ask
# is one image. Everything that goes into it is fixed by this repository at
# a commit: the sources at the commits deploy/sources.env names, the Go
# modules of go.sum, and the base images below by digest. Newer docs and
# code come in with a new version of apron-ask, never under an old name.
# deploy/build.sh builds it and names it after the version.
#
# Run it with a read-only root filesystem and a volume for its state:
#
#   docker run --read-only -v apron-ask-state:/var/lib/apron-ask \
#     -e APRON_URL -e APRON_TOKEN -e ANTHROPIC_API_KEY -e APRON_ASK_ROOM -e APRON_ASK_ALLOW <image>

# golang:1.27.5 and gcr.io/distroless/static-debian12:nonroot, as they were
# on 2026-12-30, for every platform they have. To move to a newer one, put
# its digest here: `skopeo inspect --raw docker://<name>:<tag> | sha256sum`.
ARG GO_IMAGE=docker.io/library/golang@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a
ARG RUN_IMAGE=gcr.io/distroless/static-debian12@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /out/apron-ask ./cmd/apron-ask
# The state folder, from which a volume mounted over it takes its owner.
RUN mkdir /out/state

# The sources, each at the commit deploy/sources.env names: a branch would
# make two builds of one version differ.
FROM ${GO_IMAGE} AS sources
WORKDIR /srv/sources
COPY deploy/sources.env /tmp/sources.env
RUN set -eu; \
    . /tmp/sources.env; \
    fetch() { \
        echo "$3" | grep -Eq '^[0-9a-f]{40}$' || { echo "$1: \"$3\" is not a commit: give the 40 characters of one" >&2; exit 1; }; \
        git init -q "$1"; \
        git -C "$1" remote add origin "$2"; \
        git -C "$1" fetch -q --depth 1 origin "$3"; \
        git -C "$1" checkout -q --detach FETCH_HEAD; \
        git -C "$1" submodule update -q --init --depth 1; \
        echo "$1 at $(git -C "$1" rev-parse HEAD)"; \
    }; \
    fetch apron-tui "$TUI_REPO" "${TUI_REF:-}"; \
    fetch apron-server-go "$SERVER_REPO" "${SERVER_REF:-}"

FROM ${RUN_IMAGE}
LABEL org.opencontainers.image.title="apron-ask"
COPY --from=build /out/apron-ask /usr/local/bin/apron-ask
COPY --from=sources /srv/sources /srv/sources
COPY deploy/container.toml /etc/apron-ask/config.toml
COPY --from=build --chown=nonroot:nonroot /out/state /var/lib/apron-ask
USER nonroot
VOLUME /var/lib/apron-ask
ENTRYPOINT ["/usr/local/bin/apron-ask", "-config", "/etc/apron-ask/config.toml"]
