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

## Repository history

This repository was deleted on December 12, 2026 and restored on December 22, 2026 from a complete local clone, with the original commit history unchanged. Pull request and issue numbers in older commit messages refer to the deleted repository and do not match numbers used here. No releases were restored.

## License

Apache-2.0 for original code. Playwright Core is separately licensed Apache-2.0; browser engines retain upstream licenses and notices. No browser binaries are redistributed here.


## Local fixture service

Run from the trusted checkout:

```sh
./bin/gc-headless serve
npm run test:service
```

The service prints a JSON startup receipt with **paths only**: a Unix socket and a 0600 token file inside a fresh 0700 directory. It listens on no TCP port. Use an authorized local HTTP client with the socket, Host localhost and Authorization Bearer read privately from the token file; do not put tokens in shell arguments, logs or URLs. Ctrl+C/SIGTERM shuts down the service and removes the temporary runtime directory. Crash cleanup remains unqualified. The runtime suite starts and stops its own service.

| Method | Route | Result |
|---|---|---|
| GET | /v1/health | Service readiness, not engine health |
| GET | /v1/engines | Engine capability matrix |
| POST | /v1/jobs | 202, random job ID and Location |
| GET | /v1/jobs/{id} | Job state and sanitized metadata |
| DELETE | /v1/jobs/{id} | Request cancellation (202) or remove finished job (204) |
| GET | /v1/jobs/{id}/artifact | PNG/PDF attachment if completed |

Submit JSON such as `{"engine":"firefox","format":"png","timeoutMs":15000}`. Only fixed fixtures; no URL, path, script or arbitrary input. Unknown fields, invalid formats and deadlines are rejected. One running/cancelling job and eight retained records maximum; additional requests return 429, not an unbounded queue. Terminal records expire after ten minutes, purged on job API activity, or can be explicitly removed. Artifacts and metadata are memory-only and disappear on service shutdown; no persistent profiles or restart recovery. No automatic retry/idempotency, Identity integration, remote TCP, TLS, multi-user access, web dashboard or hard isolation claim. Browser and service qualification are explicit local test suites; hosted CI runs source tests.


## Native local client

The Go SDK at sdk/go/client and CLI use the same owner-private Unix socket. Select the absolute runtime directory printed by serve (parent of api.sock and token). The client reads the token itself, checks runtime ownership/modes and rejects a symlink token. No token is supplied in arguments, no HTTP proxy, TCP or redirects. Same-UID processes and trusted parent paths remain within the trust boundary.

```sh
./bin/gc-headless client --runtime "$RUNTIME" health
./bin/gc-headless client --runtime "$RUNTIME" overview
./bin/gc-headless client --runtime "$RUNTIME" submit --engine firefox --format png
./bin/gc-headless client --runtime "$RUNTIME" job "$JOB_ID"
./bin/gc-headless client --runtime "$RUNTIME" download "$JOB_ID" fixture.png
./bin/gc-headless client --runtime "$RUNTIME" delete "$JOB_ID"
npm run test:client
```

GET /v1/overview returns an authenticated snapshot of active capacity, retention count, admission state and jobs newest first. Download independently validates SHA-256 and byte count against job metadata, checks artifact signature and writes only new owner-private files. Delete requests cancellation or removes a completed record. This is a console data contract, not a graphical dashboard or remote service.


## Graphical local console

```sh
npm ci --ignore-scripts
npm run build:console
go build -o bin/gc-headless ./cmd/gc-headless
./bin/gc-headless serve
# In a separate terminal, use the absolute runtime directory printed by serve.
./bin/gc-headless console --runtime "$RUNTIME"
```

Open the printed loopback URL on the same host. Privately read the separate pairing file printed by console and enter its contents in the form (do not send, log or put the code in URLs). The pairing code is separate from the underlying Unix-socket service credential and held only in tab memory. Disconnect clears the tab session; stopping the console invalidates its pairing code. The console uses React, pinned GC UI tokens, live overview, engine-specific job forms, cancellation/removal and digest-verified artifact retrieval through the Go SDK. Only synthetic fixtures are accepted. It is explicitly opt-in, binds a random IPv4 loopback port, rejects foreign Host and Origin and unauthenticated API requests, and serves fixed built assets. No reverse proxy or remote access. Stop console and service with Ctrl+C. No permanent listener or deployment.

Build and test locally using `npm run test:console` after building the CLI and console; this launches its own temporary service, bridge, and sandbox-required Chromium UI test, submits real jobs across all three engines and stops its processes. Visual fidelity and full accessibility acceptance, remote auth, production isolation and general browsing remain outstanding.


## Isolated Chromium and execution evidence

On a qualified Linux systemd user session with cgroup v2, explicitly opt in:

```sh
./bin/gc-headless fixture --isolated
./bin/gc-headless fixture --isolated --format png --output isolated.png
npm run test:isolation
```

The unique transient systemd user unit enforces PrivateNetwork, MemoryMax=768M, TasksMax=128, CPUQuota=100%, NoNewPrivileges, KillMode=control-group and a 45-second maximum unit runtime. The worker checks actual network namespace separation, loopback-only interfaces, cgroup memory/PID/CPU settings and NoNewPrivs before running the fixed fixture with Chromium sandbox required. No fallback, host configuration changes or privilege elevation. On failure the CLI requests stop of only its own unique unit; a cleanup failure is reported. The explicit test verifies no matching transient units remain after successful runs and deadline cancellation. Do not run that test concurrently with other isolated Headless jobs. The isolated profile is available to the local API and console. The matrix and standard fixture profile still use the original worker. Other engines and general content are not isolation-qualified; read confidentiality, disk quotas, crash recovery and hostile tenant containment remain incomplete.

Every successful fixture now has SemanticView before/after Playwright ARIA snapshots of the fixed main landmark, plus TraceFlow seven-stage monotonic elapsed timings. The Go runner verifies the exact expected semantic state and event sequence. API, SDK and graphical console expose this evidence; expand Execution evidence on a completed job. This is not a full DOM export, network trace or persistent recording.


## Isolated service policy

```sh
./bin/gc-headless serve --policy isolated-only
# In another terminal, select the private runtime directory.
./bin/gc-headless client --runtime "$RUNTIME" submit --engine chromium --format pdf --profile isolated
./bin/gc-headless console --runtime "$RUNTIME"
npm run test:isolated-service
npm run test:isolated-client
npm run test:isolated-console
```

The default mixed policy preserves existing standard fixture clients, while explicitly requested isolated jobs never downgrade. The isolated-only service requires profile=isolated and rejects omitted or standard profiles (403); unsupported engine/profile pairs are rejected (400). GET /v1/overview reports policy, blocked, and job profile. A cleanup uncertainty error blocks all further job admission (503) for that running service; investigate the owned unit before restarting. This latch is not persisted. Successful isolated receipts now also verify read-only root read-only, an empty private /home tmpfs, hidden original home and checkout, selected read-only runtime inputs, and writable scratch. ProtectSystem=strict, ProtectHome=tmpfs, narrow BindReadOnlyPaths and ReadWritePaths for scratch. Other host locations and special mounts remain unqualified. No general website browsing, arbitrary code or multi-user security. The console locks the isolated-only profile and exposes verified controls. Tests start/stop private temporary services. No host privilege or configuration change.


