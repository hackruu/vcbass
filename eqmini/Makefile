.PHONY: build build-arm64 test vet

build:
	go build -o build/eqmini .

build-arm64:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o build/eqmini .

test:
	go test -timeout 60s ./...

vet:
	go vet ./...
