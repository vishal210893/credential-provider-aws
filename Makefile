.PHONY: build test lint

build:
	CGO_ENABLED=0 go build -o bin/credential-provider-aws ./cmd/credential-provider-aws

test:
	CGO_ENABLED=0 go test ./...

lint:
	go vet ./...
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "$$out"; exit 1; fi
