# SPDX-License-Identifier: AGPL-3.0-or-later
SHELL := /bin/bash
GOBIN ?= $(shell go env GOPATH)/bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG := github.com/azzzooiho/hearthkeep/internal/version
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)
# Only for tests of the update itself: trust this minisign key instead of
# internal/release/signing.pub.
ifdef TEST_SIGNING_KEY
LDFLAGS += -X github.com/azzzooiho/hearthkeep/internal/release.testKey=$(TEST_SIGNING_KEY)
endif
# The deb version must start with a digit.
DEB_VERSION ?= $(shell v="$(VERSION)"; [[ $$v =~ ^[0-9] ]] && echo $$v || echo 0.0.0~$$v)

.PHONY: all deps tools generate check-generated web plugin build image dev test test-go test-web test-integration test-e2e test-e2e-plugins test-e2e-performance test-e2e-memory test-e2e-modpack test-e2e-backupdisk test-e2e-crops test-e2e-bedrock test-e2e-assettoserver test-e2e-steam test-e2e-ark test-e2e-playit test-images lint lint-go lint-web deb clean

all: web plugin build

deps:
	go mod download
	npm --prefix web ci

tools:
	go install github.com/bufbuild/buf/cmd/buf@v1.76.0
	go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
	go install connectrpc.com/connect/cmd/protoc-gen-connect-go@v1.21.1
	go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0

## generate: regenerate protobuf code, the OpenAPI spec and TypeScript API types
generate:
	PATH="$(GOBIN):$$PATH" buf generate
	go run ./cmd/hearthkeep openapi > docs/api/openapi.json
	npm --prefix web run gen:api

## check-generated: fail if generated files are out of date (used in CI)
check-generated: generate
	git diff --exit-code -- internal/gen docs/api web/src/api/schema.d.ts

web:
	npm --prefix web run build

## plugin: build and test the crop growth plugin (needs Java 21 and Maven)
plugin:
	mvn -B -q -f plugins/crop-growth/pom.xml $(MVNFLAGS) clean package
	cp plugins/crop-growth/target/hearthkeep-crops.jar plugins/crop-growth/dist/

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/hearthkeep ./cmd/hearthkeep
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/hearthkeep-helper ./cmd/hearthkeep-helper

## image: the container image, from an already built bin/hearthkeep
IMAGE ?= hearthkeep:latest
image:
	docker build $(BUILD_ARGS) -f packaging/docker/Dockerfile --build-arg VERSION=$(VERSION) -t $(IMAGE) .

## dev: run the panel against ./dev-data on http://127.0.0.1:8420
dev: build
	HEARTHKEEP_DATA_DIR=$(CURDIR)/dev-data HEARTHKEEP_SECRET_KEY_FILE=$(CURDIR)/dev-data/secret.key \
	HEARTHKEEP_LISTEN=127.0.0.1:8420 ./bin/hearthkeep serve --config $(CURDIR)/dev-data/config.yaml

test: test-go test-web

test-go:
	go test -race ./...

test-web:
	npm --prefix web test

## test-integration: agent tests against a real Docker daemon (run as a
## non-root user in the docker group)
test-integration:
	go test -tags integration -count=1 -run Docker -v ./internal/agent/

## test-e2e: install and run real Minecraft servers (needs Docker and internet).
## FLAVORS picks server types, e.g. make test-e2e FLAVORS="vanilla@1.16.5 paper"
FLAVORS ?= vanilla
test-e2e:
	HEARTHKEEP_E2E_MINECRAFT=1 HEARTHKEEP_E2E_FLAVORS="$(FLAVORS)" \
		go test -tags integration -count=1 -timeout 60m -run Minecraft -v ./internal/app/
	HEARTHKEEP_LIVE=1 go test -tags integration -count=1 -run Live -v ./internal/controller/installers/minecraft/

## test-e2e-plugins: run plugins the panel installs on a real Paper server
## (needs Docker, and internet inside containers). VERSION picks Minecraft.
VERSION ?=
test-e2e-plugins:
	HEARTHKEEP_E2E_PLUGINS=1 HEARTHKEEP_E2E_VERSION="$(VERSION)" \
		go test -tags integration -count=1 -timeout 30m -run TestMinecraftBundles -v ./internal/app/