## Bounded workflow runner

```sh
./bin/gc-headless workflow validate examples/workflows/isolated-check.json
./bin/gc-headless workflow run examples/workflows/isolated-check.json
./bin/gc-headless workflow run examples/workflows/engine-matrix.json
npm run test:workflow
```

Version 1 JSON plans: explicit mixed or isolated-only policy, one to four unique named steps, explicit engine and profile, 250ms–45s per step and at most 90s summed deadlines. Input is a regular non-symlink file up to 16 KiB. Entire plan validated before execution; sequential JSON-only fixed fixtures, no arbitrary URL/script, filesystem output, loops or automatic retry. Ordered receipts, stop on first failure with nonzero exit and partial structured evidence. Cleanup can add bounded time beyond execution deadline. Workflow Studio and the local workflow API are described below; persistence remains planned.

The isolated profile now masks the original home and checkout, binds only the resolved Node executable, two worker scripts, Playwright Core package and pinned Chromium headless-shell revision 1255 read-only, and uses a fresh scratch home. The worker checks /home is an empty tmpfs and the host home and checkout are absent. The replacement tmpfs need not itself be read-only because it is not the host home. Requires qualified Linux /home checkout, /tmp scratch, existing pinned browser and default cache. Runtime input directories are trusted. Other filesystem locations, special mounts, disk usage, crash recovery and same-UID security remain unqualified. No arbitrary browsing or production use. On uncertain unit cleanup preserve scratch for investigation rather than remove in-use state.

## Durable isolated worker recovery

All fixture workers using the same configured state directory acquire an exclusive owner-local lock. The isolated Chromium worker writes a 0600 pending journal, synchronizes it to disk before launching a uniquely named unit, and clears it only after the owned unit is stopped. Service startup and every worker invocation check the journal. Default state is ~/.local/state/gc-headless-recovery; honor an existing absolute XDG_STATE_HOME consistently. Do not change state directories to bypass recovery. Same-UID processes and trusted local filesystem/parent paths remain within the trust boundary. This is an isolated-worker journal, not persistent job history or standard-profile descendant recovery.

```sh
./bin/gc-headless recovery status
npm run test:recovery
```

A pending same-boot record blocks execution even if its unit appears absent. Inspect the recorded unit privately; do not stop unrelated units, remove the journal, or change configuration to bypass it. If the owner independently authorizes and completes a reboot, `gc-headless recovery acknowledge-reboot` checks that the recorded boot ID differs and the exact unit is absent before removing the prior-boot record. No automatic reboot, worker stop, scratch deletion or job replay is performed by acknowledgement. Malformed records require investigation. The test deliberately interrupts only its own synthetic isolated CLI with a separate temporary state directory, proves restart rejection, stops only the exact test-owned unit and cleans test-owned files. Run in a qualified idle development environment. Actual host reboot/power-loss recovery has not been tested.


## Authenticated Workflow Studio

Start the existing local service and optional console. In the paired console, Workflow Studio provides isolated and cross-browser templates, step add/remove/reorder, explicit profiles, engine selection and deadlines. The isolated-only service locks the policy and rejects mixed plans. Each workflow is a single retained job with ordered step results and partial evidence on failure or cancellation; poll the existing overview and job routes. No durable workflow storage or automatic replay.

```sh
./bin/gc-headless client --runtime "$RUNTIME" workflow examples/workflows/isolated-check.json
./bin/gc-headless client --runtime "$RUNTIME" job "$JOB_ID"
./bin/gc-headless client --runtime "$RUNTIME" delete "$JOB_ID"
npm run test:workflow-studio
npm run test:isolated-workflow-studio
```

POST /v1/workflows accepts the existing version 1 JSON plan (16 KiB maximum); returns 202 and a job ID/Location. GET /v1/jobs/{id}, GET /v1/overview and DELETE /v1/jobs/{id} handle status, cancellation and removal. The console bridge adds POST /console/workflows with existing authentication and origin protection. Job kind=workflow, format=json, workflow has planned/completed/status and ordered step receipts. No downloadable binary artifact. All steps validated before admission. One active fixture or workflow per service; eight shared retained records, terminal TTL ten minutes on job API activity. Each step uses the shared recovery lock; other local clients/processes can contend between steps. No queue, persistence, remote access or arbitrary browsing. The workflow keeps partial receipts when a later step fails and stops on cleanup uncertainty, which blocks further service admission.


## VisualGuard

Compare trusted, equal-sized local PNGs with the CLI:

```sh
./bin/gc-headless visual compare --baseline baseline.png --candidate candidate.png --diff changes.png
npm run test:visual
npm run test:visual-console
```

Default zero changed pixels; --max-changed-bps accepts integers 0–10000 (160 = 1.60%). Each input is limited to 4 MiB and four million decoded pixels. Exact canonical premultiplied RGBA comparison reports both SHA-256 hashes, dimensions, count, percentage and change bounds. No resizing or perceptual similarity. Above threshold returns JSON and nonzero exit. Optional PNG mask uses magenta for changed pixels and gray for unchanged pixels. Prefer the same engine/version, viewport, fonts and profile when comparing; cross-engine differences are observations, not necessarily defects.

In the paired console, select two distinct successful retained PNG jobs in VisualGuard, set the threshold and compare. POST /v1/visual/compare and scoped POST /console/visual/compare accept baselineId, candidateId and maxChangedBps. The service verifies each retained artifact digest and fixed 800x600 dimensions, permits one comparison at a time, bounds the mask to 256 KiB, and returns a comparison receipt, base64 PNG mask and its SHA-256. The Go SDK verifies the mask and request identity. Both within-threshold and above-threshold results return HTTP 200; invalid requests and unavailable artifacts are rejected. Comparisons do not launch browser workers and do not create retained job records. Inputs are restricted to the existing authenticated inventory; no arbitrary paths or uploads. Results are temporary, no persistent baselines, automatic monitoring or remote access.

CLI artifact and mask output now uses a complete, synced private temporary file and exclusive hard-link publication, requiring a trusted destination parent and compatible local filesystem. Existing destination files are never replaced. A post-publication sync failure reports uncertainty rather than deleting a complete output. Browser-managed console downloads are unchanged.

The live visual regression suites use exact self-comparison and an explicit 1-basis-point repeat-capture allowance for small renderer variability. This is a test-only policy; the product default remains zero. Cross-engine acceptance tests derive the threshold from measured differences rather than assume a universal pixel count.


## Persistent owner-local library and ChangeSense preview

