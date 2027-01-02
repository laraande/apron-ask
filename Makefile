# Everyday commands for working on apron-ask: `make help` lists them.
#
# Anything with more to it than one command is in scripts/dev.py, which
# starts every program from a list of arguments and never through a shell.
# Its settings are listed at its top, and can be given here:
# `make start APRON_ASK_ROOM=help`, or kept in a deployment's file and named:
# `make restart DEPLOY=demo`. What asks the model reads ANTHROPIC_API_KEY
# from the environment of the make command.

DEV := python3 -I -B scripts/dev.py

# Passed to the bot's commands: `make trace ARGS="--full 1798690648237"`,
# and the same for `make ctrace`.
ARGS ?=

# The questions to ask again: `make eval ONLY="2.0 be released"` asks those
# that have this text in them, and no others.
ONLY ?=

# `make eval` counts what the evals of a branch cost and asks nothing more
# at 50 cents. The owner raises that: `make eval EVAL_MAX=1`.
EVAL_MAX ?=

# The version to make: `make release VERSION=v0.2.0`.
VERSION ?=

.DEFAULT_GOAL := help
.PHONY: help check test vuln build server run tokens eval trace image smoke start foreground stop restart renew logs status ctrace bump ready release

help: ## List these commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "  make %-11s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)
	@echo
	@echo "From source, in two terminals:  make server   then   make run"
	@echo "As a container:                 make start, make logs, make ctrace, make stop"
	@echo "One of several containers:      the same with DEPLOY=<name>"
	@echo "A new version:                  make bump, merge, then make release VERSION=v0.2.0"

# The code.

check: ## What CI checks of the code: gofmt, go vet, go test -race, the script's tests
	@$(DEV) check

test: ## The tests alone: no network, and they cost nothing
	go test ./...

vuln: ## govulncheck, as CI runs it
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

build: ## Build ./apron-ask
	go build -o apron-ask ./cmd/apron-ask

# From source, against a server on this machine.

server: ## Run a local aprond in this terminal; it writes the bot's token
	@$(DEV) server

run: ## Run the bot in this terminal, from source
	@$(DEV) bot

tokens: ## Measure the fixed part of every prompt, and its price
	@$(DEV) bot tokens

eval: ## Ask the questions of eval/apron.toml, or those with ONLY in them; a few cents, up to EVAL_MAX a branch
	@$(DEV) bot eval $(ARGS)

trace: ## List the answers of the bot run from source, or print one (ARGS)
	@$(DEV) bot trace $(ARGS)

# As a container.

image: ## Build the image of this tree and print its name
	@$(DEV) image

smoke: ## Build the image and check it as CI does
	@$(DEV) smoke

start: ## Build the image and start it as a container in the background
	@$(DEV) start

foreground: ## Build the image and run it in this terminal, until Ctrl-C
	@$(DEV) foreground

stop: ## Stop the container; its state is kept
	@$(DEV) stop

restart: ## Stop the container, build, and start it again
	@$(DEV) restart

renew: ## Get the bot a new token with its renewal key, and restart the container with it
	@$(DEV) renew

logs: ## Follow the container's log (Ctrl-C leaves it running)
	@$(DEV) logs

status: ## Say whether the container runs, and from which image
	@$(DEV) status

ctrace: ## List the container's answers, or print one (ARGS)
	@$(DEV) ctrace $(ARGS)

# A new version.

bump: ## Move deploy/sources.env to the newest docs and code
	@deploy/bump.sh

ready: ## Say whether main can be released as VERSION; changes nothing
	@$(DEV) ready $(VERSION)

release: ## Tag main as VERSION, signed, push the tag, build and check the image
	@$(DEV) release $(VERSION)
