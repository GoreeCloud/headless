# Security

This developer preview accepts no arbitrary websites, scripts, credentials, or incoming connections. Do not use it for untrusted content or multi-tenant workloads. Do not disable sandboxing to make a test pass. Browser contexts and route interception are not tenant or egress security boundaries. Process-tree containment, SSRF defense, authenticated authorization, resource quotas, secrets handling, and security review remain prerequisites for expanding scope. Report security issues privately through GitHub's security reporting if available; do not publish secrets or sensitive exploit evidence in issues.

## Worker lifecycle
Private per-worker scratch cleanup, bounded deadlines and graceful cancellation through Playwright are implemented for fixed fixtures. Playwright spawns detached browser process groups; a Node timeout alone does not guarantee full descendant cleanup. Chromium sandbox is explicitly required; Firefox and WebKit defaults are not independently qualified for untrusted content. No weakening of engine or host controls is supported. Network namespace integration must pass with browser sandbox enabled before broader inputs are accepted.