The native CLI stores up to 16 immutable workflow definitions and 16 captured fixture baselines in ~/.local/state/gc-headless-library (or the existing absolute XDG_STATE_HOME). Explicit saves only. Owner-private directory and files, exclusive nonblocking lock, strict record validation, SHA-256 payload integrity, complete-file exclusive publication. Trusted parent paths, local filesystem and same-UID trust remain required. The digest detects accidental corruption, not a malicious same-UID writer. Baselines are captured only using the existing fixed fixture worker; no arbitrary image import or remote URLs. Each baseline retains engine, profile, browser and adapter versions, verified semantic snapshots and PNG up to 1 MiB; serialized record limit 2 MiB.

```sh
./bin/gc-headless library save-workflow isolated-check examples/workflows/isolated-check.json
./bin/gc-headless library list
./bin/gc-headless library show-workflow isolated-check
./bin/gc-headless library run-workflow isolated-check
./bin/gc-headless library capture-baseline chromium-reference chromium isolated
./bin/gc-headless library check-baseline chromium-reference
npm run test:library
```

The optional final integer for check-baseline is a changed-pixel threshold in basis points, default zero. ChangeSense preview captures a fresh fixed fixture using the stored engine/profile, checks matching browser and Playwright versions and compares semantic snapshots and VisualGuard pixels. A change above threshold or semantic difference returns JSON and nonzero exit; a browser/adapter version mismatch requires a separately named new baseline. No automatic baseline update or scheduling. Use library list to obtain the digest for explicit removal: library remove workflow|baseline NAME SHA256. No automatic cleanup of unknown or damaged records. The native library lock is held during these commands, including browser execution; another library command will fail busy. Worker recovery gate remains mandatory. Tests use separate temporary state, never the normal library. Graphical and authenticated library management are described below. No encryption at rest, sync, automatic alerts or general monitoring yet. Actual power-loss recovery and backup/restore qualification remain open.


## Authenticated persistent library

Open the persistent library panel in the paired local console. Save a workflow definition from Workflow Studio, then run it from the library using the shared job inventory. Save a completed PNG fixture as a baseline; compare a newly completed PNG job against it with the explicit threshold. Library definitions remain immutable and survive service restart; jobs and comparison receipts are temporary. The graphical comparison does not itself launch a fresh fixture. Removal requires explicit confirmation and matching record digest.

GET /v1/library returns verified record metadata. POST /v1/library accepts an action and name, with only action-specific fields: save-workflow (plan), show-workflow, run-workflow, save-baseline (jobId), check-baseline (jobId, optional maxChangedBps), remove (kind, sha256). All successful actions return HTTP 200 with record, plan, submitted job, comparison receipt or removal status as appropriate. The scoped console bridge provides the same GET/POST /console/library using separate pairing and Origin/Host checks. No arbitrary paths or PNG uploads. Run-workflow reuses existing admission, recovery, cancellation and retention; isolated-only refuses mixed workflow submissions and nonisolated baseline saves/checks. Existing mixed records may be listed and explicitly removed by the owner. The service and native CLI share the same library directory and lock. No automatic replay, scheduling, encryption, backup/restore qualification or notification delivery.

```sh
npm run test:library-console
```

The live test uses separate temporary state, starts an isolated-only service and console, saves synthetic definitions, restarts both, executes the saved workflow, compares a fresh PNG, and verifies deliberate removal. It does not modify the normal library.


## Scheduled ChangeSense (foreground developer preview)

Configure an isolated Chromium baseline monitor in the owner-local state directory. This pins the saved baseline record digest; it cannot silently adopt another reference. A configured monitor is inert until explicitly invoked. No startup service, OS timer, remote endpoint or automatic delivery is installed.

```sh
./bin/gc-headless monitor configure chromium-reference 300 0
./bin/gc-headless monitor status
./bin/gc-headless monitor once
./bin/gc-headless monitor run
./bin/gc-headless monitor pause
./bin/gc-headless monitor resume
./bin/gc-headless monitor events headless
npm run test:monitor
```

Intervals are 60–86400 seconds; threshold 0–10000 basis points. State resides in ~/.local/state/gc-headless-monitor (or the same absolute XDG_STATE_HOME used by the library/recovery gate). Legacy default monitor plus up to eight named schedules per state directory, shared exclusive per-check lock, 0700 directory and 0600 verified state, SHA-256 integrity envelope, private synced atomic state replacement and readback. Last 32 observations retained. A due attempt is durably recorded before worker launch; missed intervals are not replayed. A failed check stops the foreground runner; failures do not close a change episode. Ctrl+C stops the owned foreground process. Pause persists and prevents a new check; a sleeping runner observes it when it wakes. Pause while a check holds the lock fails busy. Resume schedules the next check one interval later; explicitly run again to resume foreground execution if stopped. Named and default schedule intervals can be edited while paused. Schedule removal and threshold editing are not yet exposed. State must not be manually modified to bypass recovery. Existing library, worker lock and recovery journal remain mandatory. No actual host reboot/power-loss qualification.

A change episode emits one stable change event, then suppresses repeated changes until a passing check emits recovery. A later change emits a new event. Failed checks are retained without a false recovery. Event export contains only generic title/message, event type, stable idempotency key and selected topic; no baseline name, path, image, semantic content or device identity. New events are retained in the durable outbox described below; older history-only events remain explicitly publishable while retained. An authorized owner may explicitly publish a retained event to a separately provisioned local GoreeCloud Notify development service:

```sh
./bin/gc-headless monitor publish EVENT_KEY TOPIC /private/publisher-token
```

This is a state-changing notification operation, not a test. Use an existing scoped publisher credential for the exact topic, stored in a regular owner-private 0600 single-link file containing a 64-character hex token; never paste the token into command text. The adapter targets only http://127.0.0.1:17871/api/v1/notifications, disables proxy and redirect use, uses the event key as Idempotency-Key and checks the 200/201 receipt against the payload. No automatic retries, no delivery or human-read guarantee. If acceptance is uncertain, investigate with the same topic, credential and key; Notify retention/idempotency expiry still applies. Actual Notify service integration is not live-qualified: source contract reviewed and synthetic receiver tests passed. No actual notifications sent. No automatic scheduling or delivery through GoreeCloud Automations, Mesh or Notify yet.


## Named ChangeSense schedules

Existing default monitor commands and state remain compatible. Up to eight additional named schedules have separate digest-pinned references, intervals, thresholds, 32-observation histories and change episodes. All share the monitor lock, library lock and worker recovery interlock. No migration or modification of an existing default schedule is required.

```sh
./bin/gc-headless monitor named daily-check configure chromium-reference 86400 0
./bin/gc-headless monitor list
./bin/gc-headless monitor named daily-check status
./bin/gc-headless monitor named daily-check pause
./bin/gc-headless monitor named daily-check interval 3600
./bin/gc-headless monitor named daily-check resume
./bin/gc-headless monitor named daily-check run
npm run test:schedules
npm run test:monitor-interval
```

