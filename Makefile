VERSION ?= 0.1.0
PREFIX  ?= $(HOME)/.local
BINDIR  ?= $(PREFIX)/bin
UNITDIR ?= $(HOME)/.config/systemd/user

.PHONY: all build test vet fmt install uninstall clean

all: build

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/g-tux ./cmd/g-tux

test:
	go test -v -race ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

install: build
	install -d $(BINDIR) $(UNITDIR)
	install -m 755 bin/g-tux $(BINDIR)/g-tux
	install -m 644 systemd/g-tux.service $(UNITDIR)/g-tux.service
	@echo "Installed $(BINDIR)/g-tux and $(UNITDIR)/g-tux.service"
	@echo "Next: systemctl --user daemon-reload && systemctl --user enable --now g-tux.service"

uninstall:
	rm -f $(BINDIR)/g-tux $(UNITDIR)/g-tux.service

clean:
	rm -rf bin/ coverage.out
