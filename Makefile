.PHONY: all build test lint cover clean

all: test build

build:
	go build ./...

test:
	go test -v -count=1 ./...

race:
	go test -v -race -count=1 ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

lint:
	golangci-lint run

clean:
	rm -f coverage.out coverage.html
