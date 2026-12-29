.PHONY: dev test check build release benchmark snapshots icon

dev:
	go tool mygo dev

test:
	go test -race -timeout 15m -count=1 ./...

check:
	go vet ./...
	@test -z "$$(gofmt -l main.go internal scripts/icon scripts/rules scripts/release)"

build:
	CGO_ENABLED=0 go build -trimpath -tags mygo_noinspector,mygo_nodownload -ldflags="-s -w -X github.com/egoist/mygo.production=1 $(RULE_LDFLAGS)" -o build/sweep .

release:
	CGO_ENABLED=0 go tool mygo build -platform darwin/arm64 -skip-dmg -skip-notarize

benchmark:
	go test ./internal/scan -run '^$$' -bench . -benchmem

snapshots:
	SWEEP_SNAPSHOT_DIR="$(CURDIR)/build/previews" go test ./internal/ui -run TestDesignSnapshots -count=1

icon:
	go run ./scripts/icon
	cwebp -quiet -metadata none -resize 160 160 -q 96 website/public/sweep-icon.png -o website/public/sweep.webp
