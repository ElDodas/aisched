.PHONY: build test vet check fmt

BUILD_INFO := github.com/eldodas/aisched/internal/buildinfo
BUILD_COMMIT = $(shell git rev-parse --short HEAD 2>/dev/null || printf '%s' dev)
BUILD_DATE = $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
BUILD_TREE = $(shell if status=$$(git status --porcelain 2>/dev/null); then if [ -n "$$status" ]; then printf '%s' dirty; else printf '%s' clean; fi; else printf '%s' unknown; fi)
BUILD_LDFLAGS = -X $(BUILD_INFO).commit=$(BUILD_COMMIT) -X $(BUILD_INFO).buildDate=$(BUILD_DATE) -X $(BUILD_INFO).tree=$(BUILD_TREE)

build:
	CGO_ENABLED=0 go build -ldflags "$(BUILD_LDFLAGS)" ./...

test:
	go test -coverprofile=coverage.out ./...

vet:
	go vet ./...

check: build test vet

fmt:
	gofmt -w api cmd internal

.PHONY: install install-agents uninstall-agents warn-serve-restart

AGENTS := $(HOME)/Library/LaunchAgents
DISABLED := $(HOME)/.local/share/aisched/disabled-agents

# Compila e instala el binario en ~/.local/bin.
install:
	mkdir -p $(HOME)/.local/bin
	CGO_ENABLED=0 go build -ldflags "$(BUILD_LDFLAGS)" -o $(HOME)/.local/bin/aisched ./cmd/aisched
	@$(MAKE) --no-print-directory warn-serve-restart

warn-serve-restart:
	@printf '%s\n' 'If aisched serve is running, it still uses the previous build. Restart it to load the new build.' \
		'For the launchd agent, run: launchctl kickstart -k "gui/$$(id -u)/local.aisched.serve"'

# Activa los avisos cada 15 min y la web al iniciar sesión.
install-agents: install
	mkdir -p $(AGENTS) $(HOME)/.local/share/aisched
	for a in notify serve; do \
		sed 's|__HOME__|$(HOME)|g' deploy/launchd/local.aisched.$$a.plist > $(AGENTS)/local.aisched.$$a.plist; \
		launchctl bootout gui/$$(id -u)/local.aisched.$$a 2>/dev/null || true; \
		launchctl bootstrap gui/$$(id -u) $(AGENTS)/local.aisched.$$a.plist; \
	done

# Desactiva los agentes. No borra nada: los mueve a ~/.local/share/aisched/disabled-agents.
uninstall-agents:
	mkdir -p $(DISABLED)
	for a in notify serve; do \
		launchctl bootout gui/$$(id -u)/local.aisched.$$a 2>/dev/null || true; \
		if [ -f $(AGENTS)/local.aisched.$$a.plist ]; then mv $(AGENTS)/local.aisched.$$a.plist $(DISABLED)/; fi; \
	done

.PHONY: app icon install-app
APPNAME := Planificador Cuotas IA
APP := build/$(APPNAME).app

# App nativa de barra de menús (Swift, sin dependencias externas). ADR-005.
app: icon
	mkdir -p "$(APP)/Contents/MacOS" "$(APP)/Contents/Resources"
	cp desktop/macos/Info.plist "$(APP)/Contents/Info.plist"
	cp build/aisched.icns "$(APP)/Contents/Resources/aisched.icns"
	swiftc -O -swift-version 5 -framework AppKit -framework SwiftUI -framework WebKit \
		desktop/macos/main.swift -o "$(APP)/Contents/MacOS/aisched-app"
	codesign --force --sign - "$(APP)"

# Icono de la aplicación, generado en la compilación.
icon:
	mkdir -p build
	swiftc -O desktop/macos/makeicon.swift -o build/makeicon
	./build/makeicon build/aisched.iconset
	iconutil -c icns build/aisched.iconset -o build/aisched.icns

# Instala la app en ~/Applications y la abre al iniciar sesión.
install-app: install app
	mkdir -p $(HOME)/Applications $(AGENTS) $(DISABLED)
	for old in "$(HOME)/Applications/aisched.app" "$(HOME)/Applications/$(APPNAME).app"; do \
		if [ -d "$$old" ]; then mv "$$old" "$(DISABLED)/$$(basename "$$old").old-$$(date +%s)"; fi; \
	done
	cp -R "$(APP)" "$(HOME)/Applications/$(APPNAME).app"
	sed 's|__HOME__|$(HOME)|g' deploy/launchd/local.aisched.app.plist > $(AGENTS)/local.aisched.app.plist
	launchctl bootout gui/$$(id -u)/local.aisched.app 2>/dev/null || true
	launchctl bootstrap gui/$$(id -u) $(AGENTS)/local.aisched.app.plist
