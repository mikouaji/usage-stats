# Usage Stats. Run `make` for the binary, `make help` for the rest.

BIN := bin/usage-stats
APP_ID := local.usagestats.UsageStats
VERSION ?= dev
SHARE := $(HOME)/.local/share
GOBUILD := CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-w -s"

.PHONY: build run test nested icon screenshots install release help

build: ## Builds bin/usage-stats
	$(GOBUILD) -o $(BIN) .

run: build ## Builds and starts the app (USAGE_STATS_FAKE=1 for sample data)
	./$(BIN)

test: ## Checks the code and runs the tests
	go vet ./...
	go test ./...

nested: build ## Runs every end-to-end check in a headless KWin
	for s in look desktops tray menu tooltip offscreen scale; do test/nested/run.sh $$s || exit 1; done

icon: ## Redraws build/appicon.png
	go run ./tools/genicon

screenshots: build ## Retakes docs/screenshots/*.png with sample data in a headless KWin
	out=$$(test/nested/run.sh screens | sed -n 's/^logs: //p'); \
	for f in "$$out"/readme-*.png; do cp "$$f" "docs/screenshots/$$(basename "$$f" | sed 's/^readme-//')"; done; \
	rm -rf "$$(dirname "$$out")"
	ls -l docs/screenshots

install: build ## Installs the app for the current user, with a launcher entry
	mkdir -p ~/.local/bin $(SHARE)/applications $(SHARE)/icons/hicolor/512x512/apps
	install -m 755 $(BIN) ~/.local/bin/usage-stats
	install -m 644 build/appicon.png $(SHARE)/icons/hicolor/512x512/apps/usage-stats.png
	printf '%s\n' '[Desktop Entry]' Type=Application 'Name=Usage Stats' \
		'Comment=Usage limits and resets for Claude Code and OpenCode' \
		'Exec=$(HOME)/.local/bin/usage-stats' Icon=usage-stats 'Categories=Development;Utility;' \
		StartupWMClass=$(APP_ID) Terminal=false > $(SHARE)/applications/$(APP_ID).desktop
	update-desktop-database $(SHARE)/applications 2>/dev/null || true

release: ## Builds dist/usage-stats-<version>-linux-{amd64,arm64}.tar.gz (VERSION=x.y.z)
	rm -rf dist && mkdir -p dist
	for arch in amd64 arm64; do \
		GOARCH=$$arch $(GOBUILD) -o dist/$$arch/usage-stats . && \
		cp build/appicon.png LICENSE README.md llms.txt dist/$$arch/ && \
		tar -C dist/$$arch -czf dist/usage-stats-$(VERSION)-linux-$$arch.tar.gz usage-stats appicon.png LICENSE README.md llms.txt || exit 1; \
	done
	cd dist && sha256sum *.tar.gz > SHA256SUMS

help: ## Shows this list
	@sed -n 's/^\([a-z]*\):.*## /\1\t/p' $(MAKEFILE_LIST)
