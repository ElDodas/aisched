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
