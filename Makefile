# Without a release tag a build is a development build. Tags are vMAJOR.MINOR.PATCH;
# the binary carries the version without the "v".
VERSION ?= $(or $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null | sed 's/^v//'),0.0.0-indev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: web build run test clean licenses version

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/krondns ./cmd/krondns

run: build
	./bin/krondns

test:
	go test ./...

clean:
	rm -rf bin web/build/* web/.svelte-kit
	touch web/build/.gitkeep

# Regenerate web/static/licenses.json (shown in Settings > About) after changing dependencies.
licenses:
	node scripts/gen-licenses.mjs

version:
	@echo $(VERSION)
