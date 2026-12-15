BIN     := viewfinder
PREFIX  ?= $(HOME)/.local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build install install-service test vet clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) .

# Installs the binary; if the user service is running, restarts it on the new version.
install: build
	install -Dm755 $(BIN) $(PREFIX)/bin/$(BIN)
	-systemctl --user try-restart $(BIN).service 2>/dev/null

# Installs and starts the systemd user unit.
install-service:
	install -Dm644 contrib/$(BIN).service $(HOME)/.config/systemd/user/$(BIN).service
	systemctl --user daemon-reload
	systemctl --user enable --now $(BIN).service

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -f $(BIN)
