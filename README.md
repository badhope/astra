<div align="center">

<img src="web/public/logo.png" width="84" alt="Astra logo" />

# Astra

**An AI gateway and an Agent workspace, built as one product.**

<p>
<a href="./README.zh-CN.md">简体中文</a> · <strong>English</strong>
</p>

<p>
  <a href="https://starbridge.badhope.top/p/badhope/astra"><img alt="StarBridge 星桥 · 本站帮点" src="https://starbridge.badhope.top/badge/1.svg" /></a>
</p>

</div>

> **License** — Astra is open source under AGPL-3.0. You may use, self-host, modify and commercially operate it under the AGPL-3.0 terms (including source disclosure and preserving upstream attribution). For commercial support, private feature development or brand licensing, contact the maintainers.

Astra puts two pieces of infrastructure that usually live apart into one codebase: an OpenAI-compatible model gateway and a Codex-style Agent workspace. One account covers model access, API keys, balance, usage records and agent conversations. Operators can run the gateway as an API relay, keep it open for users, or close the relay channel later and switch to a subscription-only Agent service without rebuilding the Agent layer.

The gateway side and the Agent side are intentionally decoupled. A user can bring their own upstream URL and API key for chat and Agent tasks, while still using Astra's marketplace, wallet and developer tools independently.

## What makes Astra different

- **Gateway plus Agent, not a relay with a chat box bolted on.** Routing, quotas, billing, cache accounting, channel health checks and the Agent runtime live in the same project. They share accounts and records, but their model endpoints are configured separately.
- **A marketplace backed by real traffic.** Every model and route shows pricing, cache-hit behavior and measured output speed. The live instance currently compares 200+ models across 200+ routes, with a throughput board computed from successful requests rather than vendor claims.
- **An Agent that can carry a task through.** The engine supports planning, configurable step limits, loop detection, sandboxed file and shell tools, web search/fetch, browser automation, skills, MCP servers, subagents and agent teams, project workspaces, checkpoints, artifacts, approval prompts, context compaction, scheduled tasks, and GitHub/CI hooks.
- **Built for day-two operations.** One-click API key setup, request logs, quota and finance views, channel probes, customer tickets, alert notifications, and an admin view that traces each channel to its upstream and remaining balance.
- **Not locked to one business model.** Keep the relay as a gateway, or disable the relay channel and run the Agent as a subscription workspace. The codebase does not tie the Agent to a single billing mode.

## Inside the product

### Start from chat, browse the marketplace, or go straight to the API

![Astra overview](docs/astra/overview.png)

### Compare models by price, cache hit rate and measured speed

![Astra model marketplace](docs/astra/marketplace.png)

![Astra speed leaderboard](docs/astra/speed.png)

### Hand multi-step work to the Agent workspace

![Astra Agent workspace](docs/astra/agent.png)

The same input box handles quick questions, code and file tasks, and longer Agent runs. Chat and Agent traffic can use your own upstream configuration, keeping your keys separate from Astra's gateway keys.

### OpenAI-compatible onboarding with a real verification path

![Astra API documentation](docs/astra/docs.png)

Astra exposes an OpenAI-compatible `/v1` endpoint and a guided path from creating a key, copying the endpoint, choosing a model from the marketplace, to testing a live request.

## Architecture at a glance

| Layer | Responsibility | Main locations |
| --- | --- | --- |
| Gateway | Model routing, channel adapters, protocol conversion, quotas, billing, request logging | `relay/`, `relaykit/`, `controller/` |
| Agent | Planning, tool loop, sandbox, MCP, skills, subagents, workspaces, checkpoints, schedules, GitHub/CI | `controller/astra_agent*.go`, `cmd/astra-agent/`, `service/` |
| Console | Chat, marketplace, wallet, points, API onboarding, settings and admin pages | `web/` |
| Clients | Electron desktop shell (Windows/macOS/Linux), VSCode extension, installable PWA | `electron/`, `vscode-extension/`, `web/public/manifest.webmanifest` |
| Operations | Channel and pricing management, finance views, notifications, tickets, health checks | `controller/astra_*.go`, `model/` |

The repository also keeps shared packages for plugin integration (`pluginkit/`), relay conversion (`relaykit/`) and token accounting (`tokenkit/`).