Named schedules use the same once, run, pause/resume, events and explicit publish commands. Interval editing requires pause and preserves the reference, threshold, history and change episode. Resume sets the next due one interval later. Names are bounded identifiers; existing records cannot be overwritten. All configuration is inert until explicitly invoked. Each named foreground runner handles one schedule; a combined foreground dispatcher is described below; no startup service, schedule removal or automatic notification delivery. Concurrent checks contend on the shared lock and fail busy rather than queue. A sleeping foreground runner observes changed configuration when it wakes.

GET /v1/schedules lists verified default and named schedule state; POST /v1/schedules accepts named configure, pause, resume and interval actions only. The scoped console exposes GET/POST /console/schedules with the existing bearer and Host/Origin gates. The graphical ChangeSense schedules panel selects saved isolated baselines, configures interval and threshold, displays next due and history, and allows named pause/edit/resume. The legacy default is displayed read-only in the panel; its CLI controls remain available. Configured does not imply a running process. No browser-run or notification-publish API is exposed. The live tests use separate temporary state, verify the actual 60-second repeat interval and exercise the authenticated graphical controls. No normal schedule or production service is started.

## Combined ChangeSense dispatcher and durable event outbox

```sh
./bin/gc-headless monitor dispatch once
./bin/gc-headless monitor dispatch run
./bin/gc-headless monitor named daily-check outbox
npm run test:dispatch
```

The dispatcher takes a verified snapshot of the default and named schedules, selects due unpaused entries in earliest-due order (name breaks ties), and runs them sequentially through the existing per-check lock, digest-pinned baseline and recovery gate. Each check revalidates current state under lock. Once runs one bounded snapshot; run repeats foreground cycles at five-second intervals until stopped or an error occurs. No queue, catch-up replay, host startup changes or automatic notification delivery. Other foreground runners may contend; busy or failed checks stop this dispatcher instead of bypassing locks.

New change/recovery events are committed in the same durable schedule state update as their completed check. Each schedule retains up to 64 pending events independent of the 32-check history. A full outbox blocks further due checks until explicit publication frees capacity. The outbox command lists pending IDs/event types and any pinned topic, plus up to 32 confirmed Notify acceptance receipts. No secrets stored. Existing history-only events are not automatically imported or replayed; legacy explicit publish remains available while retained. To publish a pending event explicitly, use the existing monitor [named NAME] publish headless-EVENT_ID TOPIC TOKEN_FILE command. First attempt pins the topic durably before contacting the fixed local Notify endpoint. Failure or uncertain acceptance leaves the event pending; retry only after investigation with the same topic/key and appropriately scoped credential. A verified response records cursor and retires the pending event in one durable update. No automatic retries, credential persistence, or human-delivery guarantee. Notify retention/idempotency expiry limits deduplication across ambiguous remote acceptance. Previously accepted events are not replayed via retained history. Existing plaintext same-UID trust and filesystem assumptions apply; no power-loss or backup/restore qualification.

Actual sequential isolated checks and paused skip passed in private temporary state. Source tests verify pending survival across history eviction/reopen, topic pinning, failed delivery retention, confirmed retirement and capacity refusal. Notify HTTP contract tested against synthetic receiver; no live Notify listener was present on the laptop, no real alert sent. Foreground combined continuous elapsed-cycle behavior and production service activation remain unqualified.

## Graphical outbox and isolated Notify qualification

The authenticated ChangeSense schedule view now displays pending events, pinned topics, recent acceptance cursors and a full-outbox warning. The SDK preserves outbox and acceptance fields across the existing schedule routes. The console remains read-only for notification publication and never accepts publisher credentials.

The pinned GoreeCloud Notify source at c26c70ef099a5992fc63c2ae4258725249802359 was built offline using existing verified Go modules. The integration harness below requires already reviewed and built Notify and Headless binaries on the authorized Linux host, an available user systemd manager and an isolated network namespace. NOTIFYD is the absolute path to the separately built test service, not a production binary path. The harness refuses the parent network namespace and requires loopback only, generates private synthetic credentials/state and uses a new SQLite database. No external delivery routes or production data.

```sh
systemd-run --user --wait --pipe --collect --quiet \
  --property=PrivateNetwork=yes --property=NoNewPrivileges=yes \
  --property=MemoryMax=768M --property=TasksMax=128 \
  --property=RuntimeMaxSec=60s --property=KillMode=control-group \
  --setenv=PARENT_NET="$(readlink /proc/self/ns/net)" \
  /usr/bin/python3 "$PWD/workers/verify-notify.py" "$NOTIFYD" "$PWD/bin/gc-headless"
```

The test simulates remote acceptance before local confirmation, verifies denied subscriber publication, replay using the original key, fresh recovery publication, exactly two stored events, durable acceptance retirement and refusal to resend a retired event. Only isolated development API acceptance and retrieval are qualified; production notification delivery, device push, automatic retry, power-loss recovery and human-read proof remain unqualified.


## SessionVault encrypted preference storage (developer preview)

SessionVault is an explicit native CLI store for bounded Chromium fixture preferences (theme light/dark/system, locale en-US/en-GB). Explicit isolated browser preference application is described below. Controlled synthetic checkpoints are described below. It does not import existing browser cookies, passwords, arbitrary storage state or existing profiles, or persist authenticated browser sessions. It has no network API or console key input.

Use an existing separate owner-private 0700 key directory and encrypted-backup directory. Keygen writes a new mode-0600 raw 32-byte cryptographically random AES key, never prints key material and refuses overwrite. Keep the key separate from encrypted backups and arrange independent secure key backup before relying on the store. Lost keys cannot be recovered by SessionVault.

```sh
./bin/gc-headless session keygen /private/keys/session.key
./bin/gc-headless session save reference dark en-US /private/keys/session.key
./bin/gc-headless session list
./bin/gc-headless session verify reference /private/keys/session.key
./bin/gc-headless session export reference /private/keys/session.key /private/backups/reference.json
./bin/gc-headless session import reference /private/keys/session.key /private/backups/reference.json
npm run test:session
```

Import succeeds only when the named record is absent, and authenticates the encrypted source first. Export/import require explicit key and paths; export destination must be an existing private parent outside the vault. The store is under the existing absolute XDG_STATE_HOME or ~/.local/state/gc-headless-session-vault. Up to 16 immutable records, 1 MiB bounded envelope, owner-only directory/files, shared nonblocking exclusive lock, no final symlinks/hard-linked inputs, synced exclusive publication and authenticated readback. AES-256-GCM uses Go standard-library random-nonce AEAD; associated data binds format, name and creation timestamp. List returns visible unverified metadata and ciphertext digest, not decrypted preferences; verify authenticates them with the supplied key. Explicit removal requires both key and exact current file digest from list: session remove NAME SHA256 KEY_FILE. Removal is logical deletion, not secure erasure. No plaintext profile file, automatic import, key persistence in vault records or automatic synchronization. Same-UID trust, trusted local parent paths and private key custody remain required. Encryption does not protect against a compromised owner process, memory access or key theft. No secure memory zeroization guarantee. Secure key provider integration, full backup/restore including key custody, power-loss qualification and independent cryptographic review remain open.


