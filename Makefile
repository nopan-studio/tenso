# Tenso build. Needs Go 1.22+ and (for `package`/`art`) Python 3 with Pillow and numpy.
VERSION := 0.0.1
GOFLAGS := CGO_ENABLED=0 GOOS=linux
LDFLAGS := -ldflags="-s -w"

.PHONY: all build test package art clean
all: package

build:
	mkdir -p dist/tenso
	cd src && $(GOFLAGS) GOARCH=arm GOARM=7 go build $(LDFLAGS) -o ../dist/tenso/tenso-arm .
	cd src && $(GOFLAGS) GOARCH=arm64 go build $(LDFLAGS) -o ../dist/tenso/tenso-arm64 .

test:
	cd src && go vet ./... && go test ./...

package: build
	python3 tools/build_launcher.py dist
	cp README.md dist/README.md
	cd dist && rm -f ../Tenso-$(VERSION).zip && zip -qr ../Tenso-$(VERSION).zip documents tenso README.md
	@echo "built Tenso-$(VERSION).zip"

# Regenerate cover, logo, on-device UI assets and web icon (needs the fonts listed in README)
art:
	cd art && python3 make_cover.py && python3 make_mark.py && python3 make_ui.py

clean:
	rm -rf dist Tenso-*.zip
