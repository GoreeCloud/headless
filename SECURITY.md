# Security

This developer preview accepts no arbitrary websites, scripts, credentials, or incoming connections. Do not use it for untrusted content or multi-tenant workloads. Do not disable sandboxing to make a test pass. Browser contexts and route interception are not tenant or egress security boundaries. Process-tree containment, SSRF defense, authenticated authorization, resource quotas, secrets handling, and security review remain prerequisites for expanding scope. Report security issues privately through GitHub's security reporting if available; do not publish secrets or sensitive exploit evidence in issues.

## Worker lifecycle
Private per-worker scratch cleanup, bounded deadlines and graceful cancellation through Playwright are implemented for fixed fixtures. Playwright spawns detached browser process groups; a Node timeout alone does not guarantee full descendant cleanup. Chromium sandbox is explicitly required; Firefox and WebKit defaults are not independently qualified for untrusted content. No weakening of engine or host controls is supported. Network namespace integration must pass with browser sandbox enabled before broader inputs are accepted.

## Local API boundary
Owner-only Unix socket and token directory; random 256-bit bearer token, constant-time comparison, localhost Host and Origin rejection, no CORS, no TCP listener. Fixed request schema, 4 KiB body limit, bounded HTTP timeouts, one worker, eight retained jobs, memory-only artifacts, sanitized errors and attachment-only retrieval. No general website input. Same-UID processes remain within the trust boundary. Token is not a substitute for GoreeCloud Identity, multi-tenant security, or independent browser egress/resource containment. Do not expose via a reverse proxy.

The local client checks current-UID ownership, directory/socket/token permissions, opens token without following symlinks, uses Unix-only transport and refuses redirects. Trusted runtime parent directories and same-UID processes are in scope of trust. Artifacts verified against job receipts before exclusive writes. No browser bridge or TCP exposure.

## Explicit local console
Separate opt-in IPv4 loopback bridge on a random port, exact Host, Origin validation on mutations and foreign-origin rejection, random 256-bit console bearer held in tab memory, no CORS or cookies, no-store, CSP and fixed assets. The Unix API token is never exposed to the browser. Fixed job routes only; digest-checked artifact attachment. Pairing is owner-local; same-UID processes and trusted checkout assets are trusted. Do not proxy or expose the preview. Disconnect is tab-local; stop the bridge to invalidate its pairing token. Browser download location/overwrite behavior is browser-managed, unlike CLI exclusive writes.