## SessionVault isolated preference execution

```sh
./bin/gc-headless session run reference /private/keys/session.key
npm run test:session-worker
```

The native run command authenticates an existing encrypted preference record with the explicit local key, then invokes the existing isolated Chromium fixed-fixture worker. Only validated non-secret theme and locale enums cross the worker argument boundary; the key, key path, encrypted record and record name are not passed to the worker. No profile plaintext file is written. The worker independently verifies namespace, masked home, resource limits and read-only runtime, applies preferences to an ephemeral browser context, observes navigator.language and the prefers-color-scheme media query, and returns the ordinary semantic/trace/isolation receipts plus a preference receipt. The host checks the observed locale and explicitly requested light/dark scheme; system means use browser default, not access to the host desktop's theme. Output is JSON only, including the selected encrypted record digest. Ordinary fixtures reject unexpected preference receipts. The encrypted record remains immutable, and the vault lock is held for the run. No fallback to standard execution. Failures return sanitized messages; worker recovery remains mandatory.

Actual live tests use separate temporary synthetic records and keys, verify dark en-GB, light en-US, system en-US, repeat preference continuity, wrong-key refusal, unchanged record digests and ordinary isolated fixture regression. Preferences are not secret values and can appear in the local process arguments and authorized JSON receipt. This does not restore arbitrary browser state, real persistent cookies, passwords, local storage or authenticated sessions. Vault and Identity main README contracts currently describe non-production foundations, not qualified key custody/authentication services; no integration or credential transfer is enabled. Future custody must be qualified before use.

## SessionVault controlled checkpoints and non-destructive rotation

```sh
./bin/gc-headless session checkpoint reference SOURCE_SHA256 checkpoint /private/keys/session.key
./bin/gc-headless session run checkpoint /private/keys/session.key
./bin/gc-headless session keygen /private/keys/new.key
./bin/gc-headless session rotate checkpoint CHECKPOINT_SHA256 rotated /private/keys/session.key /private/keys/new.key
./bin/gc-headless session verify rotated /private/keys/new.key
./bin/gc-headless session run rotated /private/keys/new.key
npm run test:session-lifecycle
```

Use actual source digests from session list. Checkpoint authenticates a version-1 preference-only source, executes the fixed isolated Chromium fixture, observes absence of the sole fixed synthetic marker, verifies the normal fixture action, then sets and observes the non-secret marker in the actual browser context cookie jar. The reserved origin is https://headless-fixture.invalid/; no navigation to it, network access or arbitrary cookie input. The marker is fixed, Secure/HttpOnly/SameSite Strict and checked for exact name/value/domain/path. An authenticated version-2 preference payload stores only the bounded verified marker enum, not a browser cookie dump. Existing encrypted envelope format is unchanged; v1 records remain compatible. On explicit run, v2 restores the marker in a fresh isolated context, observes it before and after the fixed action, and returns boolean state receipt verified by the host. Ordinary runs exclude that receipt. No browser authentication/session capture, arbitrary storage state, real cookie import, network access or persistent browser directory.

Rotation authenticates the exact source digest and old key, requires a distinct new key and absent separately named destination, re-encrypts the validated profile using fresh random nonce and new record identity, and verifies readback. Source and destination remain independent immutable records, subject to the existing 16-record capacity. The source record and old key are not retired automatically; secure backup and explicit digest/key-bound removal remain owner decisions. Older backups still require their original keys. This is copy-based key rotation, not a global key revocation mechanism or secure deletion. Keys are not passed into browser worker arguments. Test uses disposable synthetic profiles and verifies restoration after rotation and encrypted export/import, old-key rejection and unchanged source digests. Production custody, real authenticated state continuity, secure erasure, comprehensive cryptographic review and power-loss recovery remain unqualified.


## SessionVault lifetime policy and graphical inventory

```sh
./bin/gc-headless session save reference dark en-US /private/keys/session.key 3600
./bin/gc-headless session list
./bin/gc-headless session run reference /private/keys/session.key
npm run test:session-policy
```

The optional final save argument is a lifetime in whole seconds (60–31536000). Omitting it retains the original unlimited envelope format. An expiring record uses the v2 envelope and authenticates its absolute UTC expiration timestamp along with its format, name and creation time. Removing or altering the deadline or downgrading the envelope invalidates authentication. Payload versions 1 and 2 (preferences and fixed synthetic checkpoint) remain distinct from envelope versions.

The native execution and checkpoint paths refuse expired records or records with less than 250ms remaining, cap the worker deadline at the remaining lifetime, and check the lifetime again before returning a successful receipt or derived record. Rotation also checks lifetime and inherits the exact absolute deadline; it cannot renew an expired record. Cleanup may continue beyond expiration under the existing recovery interlock. Verify, encrypted export/import and digest-bound removal remain available with the correct key after expiration; restoring a backup does not reset its deadline. This is a local wall-clock admission/execution policy, not a global revocation mechanism, anti-clock-rollback guarantee, secure deletion or authentication-session expiration. Earlier unlimited records and backups remain unlimited; a new record with a lifetime must be deliberately created. No automatic key retirement or renewal.

GET /v1/sessions and GET /console/sessions expose only structurally checked names, creation timestamps, optional declared expiry and ciphertext digest. The existing bearer and origin boundaries apply; no mutation, key entry, ciphertext retrieval, decrypted content or run action is exposed. The console's read-only inventory labels metadata as unverified until native key verification, and estimates declared expiration against the viewer's clock when refreshed. No claim of authentication or executable state from inventory alone. No actual browser credentials. The local integration test uses temporary synthetic records and waits for actual elapsed expiration, checks preservation across rotation/checkpoint and backup recovery, and tests the authenticated console. Independent security/accessibility review, real key custody and full power-loss qualification remain outstanding.

## Local SessionVault revocation

```sh
./bin/gc-headless session revoke reference RECORD_SHA256 /private/keys/session.key
./bin/gc-headless session revocations
./bin/gc-headless session verify reference /private/keys/session.key
npm run test:session-revocation
npm run test:session-revocation-console
```

Explicit revoke requires the current file digest from list and correct record key. It records a canonical identity derived from authenticated context and ciphertext, with HMAC-SHA256 over the identity, name and UTC revocation time using the record key and a domain-separated message. Repeated revocation returns the original receipt. The owner-private ledger is bounded to 128 receipts, verified by integrity envelope and atomically replaced with synced readback under the existing vault lock. No automatic pruning or reinstatement. Run/checkpoint/rotate authenticate the record and check the ledger before execution/derivation. Correct-key verify authenticates a matching receipt; export/import and explicit removal remain available. Reimport of a revoked envelope, including JSON whitespace/key-order changes, remains revoked in the same intact ledger. Revocations lists retained unverified receipt metadata even after record removal; the console inventory displays matching unverified revocation time only, no MAC, key or mutation action.

