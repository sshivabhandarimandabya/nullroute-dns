.PHONY: test build vet fmt release

test:
	go test ./...

build:
	go build ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

release:
	./scripts/build-release.sh
