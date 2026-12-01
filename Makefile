.PHONY: build build-debug test clean run-core run-daemon run-cli

all: build

build:
	go build -o bin/jay ./cli/cmd/jay
	go build -o bin/jayd ./core/cmd/jayd

build-debug:
	go build -gcflags="all=-N -l" -o bin/jay ./cli/cmd/jay
	go build -gcflags="all=-N -l" -o bin/jayd ./core/cmd/jayd

test:
	go test ./...

clean:
	rm -rf bin
	rm -f jay jayd

run-core: build
	./bin/jayd

run-daemon: run-core

run-cli: build
	./bin/jay