This is record-specific local policy, not global or lineage revocation. Previously derived independent records, other hosts, older application versions and restored state without the current ledger are not revoked by it. Keep the ledger in independent secure backups; rollback, deletion, hostile same-UID modification or loss of the ledger is outside the trust model. Its unkeyed integrity envelope detects accidental corruption, not authenticated completeness; individual matching receipt MACs are checked with the record key. Existing lock prevents concurrent revocation during an owned run; no immediate cancellation of active sessions. Full ledger refuses new revocations without pruning. No actual login state, automatic credential retirement, secure erasure, full audit history or production deployment.


## SessionVault revocation witness and recovery

The local revocation ledger now uses v2 after its first new revocation or explicit legacy enrollment. A separate owner-private sibling directory, gc-headless-revocation-witness under the same XDG state root, retains immutable cumulative generations, up to 128. Each generation contains the existing HMAC receipts and integrity envelope. Before primary replacement, the new generation is exclusively published, synced and read back. Generation numbers match receipt counts, subsequent generations must add exactly one receipt and preserve the complete earlier prefix. The first generation may contain a nonempty legacy ledger. No generation is automatically pruned. Ordinary reads verify consistency between the latest witness and primary. Missing/stale primary, missing witness for a v2 primary, corrupt files, divergent generations and unknown witness entries fail closed.

```sh
./bin/gc-headless session witness status
# Optional: enroll a nonempty legacy v1 ledger after reviewing its exact digest.
./bin/gc-headless session witness enroll PRIMARY_SHA256
# Restore only from the verified local witness to a missing or prefix primary.
./bin/gc-headless session witness recover WITNESS_SHA256
npm run test:session-witness
```

Status reports canonical ledger digest(s) and receipt counts, not receipt MACs or keys. Recovery requires the current witness digest and a missing or structurally valid prefix primary. A newer or divergent primary cannot be replaced by an older witness. A corrupt primary or unsafe witness is not automatically overwritten; preserve it for separate recovery investigation. Existing legacy v1 ledgers remain readable until enrollment or the first new revocation. An empty never-revoked vault does not require a witness. Recovery restores policy, not encryption keys or profile files. Back up both directories and independently retain the latest known witness digest; never restore the entire state root to an earlier generation without reviewing revocations. This mitigates loss or rollback of one copy while the other remains current, not whole-machine rollback, hostile same-UID edits or deletion of both copies. Both directories may reside on the same disk, so this is not independent physical backup or a hardware monotonic counter. No automatic recovery, global revocation, complete lifecycle audit or production activation.


## SessionVault portable anchors and authenticated lifecycle evidence

```sh
./bin/gc-headless session anchor export /private/anchor-backups/current.json
./bin/gc-headless session anchor verify /private/anchor-backups/current.json ANCHOR_SHA256
./bin/gc-headless session run reference /private/keys/session.key /private/anchor-backups/current.json ANCHOR_SHA256
./bin/gc-headless session evidence reference /private/keys/session.key
npm run test:session-evidence
```

An anchor is a small private no-overwrite document containing a revocation receipt count and canonical digest of the consistent enrolled v2 ledger. Export returns the SHA-256 of that anchor document. Retain the anchor and its expected digest independently of the state being protected (for example on a separate authorized backup device). Verification requires the independently retained digest, rejects an older or divergent history, and allows an exact prefix followed by additional valid revocations. An optional anchor path/digest pair on session run verifies the history under the same vault lock before execution; ordinary run without the pair is unchanged. Guarded execution does not automatically enforce an anchor on other commands, renew anchors or establish remote key custody. This is explicit external-reference verification, not a hardware counter, remote service, or proof that the supplied anchor is the newest. A caller restoring both ledgers must retain and supply the latest trusted anchor independently. No actual independent-device backup has been provisioned by the local test.

Successful save/import/export/run/checkpoint/rotate/remove/revoke operations append individual immutable, owner-private lifecycle receipts in gc-headless-session-evidence under the same state root. Receipts bind operation, canonical record identity, UTC time and source digest for derivations, authenticated with a domain-separated derived HMAC key. Run clears the encryption-key buffer before browser execution, retaining only the derived evidence key until receipt publication. Derivation receipts bind the destination under its key, not both source and destination keys. No plaintext preferences, key material, arbitrary paths or browser credentials in receipt files. Native evidence NAME KEY_FILE authenticates the current encrypted record and matching retained receipts, sorted by timestamp; a removed record must be recovered before querying its receipts. Up to 256 receipts; ordinary save/import/export/run/checkpoint/rotate preflight capacity; revocation and explicit removal still take effect if evidence publication fails. Receipts are written after the operation, so failed evidence publication may follow a committed action; inspect state before retry. No automatic pruning. This is bounded successful-operation evidence, not a complete or atomic audit log, proof of history completeness, tamper-resistant timestamp, evidence of failed attempts, or global revocation. Deletion or whole-directory rollback is not detected by receipt MACs alone. Preserve evidence and anchors independently. No production changes or real login state.


## RenderFlow structured document rendering

```json
{"version":1,"title":"Example document","paragraphs":["A private note.","Literal markup remains text."]}
```

Save the example to an explicitly selected input file. From the trusted Linux checkout:

```sh
./bin/gc-headless document --input example.json --format png --output example.png
./bin/gc-headless document --input example.json --format pdf --output example.pdf
npm run test:document
```

The native command accepts a bounded regular UTF-8 JSON file (32 KiB, exact field names, no duplicate or unknown fields, title up to 256 bytes, 1–12 paragraphs up to 2048 bytes each). Final symlinks and nonregular files are refused. Only canonical structured text goes through the isolated worker stdin; source path is not passed. Worker independently validates fields and bounds, escapes all text, builds a fixed markup and stylesheet template, disables page JavaScript, denies resource loading and uses the existing verified private-network/masked-home Chromium profile. No URL navigation, HTML input, custom CSS, scripts, images, files, links, authenticated browser state or caller-defined actions. Worker verifies exact title and paragraph text, no active elements, no routed requests and about:blank before publication; host verifies canonical input and observed text digests, isolation and output scope. PNG full-page rendering bounded to 3200 pixels high, 800 wide; use PDF for longer documents. PDF uses A4 pagination. Both artifacts are capped at 2 MiB and published exclusively using existing private synced artifact writer. Output receipt contains input/text/artifact digests and bytes, no document text. Timeout 250ms–45s, existing worker recovery applies; no fallback. Preview only: font coverage, PDF text extraction/accessibility, pixel fidelity and arbitrary website security remain unqualified. Inputs may contain private data; artifact content is not encrypted, owner must choose trusted output directory and backup handling. No production or remote API exposure.


## RenderFlow Studio (local developer preview)

Start the existing owner-local service with --policy isolated-only and pair the existing console using its private pairing file. RenderFlow Studio offers editable note/report/letter starter templates, title and 1–12 paragraph fields, byte counters, PNG/PDF selection, clear draft and explicit submission. Templates are built-in starters, not saved personal documents. Drafts live in the tab, not browser storage. Submitted document content passes through the paired console and Unix service to the isolated worker. No document text is retained in job metadata; rendered artifacts remain in memory until explicit removal, lazy ten-minute retention expiry or service shutdown. Downloads are not encrypted. No remote access, network navigation or automatic synchronization.

