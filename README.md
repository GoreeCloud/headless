# GoreeCloud Headless

Native, open-source browser execution infrastructure for GoreeCloud. **Developer-preview foundation, not a general-purpose browser service.**

## First slice

The Go CLI controls a pinned Playwright Core Chromium, Firefox and WebKit adapters. It runs only a fixed, synthetic in-memory HTML fixture, verifies a real browser action, and can export a PNG or PDF. The worker requires Chromium sandboxing, leaves Firefox and WebKit engine defaults intact, uses offline contexts and blocked requests, and creates a private scratch directory per worker. No hostile-workload isolation claim. No arbitrary URL, HTML, script, service listener, remote session, user data, or public browser endpoint is supported. Context routing is not a network security boundary. Browser process-tree containment and untrusted content require separate qualification.

## Development

Linux; Go 1.26 or later compatible version, Node 22.12+ and Playwright Core 1.65.2. Use reviewed installed browser revisions or an isolated developer environment; never turn off the sandbox.

```sh
npm ci --ignore-scripts
go test ./...
npm test
go build -o bin/gc-headless ./cmd/gc-headless
./bin/gc-headless doctor
./bin/gc-headless engines list
./bin/gc-headless matrix
./bin/gc-headless fixture
./bin/gc-headless fixture --engine firefox --format png --output firefox.png
./bin/gc-headless fixture --engine webkit --timeout 15s
./bin/gc-headless fixture --format png --output fixture.png
./bin/gc-headless fixture --format pdf --output fixture.pdf
```

Run from the verified repository root. Existing output files are not overwritten. Browser binaries are not downloaded by npm; use a compatible, reviewed Playwright installation. Browser fixture tests require compatible installed engines; run npm run test:browser explicitly after building the CLI. PDF is Chromium-only; all three support JSON and PNG. Deadlines are 250ms–45s per worker with a five-second grace period; Ctrl+C/SIGTERM requests cancellation. Artifact results include SHA-256, duration and before/after state. A separate network/PID namespace probe succeeded locally but Chromium sandbox launch failed in that combined environment; arbitrary navigation remains disabled. Doctor checks the adapter, not runtime health.

## Roadmap

Chromium foundation → authenticated service and GC UI → Firefox/WebKit → browser workflows and evidence → AI/MCP and MIPS → isolated distributed workers. No release, production deployment or benchmark claim.

## License

Apache-2.0 for original code. Playwright Core is separately licensed Apache-2.0; browser engines retain upstream licenses and notices. No browser binaries are redistributed here.
