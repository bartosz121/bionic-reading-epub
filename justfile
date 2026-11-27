# Show available recipes
default:
    @just --list

# Run the unit tests natively (extra flags are passed on, e.g. `just test -v`)
test *flags:
    go test {{ flags }} ./...

# Run the unit tests compiled to WebAssembly, executed by Node.js
test-wasm *flags:
    GOOS=js GOARCH=wasm go test -exec="env -i PATH='$PATH' $(go env GOROOT)/lib/wasm/go_js_wasm_exec" {{ flags }} ./...

# Convert an EPUB with the CLI to inspect by hand (output: <input>-bionic.epub)
smoketest input="latarnik.epub" *output:
    go run . "{{ input }}" {{ output }}

# Build the native CLI binary
build:
    go build -o bionic-reading-epub .

# Build the static web app into dist/ (deploy that folder as-is)
build-web site_url="https://bionic-reading.bartoszmagiera.dev":
    rm -rf dist
    mkdir dist
    GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o dist/main.wasm .
    cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" dist/
    cp web/favicon.svg dist/
    for f in index.html robots.txt sitemap.xml; do sed 's|%SITE_URL%|{{ trim_end_match(site_url, "/") }}|g' "web/$f" > "dist/$f"; done

# Build and serve the web app at http://localhost:8000
serve: build-web
    python3 -m http.server --directory dist 8000
