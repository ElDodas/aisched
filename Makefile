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
