VERSION ?= 0.1.0
PREFIX  ?= $(HOME)/.local
BINDIR  ?= $(PREFIX)/bin
UNITDIR ?= $(HOME)/.config/systemd/user

.PHONY: all build test vet fmt install uninstall clean

all: build

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/g502x ./cmd/g502x

test:
	go test -v -race ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

install: build
	install -d $(BINDIR) $(UNITDIR)
	install -m 755 bin/g502x $(BINDIR)/g502x
	install -m 644 systemd/g502x.service $(UNITDIR)/g502x.service
	@echo "Installed $(BINDIR)/g502x and $(UNITDIR)/g502x.service"
	@echo "Next: systemctl --user daemon-reload && systemctl --user enable --now g502x.service"

uninstall:
	rm -f $(BINDIR)/g502x $(UNITDIR)/g502x.service

clean:
	rm -rf bin/ coverage.out
