# Security

This developer preview accepts no arbitrary websites, scripts, credentials, or incoming connections. Do not use it for untrusted content or multi-tenant workloads. Do not disable sandboxing to make a test pass. Browser contexts and route interception are not tenant or egress security boundaries. Process-tree containment, SSRF defense, authenticated authorization, resource quotas, secrets handling, and security review remain prerequisites for expanding scope. Report security problems to GoreeCloud Support, as described under [Report a problem](#report-a-problem).

## Worker lifecycle
Private per-worker scratch cleanup, bounded deadlines and graceful cancellation through Playwright are implemented for fixed fixtures. Playwright spawns detached browser process groups; a Node timeout alone does not guarantee full descendant cleanup. Chromium sandbox is explicitly required; Firefox and WebKit defaults are not independently qualified for untrusted content. No weakening of engine or host controls is supported. Network namespace integration must pass with browser sandbox enabled before broader inputs are accepted.

## Local API boundary
Owner-only Unix socket and token directory; random 256-bit bearer token, constant-time comparison, localhost Host and Origin rejection, no CORS, no TCP listener. Fixed request schema, 4 KiB body limit, bounded HTTP timeouts, one worker, eight retained jobs, memory-only artifacts, sanitized errors and attachment-only retrieval. No general website input. Same-UID processes remain within the trust boundary. Token is not a substitute for GoreeCloud Identity, multi-tenant security, or independent browser egress/resource containment. Do not expose via a reverse proxy.

The local client checks current-UID ownership, directory/socket/token permissions, opens token without following symlinks, uses Unix-only transport and refuses redirects. Trusted runtime parent directories and same-UID processes are in scope of trust. Artifacts verified against job receipts before exclusive writes. No browser bridge or TCP exposure.

## Explicit local console
Separate opt-in IPv4 loopback bridge on a random port, exact Host, Origin validation on mutations and foreign-origin rejection, random 256-bit console bearer held in tab memory, no CORS or cookies, no-store, CSP and fixed assets. The Unix API token is never exposed to the browser. Fixed job routes only; digest-checked artifact attachment. Pairing is owner-local; same-UID processes and trusted checkout assets are trusted. Do not proxy or expose the preview. Disconnect is tab-local; stop the bridge to invalidate its pairing token. Browser download location/overwrite behavior is browser-managed, unlike CLI exclusive writes.

## Isolated Chromium preview
Explicit systemd user transient service, unique random unit, private network namespace, verified loopback-only interfaces, 768 MiB memory, 128 tasks, CPU quota 100%, NoNewPrivs, bounded runtime and cgroup stop. Worker verifies actual kernel settings before running, no unisolated fallback. Environment cleared for Node, minimal allowlist. Systemd user manager and trusted checkout/host remain trusted. ProtectSystem=strict and ProtectHome=tmpfs, narrow read-only runtime binds, writable scratch exception and actual mount receipt verification hide the original home and checkout and protect selected runtime inputs from writes. Other locations may still be readable. Special mounts, other host filesystem locations, same-UID trust, disk limits and crash recovery remain unqualified. The local API and console support explicit isolated jobs; isolated-only rejects standard and missing profiles. Cleanup uncertainty blocks further admission for that running service. No arbitrary browsing or tenant isolation.

Workflow plans are fully validated before execution, explicit policy/profile, 16 KiB input, at most four sequential fixed JSON fixture steps and 90 seconds summed deadlines; no arbitrary URLs, scripts, file outputs, automatic retries or remote workflow submission. Stop on first failure; preserve scratch on uncertain unit cleanup.

## Durable recovery gate
Owner-private lock and fsynced isolated-unit journal before launch; check on service startup and all fixture workers sharing the configured local state directory. No silent same-boot reset, no malformed record fallback, no automatic reboot or deletion of potentially active scratch. Acknowledge only after a different boot and confirmed exact unit absence. Standard worker descendants, full power-loss recovery, persistent job state and same-UID adversaries remain unqualified. Changing XDG_STATE_HOME is not a recovery mechanism.

## Authenticated workflows
POST /v1/workflows and scoped console submission reuse the fixed-plan parser, local authentication, strict Origin/Host boundary, one active job/8 retained records, cancellation and recovery interlock. Isolated-only service requires isolated-only plan and each step isolated Chromium. Workflow errors preserve cleanup sentinel identity and latch admission on uncertainty; no fallback or retries. Each step acquires the shared state-directory worker lock. No persistent plans/history, arbitrary navigation, workflow code or remote endpoint.

## VisualGuard
Bounded local PNG comparator; authenticated retained-job comparison accepts only distinct successful PNG IDs and an explicit bounded threshold, verifies input digests and 800x600 fixture dimensions, one comparison at a time and bounded mask response. Existing Host/Origin and bearer boundary. No paths, uploads or remote requests in API. No persistent baselines. CLI artifact output is complete-file exclusive publication within a trusted local destination parent.

## Persistent library
Explicit owner-local CLI saves, immutable names, 16 records per kind, private 0700 directory / 0600 regular non-symlink files with single link, nonblocking exclusive lock, validated payload digest and bounded records. Complete-file publication, directory sync and readback; unknown entries or corrupt inventory block saves/listing. Digest is not authentication against same-UID writers. Baseline capture only through fixed-fixture worker with recovery gate; manual ChangeSense check preserves baseline and requires matching browser/adapter provenance. Digest-bound explicit removal only. No encryption at rest, remote APIs, automatic replay or synchronization.

## Authenticated persistent library
Existing owner-local bearer and console Host/Origin gates protect library metadata and action-specific JSON; bounded strict parsing, no arbitrary paths or uploads. Baseline saves/checks use successful retained PNGs with verified digest and fixture evidence. Saved workflow execution reuses existing admission and isolation policy; no auto-replay or downgrade. Removal requires exact record digest. Same-UID trust, plaintext local storage and private directory limits remain unchanged. No automatic scheduling or remote endpoint.

## ChangeSense foreground monitor
Explicit configuration pins isolated baseline digest, interval 60–86400 seconds and exact threshold. No auto-start or catch-up replay. Bounded 32-entry private history, durable attempt reservation, exclusive check lock and recovery gate; failed checks preserve episode state. State digest detects accidental corruption, not malicious same-UID changes. Explicit retained-event export and publication only; fixed loopback Notify endpoint, bounded response, no proxies/redirects or automatic retries, private scoped token file, minimized generic payload, verified acceptance receipt. No live delivery qualification, persistent outbox, encryption or production monitoring.

## Named ChangeSense schedules
Up to eight named schedules plus the legacy default; independent bounded state and histories with one shared exclusive monitor lock, existing library and recovery gates. Named authenticated management accepts bounded strict JSON and configure/pause/resume/interval only, no execution or publisher credentials. Interval changes require pause. No schedule overwrite or automatic background orchestration. Live repeat interval and graphical management verified in temporary test state. Durable event outbox and live Notify qualification remain open.

## Dispatcher and durable event outbox
Explicit foreground dispatch revalidates due schedules under existing locks and stops on error. New events atomically committed with check state, 64 pending per schedule, fail closed at capacity; topic pinned before explicit fixed-loopback publication. Verified acceptance records cursor and retires pending event, uncertainty retains pending state. No automatic retry or credential storage; legacy history events not automatically replayed. No real Notify listener qualified or production activation.

## Graphical outbox and live Notify qualification
The paired console and typed SDK preserve pending event/acceptance metadata on the existing authenticated schedule routes. No publish action or publisher token input. Pinned Notify service tested in a private network namespace, temporary state and scoped synthetic credentials; actual SQLite API authorization, idempotent replay, acceptance retirement and retrieval verified. Not production delivery qualification.

## SessionVault preference foundation
Explicit owner-local CLI only, bounded immutable preferences, AES-256-GCM random nonce, authenticated format/name/time context, external private raw random key file and encrypted backup/import. No cookies, passwords, existing profiles, authenticated sessions or automatic browser restoration. Visible metadata is unauthenticated until key verification. No key recovery, memory protection, same-UID isolation, secure erasure or cryptographic audit claim. No production data.

## SessionVault preference execution
Native explicit authenticated run passes only two bounded non-secret preference enums to isolated Chromium fixed fixtures. No encryption key/path, profile name, encrypted record, cookie or login data crosses that worker argument boundary. Independent actual locale/media-query receipt, ordinary fixture receipt exclusion, existing masked-home and worker recovery gate. No browser persistent state, key-provider connection or automatic execution. Preference enums and authorized receipt are visible; no full process-memory protection claim.

## SessionVault controlled lifecycle
Explicit digest-bound checkpoint from v1 preference-only record produces v2 encrypted enum for one fixed non-secret synthetic browser marker on reserved .invalid origin; no navigation, arbitrary cookie/storage input or real credentials. Actual browser context observation before/after, host-verified receipt, existing isolation and recovery. Rotation creates separately named immutable record with distinct key and fresh nonce, validates readback, preserves old record/key, no automatic retirement or global revocation. Existing 16-record capacity and same-UID/trusted-parent assumptions. No production custody or actual authenticated session restoration.

## SessionVault expiration and inventory
Optional v2 envelope authenticates absolute expiration; v1 unlimited compatibility. Run/checkpoint/rotation refuse expired or insufficient lifetime, bound worker timeout and preserve deadline across derivation and encrypted backup restore. Recovery operations remain key-authenticated after expiration. Local wall-clock policy, not global revocation or anti-rollback; cleanup may continue past deadline. GET-only paired metadata inventory, no key/ciphertext/plaintext or execution action, visible metadata unverified until native key authentication. No production credentials or provider integration.

## Local revocation
Record-specific explicit key/digest-bound revocation, canonical authenticated context+ciphertext identity, HMAC receipt, private 128-entry integrity ledger with synced atomic readback. Run/checkpoint/rotate refuse matching revoked records and malformed ledger; verify/export/import/remove remain recoverable. Reformatting and reimport cannot bypass intact local ledger. No global/lineage revocation, anti-rollback, authenticated completeness, active-run cancellation or same-UID adversary guarantee. Console metadata only.

## Local revocation witness
Version-2 primary requires consistent cumulative witness generations in a separate private sibling directory. Witness published and read back before primary; prefix-only recovery requires exact witness digest. Missing/stale/corrupt single copy fails closed; corrupt primary and divergent history preserved for investigation. Legacy v1 supported until enrollment/new revocation. No whole-state rollback, physical redundancy, authenticated completeness, hostile same-UID or hardware-counter guarantee.

## SessionVault portable anchors and lifecycle receipts
Explicit caller-supplied anchor digest verifies a consistent v2 revocation prefix; optional guarded run checks under vault lock. No automatic anchor requirement, hardware anti-rollback, remote service or latest-anchor guarantee. Individual immutable HMAC lifecycle receipts use domain-separated derived key; bounded 256, no credentials or plaintext preferences. Successful operation and receipt publication are separate; security-critical revoke/remove remain effective on evidence failure. No authenticated completeness, atomic audit, failed-attempt logging or actual independent-device qualification.

## Structured document rendering
Explicit native JSON-only text input, exact fields, bounded UTF-8 and independent worker validation/escaping. Fixed markup/CSS, JavaScript disabled, offline and route denial, existing masked-home private-network Chromium, no arbitrary URL/HTML/script or session state. Exact DOM text and digests verified, bounded PNG height/artifact, exclusive private output. No external content qualification, comprehensive browser exploit containment, font fidelity or PDF accessibility claim.

## RenderFlow Studio
Existing owner-paired local API and origin/authentication rules, strict bounded structured text input at both boundaries, isolated-only document worker, shared admission/recovery/cancel gate, input/DOM/artifact receipt. No draft persistence or document text in job metadata; artifact memory retention is lazy TTL, not secure memory erasure. Downloads unencrypted. Server and UI exclude document jobs from fixture baseline/visual tools. No URL or active content expansion, production activation or general egress qualification.

## DestinationGuard offline model
Exact canonical HTTPS URL allowlist; conservative public IPv4-only screening, all-answer rejection, deterministic pin comparison, same-origin bounded redirect model and sanitized decisions. Strict bounded JSON input. DNS and peer observations are caller-provided synthetic data; no resolution, actual dial, TLS validation or browser egress enforcement. Network remains disabled; no SSRF/rebinding security claim for live transport. Registry reference https://www.iana.org/assignments/iana-ipv4-special-registry.

## Restricted HTTPS transport foundation
Internal-only fetch shares DestinationGuard pin screening; explicit resolver contract, numeric TCP4 port 443, actual peer verification, hostname-bound TLS 1.2+, system trust roots, no proxy/fallback/automatic redirect/reuse, same-origin exact redirect checks, bounded UTF-8 plain text only. Test-owned loopback TLS tests invoke lower-level helper; public policy rejects loopback. No live public DNS or external egress qualification, public fetch API or browser network activation.

## Encrypted DNS adapter
Explicit owner-authorized numeric IPv4 resolver and port 853, explicit cloned trust roots, verified peer and TLS hostname, bounded fresh DNS-over-TLS A/IN exchange. Strict exact question and owner, no generic compression traversal, aliases, AAAA or authority/additional sections. All returned A answers screened; no AAAA query, DNSSEC verification, external resolver activation, system DNS fallback or browser network change. Resolver infrastructure RFC1918 exception is not a website destination exception. Test-only loopback endpoints and certificates.

## Egress qualification gate
Disposable private-network loopback behavior tests distinguish systemd IP address filtering from Landlock TCP port filtering. Fail closed for unsupported/missing/ineffective controls. No production activation even when local probes pass. On qualified laptop, systemd IP rule ineffective; Landlock ABI 8 TCP connect/bind and fork inheritance passed. Full address, UDP/IPC and production broker confinement remain unqualified.

DestinationGuard local egress receipts reject duplicate fields, unexpected shapes and invalid Landlock ABI claims. Receipt validation remains local diagnostic evidence, not production egress qualification.

DestinationGuard DNS enrollment and wire-query creation require an exact canonical DNS hostname, not a path accepted by the separate destination grammar. Local parser hardening only; no production egress permission.

Separate disposable socket-family probes establish IPv4/IPv6 TCP/UDP socket creation before filtering, then require EAFNOSUPPORT after RestrictAddressFamilies=AF_UNIX, with a permitted Unix socket and inherited fork result. Missing/unsupported baseline or filter failure blocks qualification. No external addresses or traffic, no IPC peer, no worker or production configuration change. Does not cover inherited/open descriptors, Unix IPC, all syscalls, or combined broker enforcement; production networking stays disabled.

Abstract IPC scope qualification uses Landlock ABI >=6 and the reviewed x86_64 Linux UAPI scope bit. Only test-created abstract Unix stream sockets inside a verified private network namespace are used. Require pre-scope positive control, explicit EACCES/EPERM outside-domain denial, same-domain positive control and inherited child behavior. This does not cover pathname sockets, connected descriptors, all IPC or combined production confinement. No production worker changes or network activation.

Pathname IPC mask qualification uses temporary synthetic peers only. PrivateNetwork and socket-family restrictions alone are not assumed to isolate pathname sockets. The masked unit must observe a distinct mount namespace, preserve permitted exchange and explicitly refuse the masked path with EACCES/EPERM/ENOENT; pre/post positive controls must prove the masked listener remains reachable in the original context. Unsupported or ineffective masking blocks the aggregate gate. No production profile change or inherited-descriptor assertion.

Startup descriptor admission diagnostic is independently fail-closed: unexpected descriptor types/count, unstable observations or malformed receipts block qualification. It does not close unknown handles or access their targets; synthetic negative controls inspect metadata only. No production worker integration or claim of post-start descriptor confinement.

Combined offline control qualification requires the earlier independent family, IPC, pathname and descriptor probes plus exact evidence from one combined disposable process. This does not assert Chromium compatibility, whole-filesystem isolation, runtime descriptor-receipt prevention or production network qualification. No external destinations or existing host IPC peers are contacted.

The Go worker response decoder requires exact JSON field names, unique keys at each level, all nonoptional evidence fields (including false/zero), no explicit nulls, bounded schema depth and token budget, valid UTF-8, and one complete typed receipt before existing semantic/isolation verification. Unknown fields and aliases fail closed without echoing their contents. This does not authenticate an untrusted worker or qualify Chromium isolation.

## One-way text handoff qualification
Test-only pinned loopback TLS parent and bounded UTF-8 stdin pipe to a private-network seccomp-filtered worker. Startup/final descriptor admission, actual socket/socketpair creation refusal, observed io_uring setup refusal and exact digest receipt. No reusable broker endpoint, production resolver, independent parent IP enforcement, complete syscall/IPC confinement or Chromium qualification. Network activation remains prohibited.

## Disposable IPv4 route-policy qualification
Test-only new user/network namespace with loopback-only netlink inventory, same-port positive/negative listeners, empty client capability sets and NoNewPrivs, exact permitted/denied exchange and failed route modification, unchanged host IPv4 policy. No IPv6/UDP/IPC or public egress qualification, production broker or browser permission changes. Route-policy probe is local evidence only.

## Report a problem

Security problems in Headless go to **GoreeCloud Support**, like those of every GoreeCloud product. Please don't open a public issue.

1. Open the [private form](https://github.com/GoreeCloud/support/security/advisories/new). Only GoreeCloud can read what you write there. You need a GitHub account.
2. Write "Headless", and the version or the commit.
3. Say what happens and how to make it happen again. Leave out passwords, keys and personal data, yours and those of other people.

Support has no server of its own yet. Until it has, this form on GitHub takes its place.