## test-e2e-performance: lag check, making the world in advance and the live
## map on real servers (needs Docker, and internet inside containers).
test-e2e-performance:
	HEARTHKEEP_E2E_PERFORMANCE=1 go test -tags integration -count=1 -timeout 40m -run TestMinecraftPerformance -v ./internal/app/

## test-e2e-memory: a real Paper server with too much memory, the suggested
## memory and too little (needs Docker, internet inside containers, 5 GB).
test-e2e-memory:
	HEARTHKEEP_E2E_MEMORY=1 go test -tags integration -count=1 -timeout 40m -run TestMemoryAdviceOnRealServer -v ./internal/app/

## test-e2e-crops: let fields sleep on real Paper servers and compare what
## grew with docs/crop-growth.md (needs Docker; run `make plugin` first).
test-e2e-crops:
	HEARTHKEEP_E2E_CROPS=1 go test -tags integration -count=1 -timeout 30m -run TestCropGrowth -v ./internal/app/

## test-e2e-backupdisk: copy a real server's backup to another disk
## (/dev/shm), delete the server and bring it back (needs Docker).
test-e2e-backupdisk:
	HEARTHKEEP_E2E_BACKUPDISK=1 go test -tags integration -count=1 -timeout 20m -run BackupDiskEndToEnd -v ./internal/app/

## test-e2e-modpack: install, run and update a real modpack from Modrinth
## (needs Docker, and internet inside containers).
test-e2e-modpack:
	HEARTHKEEP_E2E_MODPACK=1 go test -tags integration -count=1 -timeout 40m -run TestMinecraftModpack -v ./internal/app/

## test-e2e-bedrock: install and run a real Bedrock server on the host's
## network. OFFLINE=1 skips Xbox account checks (for networks that block
## Microsoft's Minecraft services).
test-e2e-bedrock:
	HEARTHKEEP_E2E_BEDROCK=1 HEARTHKEEP_E2E_BEDROCK_OFFLINE="$(OFFLINE)" \
		go test -tags integration -count=1 -timeout 30m -run Bedrock -v ./internal/app/
	HEARTHKEEP_LIVE=1 go test -tags integration -count=1 -run Live -v ./internal/controller/installers/bedrock/

## test-e2e-assettoserver: run a real AssettoServer (Docker Hub only).
test-e2e-assettoserver:
	HEARTHKEEP_E2E_ASSETTOSERVER=1 go test -tags integration -count=1 -timeout 20m -run AssettoServer -v ./internal/app/

## test-e2e-steam: download a real Steam app with an anonymous SteamCMD
## login (needs Steam and Valve's CDN).
test-e2e-steam:
	HEARTHKEEP_E2E_STEAM=1 go test -tags integration -count=1 -timeout 45m -run SteamCMD -v ./internal/app/

## test-e2e-ark: install and run a real ARK: Survival Evolved server. It
## downloads 22 GB and needs 8 GiB of memory, so CI does not run it.
test-e2e-ark:
	HEARTHKEEP_E2E_ARK=1 go test -tags integration -count=1 -timeout 60m -run ARK -v ./internal/app/

## test-e2e-playit: a real tunnel through playit.gg to a real Paper server.
## Needs the key of an agent used for nothing else in PLAYIT_TEST_KEY
## (test/playit/key.sh makes one).
test-e2e-playit:
	go test -tags integration -count=1 -timeout 40m -run TestPlayitForReal -v ./internal/app/

## test-images: build the Wine and Proton images and run a Windows command
## in each (large downloads).
test-images:
	HEARTHKEEP_E2E_IMAGES=1 go test -tags integration -count=1 -timeout 60m -run RuntimeImages -v ./internal/agent/

lint: lint-go lint-web

lint-go:
	golangci-lint run ./...
	PATH="$(GOBIN):$$PATH" buf lint

lint-web:
	npm --prefix web run typecheck
	npm --prefix web run lint

## deb: build dist/hearthkeep_<version>_amd64.deb (run `make web plugin build` first)
deb:
	@test -s plugins/crop-growth/dist/hearthkeep-crops.jar || { echo "run make plugin first"; exit 1; }
	mkdir -p dist
	HEARTHKEEP_VERSION=$(DEB_VERSION) PATH="$(GOBIN):$$PATH" nfpm package --packager deb --target dist/

clean:
	rm -rf bin dist