Project completeness plans: [Gateway](./docs/astra/GATEWAY_COMPLETENESS_PLAN.md) · [Agent Harness](./docs/astra/AGENT_MATURITY_PLAN.md) · [Combined](./docs/astra/COMPLETENESS_PLAN.md) · [Versioning](./docs/astra/VERSIONING.md).

Compliance readiness: [SOC 2 / ISO 27001 readiness package](./docs/astra/compliance/README.md). Desktop packaging and signing: [electron/README.md](./electron/README.md). VSCode extension: [vscode-extension/README.md](./vscode-extension/README.md).

## Quick start

Requirements:

- Go 1.26.10 or later
- Bun 1.4 or later (for the console)
- Node.js 22+ if you run frontend tooling outside Bun

Build from source:

```bash
git clone https://github.com/badhope/astra.git
cd astra
cp .env.example .env
# Set at least the session secret, database path/DSN and listen port in .env
./build.sh
./build/astra
```

`build.sh` builds the frontend into `web/dist` when it is missing, then embeds it into the Go binary and writes `build/astra`. To build the container image instead:

```bash
docker build -t astra .
```

The default container port is `3000`. For a local production-like deployment, put Astra behind a reverse proxy with TLS and pin the session secret before exposing it.

Desktop installers are built and signed in CI from the same tag (see above links); the mobile install path is the existing PWA with Web Push.

One-command Docker Compose deployment (builds Astra locally, starts PostgreSQL + Redis + Astra):

```bash
# Change the default passwords in docker-compose.yml first
docker compose up -d --build
# Open http://localhost:3000
```

### Agent sandbox network egress

Agent shell and Python tools run inside a systemd sandbox. Direct network access is blocked (`IPAddressDeny=any`); the only allowed outlet is the local egress proxy at `127.0.0.99:3128`.

The proxy enforces a domain allowlist (GitHub, PyPI, npm, Go, crates.io, Debian/Ubuntu mirrors by default), allows only ports 80/443 and rejects private, loopback, link-local and cloud metadata addresses. To install it on a systemd host:

```bash
sudo ./scripts/install-egress-proxy.sh
curl --noproxy '*' http://127.0.0.99:3128/__health
```

Customize allowed domains with `ASTRA_EGRESS_ALLOW=github.com,pypi.org` in the systemd service (or `systemctl edit astra-egress-proxy`). See [docs/astra/SANDBOX_NETWORK.md](./docs/astra/SANDBOX_NETWORK.md) for details.

`astra-agent eval`-style benchmark runs use `cmd/astra-agent-eval`; sample tasks and CI usage live in [docs/astra/evals/README.md](./docs/astra/evals/README.md) with `docs/astra/evals/smoke.json`.

### Standalone Agent worker

The API process runs an in-process Agent worker by default. For isolated scaling, run a standalone worker with the same binary:

```bash
NODE_TYPE=slave ASTRA_AGENT_WORKER_NAME=worker-a ./astra agent-worker
```

The worker shares the database queue, registers itself in the worker table, and drains gracefully on SIGTERM. Set `ASTRA_AGENT_WORKER_DISABLED=1` on API instances when all execution should move to standalone workers. For multi-host workers, mount the same workspace/artifact volumes (`/var/lib/astra-agent-runs` and `/opt/astra/agent_artifacts`) on every host.

## Live demo

The running instance is available at [astra.badhope.top](https://astra.badhope.top). It is currently Chinese-first; this repository's English README is the default entry point for international readers.

## Repository map

```text
cmd/astra-agent/          Standalone Agent CLI entry
controller/            HTTP controllers, account/billing/Agent endpoints
relay/                 Upstream model adapters and routing
relaykit/              Relay conversion helpers
service/               Business services, background jobs and integrations
model/                 Data models and persistence helpers
router/                API route registration
web/                   React console, marketplace and Agent UI
docs/                  Developer and product documentation
web/public/logo.png    Astra mark used by the console
```

## License and attribution

Astra is built on top of [New API](https://github.com/QuantumNous/new-api) and retains its GNU Affero General Public License v3.0 terms. See [LICENSE](./LICENSE) and [NOTICE](./NOTICE) for the full license and required attribution. The interface keeps the upstream attribution required by the NOTICE:

> Frontend design and development by New API contributors.

Astra-specific additions are distributed under the same GNU Affero General Public License v3.0 terms unless otherwise stated. Commercial use is permitted under AGPL-3.0; commercial support, custom development, or brand/logo licensing can be arranged separately with the maintainers without changing the code license.