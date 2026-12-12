export PATH := /usr/local/go/bin:$(PATH)
# The version number is for people: it lives in the VERSION file and is raised with BUMP on release. The build number lets devices compare which build is newer and is generated automatically from the UTC time.
# Computed once: neither number changes within one build
VERSION := $(or $(VERSION),$(shell tr -d '[:space:]' < VERSION))
BUILD   := $(or $(BUILD),$(shell date -u +%Y%m%d%H%M))
LDFLAGS := -s -w -X yesnas/internal/update.Version=$(VERSION) -X yesnas/internal/update.Build=$(BUILD)
UNIT    := yesnas-web.service

.PHONY: build web test setup db deploy logs reset-login package release publish

build: web ## Build the web UI and the program
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/yesnas.new ./cmd/yesnas
	mv bin/yesnas.new bin/yesnas
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/yesnas-helper ./cmd/yesnas-helper

web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	touch $@

test:
	go vet ./...
	mkdir -p $(HOME)/.cache/yesnas-test
	GOTMPDIR=$(HOME)/.cache/yesnas-test go test -race ./...

setup: .env ## First run: generate the config (run make db first to install the database)

.env:
	@umask 077; \
	printf 'DATABASE_URL="postgres:///yesnas?host=/var/run/postgresql&sslmode=disable"\nYESNAS_ADDR=:8088\n' > .env

db: ## Install PostgreSQL locally, connecting as the current user without a password (needs sudo, once only)
	sudo apt install -y postgresql
	sudo -u postgres createuser $$USER || true
	sudo -u postgres createdb -O $$USER yesnas || true

deploy: build ## Build and restart the service
	install -Dm644 deploy/$(UNIT) ~/.config/systemd/user/$(UNIT)
	systemctl --user daemon-reload
	systemctl --user enable $(UNIT)
	systemctl --user restart $(UNIT)

reset-login: ## For a forgotten password: remove the admin, and create it again the next time the web UI is opened
	set -a; . ./.env; bin/yesnas reset-login
	systemctl --user restart $(UNIT)

logs:
	journalctl --user -u $(UNIT) -f

package: build ## Pack the install package for online upgrade, bin/yesnas-<version>-linux-amd64.tar.gz
	@[ "$$(bin/yesnas version)" = "$(BUILD)" ] || { echo "Build number mismatch"; exit 1; }
	tar -C bin -czf bin/yesnas-$(VERSION)-linux-amd64.tar.gz yesnas yesnas-helper
	@echo "bin/yesnas-$(VERSION)-linux-amd64.tar.gz  build $(BUILD)"

# Publish to the release center (up.yuzbit.com): make release BUMP=patch NOTES=notes.txt
#   BUMP=patch for fixes 1.0.0 → 1.0.1; minor for new features → 1.1.0; major for big changes → 2.0.0
#   CHANNEL=beta publishes a beta first. The VERSION file is changed only after a successful release.
# First create a token under Settings in the release center and save it to ~/.releases/token; save the server address to ~/.releases/server
CHANNEL ?= stable
release: ## Bump the version, build and publish; devices receive it within 6 hours
	@next=$$(deploy/bump "$(BUMP)") && \
	$(MAKE) --no-print-directory publish VERSION=$$next && \
	echo $$next > VERSION && echo "VERSION changed to $$next"

publish: package
	deploy/release yesnas $(VERSION) $(BUILD) -c $(CHANNEL) $(if $(NOTES),-n $(NOTES)) linux-amd64=bin/yesnas-$(VERSION)-linux-amd64.tar.gz
