# NullRoute DNS — developer shortcuts. Run `make help` for the list.
SHELL := /bin/sh
GO ?= go
PYTHON ?= python3
NPM ?= npm

.PHONY: help build build-server build-web build-client run test test-server test-client test-lists test-web vet lists release-client clean

help:
	@echo "Targets:"
	@echo "  build          Build server binary, web dashboard, and client binary"
	@echo "  build-server   Build server/bin/nullroutedns-server"
	@echo "  build-web      Type-check and build the React dashboard (web/dist)"
	@echo "  build-client   Build client/nullroutedns"
	@echo "  run            Build and run the server on :8080 from the repo root (web must be built)"
	@echo "  test           Run server, client, lists, and web checks"
	@echo "  test-server    go test ./... + go vet ./... in server/"
	@echo "  test-client    go test ./... + go vet ./... in client/"
	@echo "  test-lists     Python unit tests for lists/build_lists.py"
	@echo "  test-web       Type-check the dashboard (tsc --noEmit)"
	@echo "  lists          Refresh blocklists into lists/dist"
	@echo "  release-client Cross-build static client binaries into client/dist"
	@echo "  clean          Remove build output (not node_modules or data/)"

build: build-server build-web build-client

build-server:
	mkdir -p server/bin
	cd server && CGO_ENABLED=0 $(GO) build -trimpath -o bin/nullroutedns-server ./cmd/nullroutedns-server

build-web:
	cd web && $(NPM) run build

build-client:
	cd client && CGO_ENABLED=0 $(GO) build -trimpath -o nullroutedns .

# Run from the repository root so the default ./web/dist, ./lists/dist and
# ./data paths resolve. Use `make build-web` first.
run: build-server
	./server/bin/nullroutedns-server

test: test-server test-client test-lists test-web

test-server:
	cd server && $(GO) test ./... && $(GO) vet ./...

test-client:
	cd client && $(GO) test ./... && $(GO) vet ./...

test-lists:
	$(PYTHON) -m unittest discover -s lists/tests -v

test-web:
	cd web && npx tsc --noEmit

vet: test-server test-client

lists:
	$(PYTHON) lists/build_lists.py --dist lists/dist --allow-partial

release-client:
	cd client && VERSION=$${VERSION:-dev} ./scripts/build-release.sh

clean:
	rm -rf server/bin client/nullroutedns client/dist web/dist