POST /v1/documents/png or /v1/documents/pdf accepts the same strict v1 document object as the CLI, max 32 KiB. The paired console forwards via POST /console/documents/png or /console/documents/pdf. Both enforce existing authentication, origin boundaries and exact field validation. Successful admission returns HTTP 202 with kind document; fixed Chromium isolated profile and 45-second deadline, one shared active worker, eight retained jobs, existing recovery and cancellation. The Go SDK provides SubmitDocument and DocumentReceipt. Existing job lookup/delete/artifact routes apply; SDK verifies artifact digest on download, console uses verified SDK artifact. Document jobs are excluded from fixture-only visual comparisons and persistent baseline storage both server-side and in the pickers. Service discovery scope is now controlled-local (worker receipt scopes remain unchanged). No HTML input, scripts or external destinations. Independent accessibility, visual fidelity, arbitrary browsing/egress policy, secure artifact encryption and full isolation review remain outstanding.

```sh
npm run build:console
npm run test:render-studio
```


## DestinationGuard (offline policy simulation)

```sh
./bin/gc-headless destination evaluate examples/destination/policy.json examples/destination/scenario.json
npm run test:destination
go test ./internal/destination
```

The evaluator consumes two explicit local regular JSON files, each at most 16 KiB, no final symlink, duplicate/noncanonical/unknown fields, trailing values or excessive nesting. Policy version 1 contains up to 16 exact canonical HTTPS URLs; empty list denies all. URLs require lowercase ASCII DNS names with an alphabetic TLD and explicit absolute path. No wildcard, IP literal, IDN, explicit port, query, fragment, userinfo, percent escape, dot segment, repeated slash or reserved local suffix. Paths use a deliberately narrow unreserved ASCII alphabet. Scenario version 1 supplies one to four hops (initial destination plus at most three redirects), each with an explicit URL, one to eight distinct canonical IPv4 answers and a synthetic observed peer. Every destination must exactly match the allowlist, every redirect stays on the initial hostname, and repeated URLs are denied. All DNS answers must pass conservative exclusions; the numerically smallest permitted answer is the deterministic connection pin. The supplied peer must match that pin. IPv6, IPv4-mapped IPv6 and all special-use blocks listed in the implementation are denied, including globally reachable special-purpose anycast ranges. Reference: https://www.iana.org/assignments/iana-ipv4-special-registry (registry last updated 2025-10-09; reviewed 2026-12-08). The list is conservative and static, not a proof of routability or ownership.

Output is a sanitized decision, reason code, checked hop count and networkEnabled=false. Successful simulation returns zero; denied policy returns nonzero with a decision; malformed input returns nonzero. Example IP addresses and peer observations are synthetic, not actual DNS results or connections. The package deliberately has no resolver, socket dialer, HTTP client, browser proxy or network permission change. This is a policy-model qualification, NOT actual SSRF or DNS-rebinding protection. Future transport must resolve via a qualified resolver, pin the actual connection to the validated address, verify actual peer, enforce TLS hostname/certificate validation, validate each redirect and subresource, disable environment proxy/fallback, enforce independent egress and cover time/byte/concurrency quotas. No real network traffic, remote API, production activation or arbitrary navigation.


## DestinationGuard restricted HTTPS transport (internal qualification)

```sh
go test -race -v ./internal/destination
```

The internal transport foundation shares the offline evaluator's exact URL and IPv4 pin-selection rules. A supplied resolver must honor cancellation and return all applicable address observations; the transport itself provisions no resolver and makes no DNS trust claim. Requests use fully qualified DNS names for lookup, reject every disallowed or duplicate answer, choose the numerically smallest allowed IPv4 address, and dial only that numeric address on TCP port 443. The actual kernel-reported socket peer IP and port must match before TLS. TLS preserves the canonical DNS hostname for SNI and certificate validation, requires TLS 1.2 or later and uses system trust roots. No environment proxy, implicit DNS fallback, connection reuse, HTTP/2, caller-supplied headers, credentials, cookies or automatic redirect following. Every redirect must be absolute, canonical, explicitly allowed and same-origin, with fresh validated resolution; at most four hops. No URL or remote error details are emitted by the fetch entry point.

Only HTTP 200 UTF-8 text/plain responses are accepted; compressed or other media types are rejected. Response header limit 16 KiB, body limit 64 KiB, three-second dial/TLS/header limits, ten-second total context. Body contents are untrusted text, not browser HTML. No public fetch command, API, service or browser caller is wired to this internal function. Tests exercise actual TCP/TLS against disposable loopback HTTPS servers using test-only roots and lower-level pins; the normal fetch policy rejects loopback. Synthetic resolver and redirect tests are not live public-network qualification. Independent egress enforcement, qualified DNS resolver custody, real public-site transport validation and mandatory platform integrations remain prerequisites. No production network permission changes.


## DestinationGuard encrypted DNS adapter (internal qualification)

```sh
go test -race -v ./internal/destination
go test ./internal/destination -run '^$' -fuzz FuzzDNSResponse -fuzztime 3s -parallel 2
```

