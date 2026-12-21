BINARY := grocery
PKG := ./cmd/grocery

.PHONY: build test vet fmt check clean js-check js-browser-test

build:
	go build -o $(BINARY) $(PKG)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

check: fmt vet test build

# Extensión de navegador (browser/eroski-cart): solo necesita Node.
js-check:
	node browser/test/check.mjs

# Pruebas en Chromium real con fixtures locales. Necesita PLAYWRIGHT_CORE y
# CHROMIUM; ver browser/README.md.
js-browser-test:
	node browser/test/chromium.mjs

clean:
	rm -f $(BINARY)
