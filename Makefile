.PHONY: build test vet check fmt

build:
	CGO_ENABLED=0 go build ./...

test:
	go test -coverprofile=coverage.out ./...

vet:
	go vet ./...

check: build test vet

fmt:
	gofmt -w cmd internal

.PHONY: install install-agents uninstall-agents

AGENTS := $(HOME)/Library/LaunchAgents
DISABLED := $(HOME)/.local/share/aisched/disabled-agents

# Compila e instala el binario en ~/.local/bin.
install:
	mkdir -p $(HOME)/.local/bin
	CGO_ENABLED=0 go build -o $(HOME)/.local/bin/aisched ./cmd/aisched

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
APP := build/aisched.app

# App nativa de barra de menús (Swift, sin dependencias externas). ADR-005.
app: icon
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	cp desktop/macos/Info.plist $(APP)/Contents/Info.plist
	cp build/aisched.icns $(APP)/Contents/Resources/aisched.icns
	swiftc -O -swift-version 5 -framework AppKit -framework SwiftUI -framework WebKit \
		desktop/macos/main.swift -o $(APP)/Contents/MacOS/aisched-app
	codesign --force --sign - $(APP)

# Icono de la aplicación, generado en la compilación.
icon:
	mkdir -p build
	swiftc -O desktop/macos/makeicon.swift -o build/makeicon
	./build/makeicon build/aisched.iconset
	iconutil -c icns build/aisched.iconset -o build/aisched.icns

# Instala la app en ~/Applications y la abre al iniciar sesión.
install-app: install app
	mkdir -p $(HOME)/Applications $(AGENTS) $(DISABLED)
	if [ -d $(HOME)/Applications/aisched.app ]; then mv $(HOME)/Applications/aisched.app $(DISABLED)/aisched.app.old-$$(date +%s); fi
	cp -R $(APP) $(HOME)/Applications/aisched.app
	sed 's|__HOME__|$(HOME)|g' deploy/launchd/local.aisched.app.plist > $(AGENTS)/local.aisched.app.plist
	launchctl bootout gui/$$(id -u)/local.aisched.app 2>/dev/null || true
	launchctl bootstrap gui/$$(id -u) $(AGENTS)/local.aisched.app.plist