The internal resolver constructor requires an explicitly authorized numeric IPv4 endpoint on TCP 853, a canonical DNS certificate identity, and explicit trust roots cloned at enrollment. Resolver infrastructure may be an explicitly enrolled RFC1918 or permitted public IPv4 address; that exception does not apply to website destinations or DNS answers. No default resolver, system resolver/hosts lookup, provider discovery, plaintext fallback, proxy or external service configuration. The connection verifies the actual TCP peer and TLS hostname/trust with minimum TLS 1.2 before sending a query. Each lookup is a fresh length-framed DNS-over-TLS exchange with a random transaction ID, fully qualified canonical name, three-second context deadline and 4096-byte frame bound. Framing reference: RFC 7858 (https://www.rfc-editor.org/rfc/rfc7858.html), RFC 1035.

This intentionally narrow profile queries A/IN only, accepts the exact echoed question and one to eight A/IN answers with the exact original owner, literal owner or exact pointer to the question. No general compression traversal, CNAME, AAAA, other record types, authority/additional sections, truncation, error responses, mismatched ID/question, or trailing bytes. All returned IPv4 addresses are screened by existing DestinationGuard policy before pin selection. This is not a general-purpose DNS implementation; many legitimate replies are intentionally refused. No AAAA query or assertion about an unqueried IPv6 RRset; IPv6 connections remain prohibited. TLS authenticates the enrolled resolver, not authoritative DNSSEC signatures. Resolver custody, upstream DNSSEC, public-network operation, and independent egress remain unqualified. No production caller, resolver enrollment, browser permission changes or host-wide DNS settings. AdGuard Home remains the ecosystem's existing DNS authority.

Actual disposable loopback TLS DNS tests use generated test-only certificates, verify framing, exact question, selected pin in a simulated HTTPS request, invalid certificate/hostname, mixed private answers, frame bounds and cancellation. The normal constructor refuses loopback and arbitrary port; lower-level test helper uses ephemeral ports only. Synthetic public DNS answers never receive network requests.


## DestinationGuard local egress qualification

```sh
python3 -B workers/test-egress.py
python3 -B workers/verify-egress.py
```

The diagnostic starts ten bounded disposable systemd user units with PrivateNetwork=yes and verifies a different network namespace with only loopback. It exchanges synthetic bytes with two test-owned listeners. The baseline must permit both addresses; a separate unit requests IPAddressDeny=any and IPAddressAllow=127.0.0.1/32 and must allow the designated address while denying the other. A separate single-threaded Linux x86_64 Landlock ABI >=4 probe applies an irreversible TCP bind/connect ruleset after establishing the test listeners: one destination port permitted, a different port and new explicit bind denied, and forked child denial inherited. No host firewall or DNS changes. Unique unit names, finite resource and runtime limits, exact-unit cleanup attempts. The gate fails with exit 2 for missing or failed local qualification; even all local probes passing cannot activate production egress. This is a diagnostic, not a production sandbox or a privileged policy installer. Landlock covers TCP ports, not IP address identity, and this probe does not establish UDP, IPC, inherited-descriptor, namespace escape or combined production confinement. On the tested laptop, systemd 255 accepted the IP filter settings but allowed the denied loopback address; Landlock ABI 8 passed port/bind/inheritance tests. Do not enable network fetching based on that result. See https://www.freedesktop.org/software/systemd/man/255/systemd.resource-control.html and https://www.kernel.org/doc/html/latest/userspace-api/landlock.html.

The development egress qualification also includes a separate private-network socket-family creation baseline and filter probe (IPv4/IPv6 TCP/UDP; Unix socket creation control; fork inheritance). It never enables production networking. See SECURITY.md.

A separate Landlock ABI >=6 abstract Unix stream-socket scope diagnostic requires a working pre-scope endpoint, explicit denial to that endpoint after confinement, successful same-domain exchange, and fork inheritance. It never contacts existing sockets. Pathname Unix sockets and inherited connected descriptors remain unqualified.

Pathname Unix stream-socket diagnostic uses two exclusively created owner-private host-side test peers, baseline in a private-network AF_UNIX-only unit, and a separate unit with InaccessiblePaths masking one fixture directory. Require both baseline exchanges, a distinct mount namespace and permitted/denied exchange in the masked unit, then both host-side positive controls after it. No existing host sockets are contacted. Does not qualify general host filesystem masking, alternate socket paths, descriptor passing, signals or a production worker.

Separate startup descriptor diagnostic compares two bounded single-threaded Linux procfs observations, requires exactly descriptors 0/1/2 with pipe or /dev/null types, and refuses every additional open handle or socket stdio. Actual disposable exec controls cover clean launch, inherited synthetic socket, socket stdin and extra temporary file. The diagnostic is an admission observation only, not runtime descriptor revocation, Chromium launch integration or protection against subsequent SCM_RIGHTS descriptor receipt.

Combined offline synthetic control: a single additional private-network AF_UNIX-only masked unit checks initial descriptor admission and NoNewPrivs, pathname masking, irreversible Landlock abstract socket scoping, then pathname masking and direct/fork socket-family denial again, and final descriptor admission. Requires independently successful baseline controls and post-fixture reachability. Reports combined_offline_control_qualified separately from production egress; chromium_worker_qualified is always false. Does not launch a browser or change the installed worker profile.


## DestinationGuard one-way text handoff (test-only qualification)

The parent test receives UTF-8 plain text from a disposable loopback HTTPS server using the existing pinned transport and test CA. It closes the response and passes only bounded text bytes to a distinct private-network systemd user unit through stdin. The test helper has no request, connector, proxy or browser interface. It checks the existing descriptor admission rule, NoNewPrivs and seccomp mode, and requires EPERM for IPv4/IPv6 TCP/UDP, Unix stream/datagram socket creation and socketpair creation before and after input. A reviewed x86-64 io_uring_setup null-parameter probe must return EPERM; this is refusal evidence, not proof of independent io_uring enforcement. The unit configures the systemd @network-io and io_uring syscall deny list, time/memory/task bounds, clean child environment and exact-unit cleanup. Only an exact byte-count/digest receipt is emitted. Invalid UTF-8 and >64 KiB payloads return nonzero without a receipt. The text is never executed.

```sh
python3 -B workers/test-pipe-handoff.py
GC_HEADLESS_PIPE_QUALIFY=1 go test -race -count=2 -run '^TestPipeHandoffQualification$' -v ./internal/destination
```

The second command is opt-in for the qualified Linux x86-64 systemd user-manager environment; ordinary hosted Go tests skip it. The parent binds a test-owned loopback TLS listener and does not contact external addresses. The helper is test-only; no production broker, real resolver enrollment, independent parent IP confinement, general IPC/filesystem confinement or Chromium compatibility is established. The worker never receives a network socket or arbitrary request authority. Existing browser network restrictions are unchanged. Even successful tests do not grant production networking.


## DestinationGuard disposable IPv4 address-policy qualification

```sh
python3 -B workers/test-address-namespace.py
python3 -I -B workers/verify-address-namespace.py
```

The first command verifies the fail-closed decision and strict receipt parser; the second is a nonroot Linux host-specific test, requiring existing util-linux unshare/setpriv, iproute2 and permitted user/network namespaces. No installation, elevated host privileges or host policy changes. The supervisor establishes a new user and network namespace, checks a single mapped nonroot owner and namespace separation, and verifies only loopback via namespace-scoped netlink (a previously mounted sysfs can still show host devices). It brings up only the disposable loopback device. Two test-owned listeners on the exact same ephemeral TCP port at 127.0.0.1 and 127.0.0.2 must both accept a synthetic exchange before routing policy changes. A restricted client runs with empty effective/permitted/inheritable/bounding/ambient capabilities and NoNewPrivs=1. Inside the new namespace only, a rule allows the first address through the local table, followed by a prohibit rule. The second restricted client must fail to remove the prohibit rule, still reach the allowed endpoint, receive a permission denial for the forbidden endpoint, and leave the namespace policy unchanged. Exact listener counts and unchanged host IPv4 policy are required. No host firewall edits, public routes, physical interfaces or persistent network namespace. A failure returns exit 2 and never enables networking.

This qualifies actual same-port IPv4 address-specific route enforcement in a local isolated topology, independently of systemd's previously ineffective user-level IP filter. It is not a production network broker, general packet filter, IPv6/UDP/IPC confinement, namespace-escape proof, or independently qualified public-network topology. No real resolver, transport or Chromium integration is activated. Both local success and failure retain production_egress_qualified=false and network_enabled=false. Hosted CI runs the pure gate tests, not the host-specific namespace test.
