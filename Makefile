.PHONY: web build run test clean licenses

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -o bin/krondns ./cmd/krondns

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
