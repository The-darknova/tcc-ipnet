.PHONY: build test run loadtest zip hash

build:
	CGO_ENABLED=0 go build -o bin/tcc-ipnet ./cmd/server

test:
	KYVERNO_BIN=$${KYVERNO_BIN:-$$(pwd)/bin/kyverno} go test ./...

run: build
	mkdir -p data
	BASE_PATH=/tcc-ipnet DATA_DIR=./data CONTENT_DIR=./content \
	KYVERNO_BIN=$${KYVERNO_BIN:-./bin/kyverno} ADMIN_TOKEN=dev \
	LISTEN=:8080 ./bin/tcc-ipnet

loadtest: build
	go run ./tools/loadtest

hash:
	python3 tools/hash_flags.py

zip:
	python3 tools/make_zip.py
