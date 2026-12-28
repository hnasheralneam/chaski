# Chaski Testing Strategy

Chaski is three programs with one trust story: the single-user agent in `chaski`, the federation server in `chaski-relay`, and the multi-tenant control plane in `chaski-enterprise`. A test belongs to this plan when it would fail if one of these changed without the others: the stored event log, the request surface sent to a model, an approval or credential boundary, a peer or tenant boundary, a rendered answer, or an install/release artifact. Internal structure is worth testing only when an external system can observe it.

`ARCHITECTURE.md` §11 and the README keep the short commands. This document is the full plan: what exists, what must be tested, how to make the tests trustworthy, and how the work is ordered. Section 2 is a snapshot; sections 4 through 10 are the durable requirements.

## 1. Principles

1. **Test observable behavior and stored state.** Check files, tool calls, events, status codes, headers, and rows, not the wording of model answers. Database and state checks outrank prose checks.
2. **A defect leaves a test that would have caught it.** The test name states the invariant, not the implementation. If the old code cannot be kept around to prove the test fails, the pull request says how the failure was reproduced.
3. **A test owns its world.** Database, temporary directory, port, process, browser context, and clock. Tests use `TEST_DATABASE_URL`, never `DATABASE_URL`, and never write to a real `CHASKI_HOME`.
4. **Determinism is the default.** Real models, real Docker, real browsers, real OIDC, and the public network are opt-in layers. The default suite is replayable offline in seconds.
5. **Security is tested as an attack.** Assert the boundary: a request that never leaves, a header the browser cannot execute, a response that does not contain a secret. Do not test security by asking a model to refuse.
6. **Use the real boundary when the boundary is the subject.** Real PostgreSQL for SQL and transaction behavior; real HTTP handlers for auth and CSRF; the real relay for wire behavior. Fakes are for external systems that are expensive, unavailable, or hostile, and every fake has a contract test against the real thing.
7. **Coverage is a map, not a score.** A percentage says where to look. Packages whose failure loses data or widens a trust boundary get dedicated coverage and review; a global threshold is not a substitute.
8. **One promise, one test.** A documented tool, context block, route, environment variable, or protocol frame has a test that names the promise. When the product stops making a promise, the documentation, UI text, and test change in the same commit.
9. **Green means the required CI checks passed.** A test that only runs on one developer's machine is not a test. A known-flaky check is quarantined with an owner and an expiry, not hidden in retries.

## 2. What exists today

The suite is broad in the core and uneven at the edges. At the time of writing there are 102 Go test files and 294 Go test functions in `chaski`, 23 Node tests in `web/test`, six relay tests, and 36 Enterprise tests.

- **Go unit and state suite.** Packages under `internal/` and `cmd/chaski-desktop` use the real store, temporary directories, and the real HTTP handlers. `internal/store/storetest` gives each test an empty PostgreSQL database and skips when `TEST_DATABASE_URL` is unset; it deliberately ignores `DATABASE_URL`. Tests that need a real database include the store, agent, API, peer, wiki, schedule, memory, MCP, and Enterprise suites. `internal/llmtest` is the shared scripted SSE gateway: it records every model request, validates the request shape by default, and is used by the agent, API, and browser suites. `internal/peer` has an in-process `fakeRelay` whose script can change fingerprints between connections and between challenge and ready; `internal/soak/lab` keeps its stricter prefix-reuse gateway.
- **Web suite.** `web/test/*.test.ts` runs under Node's test runner (`npm test`). It covers pure helpers and render output: Markdown block splitting, drafts, commands, theme/palette math, model pickers, desktop helpers, and SSR Markdown. There is no DOM or component-test stack.
- **`chaski-eval`.** A fixed set of small tasks (`cmd/chaski-eval/tasks.go`) in temporary folders and a temporary database, scored against real configured model aliases. Checks look at files, tool calls, and stored state.
- **Soak and live trials.** `internal/soak/...` and `internal/memory/soak*_test.go` are behind the `soak` build tag. They use the scripted lab gateway by default; live model trials need `LIVE_URL`, `LIVE_KEY`, and `LIVE_MODEL`. `internal/soak/REPORT.md` records what was measured and what remained open.
- **Installer tests.** `test/install_test.py` drives the real `install.sh` with rootless Podman containers and removes what it creates. `test/patch_test.py` drives the generated patcher with local fake binaries. `test/team/run.py` overlays a Go test onto the Enterprise checkout so the real Chaski team client talks to the real Enterprise handler.
- **Enterprise suite.** `chaski-enterprise/internal/relay` has unit tests for crypto, token signing, key selection, slug rules, SSE usage extraction, and OIDC claims, plus database tests for wiki spaces, MCP proxying, usage limits, and chat invites. The hardening files `config_test.go`, `ssrf_test.go`, `provisioning_test.go`, and `store_helpers_test.go` cover key persistence, public-only BYOK URLs, username collisions, authoritative admin groups, and derived storage names. `oidc_flow_test.go` drives the real OIDC login, callback, PKCE, nonce, audience, expiry, role sync, admin demotion, and logout code against a fake provider; `docker_hardening_test.go` drives `DockerClient` against a fake engine on a Unix socket and checks the created container payload. `chat_race_test.go` exercises the embedded relay through `ChatBridge`. `testStore`, `testUser`, `testRole`, and `call` in `team_test.go` are the local harness. The relay is a versioned Go module dependency; the vendor tree, sync script, and upstream pin are removed, and Enterprise builds without a sibling checkout. The image starts through `scripts/enterprise-entrypoint.sh` with `tini` and drops root. `deploy/relay-test` is the PostgreSQL 17 + LLDAP + Dex + mock LLM + Enterprise acceptance stack. `run.py` builds the user image, renders Dex, starts the stack with embedded or external chat, seeds LLDAP users and passwords, runs `acceptance.py` against real OIDC logins, and tears down containers, user volumes, and PostgreSQL data.
- **Relay suite.** `chaski-relay/pkg/relay` has end-to-end WebSocket tests for the v1 handshake, invites, channels, DMs, attachments, role scoping, verified members, and revocation, plus `TestWriteAttachmentHeaders` for attachment response policy, `TestSendToDoesNotRaceWithClientRemoval` for the send/removal race, `TestAdminSyncRacesClientChurn` / `TestRevokeNotifiesOtherClientsWhileRecipientDisconnects` for `SyncMember`, `SyncRoleChannels`, and `RevokeMember` during client churn, and `TestSequenceOrderingAndSharedMessageValidation`, `TestSetServerNameAndChannelNormalization`, `TestAttachmentOwnershipDownloadAccessAndPresence`, and `TestAdminManagedAdmission` for current protocol behavior. The protocol module tests fixtures, invite parsing, validation, and document vocabulary. `sendTo` checks membership under the read lock and `handleFrame` works from a member snapshot, so an administrative update does not race frame handling. The relay CI builds with `CGO_ENABLED=0`, checks `install.sh`, and builds the image.
- **CI.** `.github/workflows/ci.yml` runs hygiene checks (gofmt, module tidy, `actionlint`, `staticcheck`, `errcheck`, `govulncheck`, shell and Python syntax, release asset checks), `go vet`, `go test -race ./...` with a PostgreSQL 17 service, the web tests plus build, and the Playwright browser suite, including axe-core accessibility checks. `container.yml` builds the image; `desktop.yml` checks that the built plugin page matches; `release.yml` reruns CI and publishes binaries and checksums. The relay and Enterprise each have their own `ci.yml` hygiene job. Enterprise CI builds and tests a clean copy of the repository in a job with no sibling checkout. Enterprise `release.yml` builds `cmd/chaski-enterprise` and includes `LICENSE`, `THIRD_PARTY_NOTICES.md`, `CHANGELOG.md`, and the relay license resolved from the module. All three repositories define and run their own CI checks.
- **Acceptance smoke.** `deploy/relay-test/acceptance.py` is the automated real-OIDC, real-container acceptance suite driven by `run.py` (also run nightly by the Enterprise `acceptance.yml` workflow). `test/team_smoke.py` remains a Playwright script for a running Enterprise stack. `test/team/run.py` is the cross-repo Go test between the main repository and Enterprise; it needs the sibling Enterprise checkout plus a disposable database. Enterprise consumes the relay as a module dependency; the relay-pair test still uses a sibling relay checkout.

Project folder instruction files (`AGENTS.md`, `CLAUDE.md`) are intentionally not a feature. Their documentation, UI copy, eval task, and tests were removed; the only instruction-like page injected into a personal session is the wiki page `user`, and tests must not promise project files.

### 2.1 Commands

PostgreSQL for database tests, from the repository root:

```bash
docker compose up -d postgres
export TEST_DATABASE_URL='postgres://chaski:chaski@localhost:5432/postgres?sslmode=disable'
```

Main repository:

```bash
go vet ./...
go test ./...                       # database tests skip when TEST_DATABASE_URL is unset
go test -race ./...
go test ./internal/agent -run 'TestStop|TestInterrupt' -v
go test ./internal/store -bench . -benchmem
```

Web (Node.js 22.18 or newer):

```bash
cd web
npm ci
npm test
npm run build
```

Browser (the built web UI embedded in the binary, PostgreSQL, Python Playwright):

```bash
cd web && npm ci && npm run build && cd ..
python3 -m pip install -r test/browser/requirements.txt
python3 -m playwright install chromium
export TEST_DATABASE_URL='postgres://chaski:chaski@localhost:5432/postgres?sslmode=disable'
python3 -m pytest test/browser -q
```

The browser suite includes axe-core accessibility assertions (`test/browser/a11y.py`, with the pinned bundle in `test/browser/vendor/`): `test_a11y.py` checks the login, main, and settings views, and the chat smoke and peer attachment tests check the cards and peer view they exercise.

Hygiene and release checks (run by the CI hygiene job):

```bash
go build ./...
python3 scripts/check-release.py
python3 -m py_compile test/*.py test/team/*.py test/browser/*.py scripts/*.py
sh -n install.sh scripts/*.sh desktop/start.sh
actionlint .github/workflows/*.yml
```

Soak (mock gateway; add `LIVE_URL`/`LIVE_KEY`/`LIVE_MODEL` for live trials):

```bash
go test -tags soak -timeout 60m -v ./internal/soak/... ./internal/memory
```

Evaluation (real model, real token spend; `-home` supplies the model configuration):

```bash
go run ./cmd/chaski-eval -home data -models main -tasks 'fix-failing-test|write-and-run' -parallel 3 -limit 4m -v
```

Installer and patcher:

```bash
python3 test/patch_test.py
podman build -t chaski-insttest:local .
python3 test/install_test.py chaski-insttest:local
ONLY=refusals,direct python3 test/install_test.py chaski-insttest:local
```

Relay:

```bash
cd ../chaski-relay
go test -race ./...
CGO_ENABLED=0 go build ./cmd/chaski-relay
sh -n install.sh
```

Enterprise (self-contained; the relay is a versioned Go module dependency):

```bash
cd ../chaski-enterprise
go test ./...                       # database tests skip when TEST_DATABASE_URL is unset
go test -race ./...
go build ./cmd/chaski-enterprise
```

Real relay pair, from the main repository with a sibling relay checkout at the revision pinned in `test/relaypair/UPSTREAM`:

```bash
python3 test/relaypair/run.py
```

Cross-repo team test, from the main repository with the sibling Enterprise checkout:

```bash
python3 test/team/run.py
```

Enterprise acceptance stack. From the Enterprise checkout with a sibling Chaski checkout and Python Playwright installed:

```bash
python3 -m pip install playwright
python3 -m playwright install chromium
python3 deploy/relay-test/run.py --chat both
```

`run.py` builds `chaski:local`, renders the Dex configuration, starts PostgreSQL 17 + LLDAP + Dex + mock LLM + Enterprise (+ the external relay in the external phase), seeds users and passwords, runs `deploy/relay-test/acceptance.py`, and removes the stack and user containers/volumes afterwards. It signs in through the real Dex/LDAP provider, provisions user containers, checks their hardening, verifies role-scoped chat and a message round trip, reads a shared wiki page, makes a model call through the LLM proxy, checks usage accounting, and deletes the disposable user while verifying chat revocation. Add `--skip-build`, `--skip-tests`, `--keep`, `--chat embedded|external|both`, and `--chaski-dir` for other checkout layouts. The Enterprise `acceptance.yml` workflow runs the same command nightly and on demand.

`test/team_smoke.py` requires an already running Enterprise stack, a working model, Playwright with Chromium, and `SMOKE_URL`, `SMOKE_USER_COOKIE`, `SMOKE_ADMIN_COOKIE`, `SMOKE_CHANNELS`, and `SMOKE_DELETE_USER` from two signed-in browser sessions. Run it with `python3 test/team_smoke.py`.

### 2.2 Gaps this plan closes

- The main application now has a PR browser smoke (`test/browser`, Python Playwright against the built binary, temporary database and home, and the shared scripted gateway) and a browser proof that a peer HTML attachment does not execute on the Chaski origin. The Enterprise full stack is automated by `deploy/relay-test/run.py` and its nightly workflow; `test/team_smoke.py` with hand-supplied session cookies remains available for a pre-running stack.
- No PWA, service worker, offline/reconnect, or visual-regression checks. Automated axe-core accessibility checks cover the login, main, settings, chat-card, and peer views.
- No fuzz targets, one benchmark, and no benchmark or coverage trend.
- The wire protocol has one definition and shared fixtures, and Enterprise consumes the versioned relay module; the remaining protocol gaps are idempotency and a server-signed challenge. The real-pair test still needs a sibling relay checkout built from the pinned revision.
- The hardening pass now has a browser proof for peer attachment XSS, a reconnect-level fingerprint-pinning test, and a real Chaski-peer-manager-to-real-relay pair test (`test/relaypair/run.py`).
- The relay now covers its attachment headers, send/remove race, and admin sync/revoke race under client churn, but there is no long-running relay soak and no cross-client stress run.
- Enterprise tests now drive OIDC and Docker through fakes that check the real protocol and container payload, including role sync, admin demotion, PKCE/nonce, and the container security properties. They do not yet run against the real Dex/LLDAP/Docker stack, and concurrent first-login provisioning is still untested.
- Soak coverage is strong for compaction, memory, and agent loops, and thin for the relay, Enterprise provisioning, the web client, Discord, and schedules.
- Time-dependent behavior uses the wall clock and short sleeps. Concurrency tests are not repeated under the race detector often enough.

## 3. Test layers

Each defect gets the cheapest layer that can prove it and the highest layer it can justify. A browser test is not a substitute for a DB invariant, and a unit test cannot prove that a header reaches a browser.

| Layer | What it proves | Gate | Examples |
|---|---|---|---|
| Unit | Pure logic and small state machines | PR | `config.CheckApproval`, `store.BuildSurface`, `wiki.pagePath`, plugin archive paths, `llm` serialization, web helpers |
| State/integration | SQL, transactions, migrations, the event log | PR with PostgreSQL | `internal/store`, agent harness, API tests |
| HTTP/WebSocket | Auth, CSRF, routes, status and shapes, streaming | PR | `internal/api`, Enterprise `/internal/*`, relay frames |
| Contract | Compatibility across repos and releases | PR goldens, nightly real pairs | relay v1, Enterprise internal API |
| Browser end to end | What a user sees, clicks, and reloads | PR smoke, nightly full | chat, approvals, PWA, accessibility |
| Security | Trust boundaries hold under hostile input | PR regressions, nightly fuzz | §6 |
| Performance and soak | Long-running correctness, leaks, budgets | Nightly and weekly | §9 |
| Deployment | Installs, upgrades, images, checksums | Nightly and every release | §3.5 |

### 3.1 Unit

Pure functions and state machines with no database, network, process, or wall clock. Tests call the narrowest useful API and prefer the real helper to a mock. Existing examples include approval parsing (`internal/config/approvals_test.go`), snapshot hashing (`internal/config/snapshot_test.go`), Markdown block splitting (web), and the desktop command parser (`cmd/chaski-desktop`). Add cases for `CanonicalJSON`, `repairArguments`, `wiki.pagePath`, plugin archive path filtering, `sanitizeSlug`, token signing and verification, `pickKeyForModel`, and retry and error classification. Fuzz targets from §6 start as unit tests.

### 3.2 Postgres and agent integration

The database is part of the product: event ordering, `LISTEN/NOTIFY`, `tsvector` ranking, row locks, and migrations are behavior, not plumbing. Use real PostgreSQL 17, never SQLite or an in-memory store. Each test creates its own database; `storetest.Create` is the escape hatch for tests that need to inspect creation or cleanup.

The agent harness is the main integration layer. It runs the real manager, store, tools, wiki, and compactor against a scripted SSE model in `internal/agent/turn_test.go`, and records the exact requests sent. It covers queueing, interrupt and stop, approval and question waits, `/btw`, goals, background jobs, subagents, retries, fallbacks, compaction, restart recovery, and plan mode. Extend it before adding a browser test for each of these; the browser only needs to prove the UI surfaces the state.

Assertions should target stored state and wire requests: event kinds and order, the tool call/result pairing, the frozen request header, and the presence or absence of a block. Do not assert that a model answer contains a phrase when the effect is a file, tool call, or event.

### 3.3 HTTP, WebSocket, and API contracts

API tests use `httptest.NewServer(srv.Handler())` and the real middleware. Cover authentication by bearer token and cookie, the public-route allowlist, cross-origin rejection, body limits, path validation, session deltas, and WebSocket origin checks and reconnect catch-up. Enterprise internal routes use the per-container token and must reject a missing or wrong token; `/console/api/*` must remain closed to non-admin users.

A route inventory test is worth its weight: walk the registered patterns and assert that every `/api/*` route is protected unless it is on an explicit anonymous list (`/api/auth/login`, `/api/auth/status`, `/api/bootstrap`, `/api/auth/logout`). When a route moves, the test changes with it. The same table can check that Enterprise's `/internal/*` routes all require a container token.

### 3.4 Evaluation and model-facing behavior

`chaski-eval` measures whether a model follows the contract: edits the right file, avoids an unasked commit, respects a no, asks for approval, reads an image, runs a background job, and returns the right stored result. Evaluation is stochastic and expensive; it is not a required PR gate. Run it on model changes, prompt changes, tool changes, and before a release, with the model and configuration recorded. Keep the checks structural. "The file contains the expected function" is a test; "the answer says it is done" is not.

### 3.5 Deployment smoke

These tests start the real artifacts, not the source tree:

- Build each binary with `CGO_ENABLED=0` for the release matrix and run it once against a temporary database and home.
- Build each container image and hit its health and auth status endpoints. On the main image, confirm the embedded web UI is served and a session can be created. On the desktop image, confirm the viewer and VNC endpoints start with the configured token.
- Run the installer tests and the patcher tests. Verify an upgrade keeps `.env`, data, and edited prompt/tool files.
- Verify `install.sh` on a clean home, with and without an existing installation, and verify the checksum refusal path.
- For the relay, run the release binary with a temporary SQLite data directory, create an invite, join two clients, and restart to prove persistence.
- For Enterprise, build the image from a clean checkout, start the documented stack, sign in through OIDC, let a user container start, edit a shared page, upgrade the user container, and delete the user while checking that the chat identity is revoked and no database, role, or volume is left behind. Run the bulk upgrade path against a fake or real engine and assert that each eligible container is removed and recreated, not merely removed.

These run nightly and on every release tag, not on every pull request. A small build-only subset runs on PRs.

## 4. Test infrastructure

### 4.1 Ephemeral PostgreSQL

`storetest.New(t)` creates a uniquely named database on the server at `TEST_DATABASE_URL`, opens the store, and drops it with `FORCE` in `t.Cleanup`. `storetest.Create(ctx, base)` does the same outside `testing.T` and returns the cleanup. Enterprise has its own version using `CREATE DATABASE` and a second migration check. Both must stay: tests never share a database, and a failed test cannot poison the next one.

- The test connection role needs `CREATEDB`. Use a disposable cluster or service container, never a production database. Name the URL "test" and refuse to run tests when the base database is not disposable.
- Prefer one database per test over truncation. If suite runtime becomes dominated by `CREATE DATABASE`, use a migrated template database and `CREATE DATABASE ... TEMPLATE`; do not weaken isolation by sharing tables.
- Run tests with the Go race detector in CI. Database tests that append events concurrently are the most valuable place to do it.
- Every migration runs in a test that starts from an empty database. Add a separate test that applies migrations twice and one that opens a fixture created by the previous released schema.

### 4.2 Scripted model gateway

Scripted model gateways appear in several places: `newHarness` in `internal/agent/turn_test.go`, the SSE helpers in `internal/llm`, the memory lab, and the soak `lab.Gateway`. They share shapes and will drift. Consolidate the common pieces into a non-soak test package (for example `internal/llmtest`) used by agent, API, and browser tests:

- Record every request, including path, headers, model, messages, tools, and stream options. Tests assert the captured request rather than rendering a full transcript.
- Script replies as SSE chunks: text, tool calls, `usage`, `reasoning_content`, tool-call proxies, and final finish reason. Support explicit behaviors: success, 429, 5xx, context overflow, a stalled stream, a stream cut before `[DONE]`, and a request that hangs until the client cancels.
- Validate protocol shape by default: every tool call is followed by exactly its results, roles are valid, and the request declares a model. The soak `lab.Gateway` already does this; make the strict validator the default.
- Be safe under concurrency. Handlers run in multiple goroutines for parallel subagents; request recording and script selection must be guarded.
- Keep the model entirely fake. A scripted gateway proves the program handles a response; only `chaski-eval` and live soak tests judge whether a real model chooses a good response.

### 4.3 Fake relay

`internal/peer/peer_test.go` has a minimal fake relay for the frames the peer manager sends. The real relay's tests are stronger. Until the wire types and test server are shared, keep the fake for fast unit tests but do not let it be the only coverage of `internal/peer`:

- Extend the fake with the frames the manager actually handles: `channel.new`, `channels.sync`, `member.new`, `member.removed`, `presence.update`, `typing`, and `message.new`.
- Give tests direct controls: set the server fingerprint for a reconnect, change the fingerprint between the challenge and `ready`, send after a deliberate close, require an invite, and accept or reject the Ed25519 signature.
- Add attachment endpoints to the fake, including an adversarial `text/html` upload, so the API and browser can exercise the real download path without a relay daemon.
- The durable version is a real relay server: start `relay.NewServer` with a temporary SQLite store and a `httptest` listener, then drive the real Chaski peer manager (with a fake model) over WebSocket. Add that in the cross-repo suite (§7) and use it for fingerprint, permission, and attachment tests.

### 4.4 Enterprise fakes

Enterprise needs three fakes to make its trust boundaries testable on a GitHub runner:

- **OIDC.** A small `httptest` provider with discovery, JWKS, an authorization/token endpoint, and signed ID tokens. It issues controllable claims (`sub`, `preferred_username`, `email`, `groups`) and checks PKCE and the nonce. Tests cover state/nonce mismatch, wrong audience, expired token, missing id_token, group-to-role sync, admin-group promotion and demotion, and logout invalidation.
- **Docker Engine.** The `DockerClient` dials the path in `DOCKER_SOCKET`; point it at a fake engine listening on a temporary Unix socket. The fake implements inspect, create, start, stop, stats, delete, and health. Capture the create payload and assert the security properties: `CapDrop: ["ALL"]`, `no-new-privileges`, memory, CPU and PID limits, no host mounts, no Docker socket, the configured network, per-user volume and container names, and no raw upstream API key in the environment. Simulate a bad image, a failed start, a container that exits, a slow daemon, and a missing container.
- **LLM provider.** The fake model gateway in §4.2. Enterprise tests for usage accounting and limits need controllable `usage` fields and streaming behavior.

Keep the real LLDAP + Dex + mock-LLM stack for nightly acceptance. It is scripted by `deploy/relay-test/run.py`: render the Dex configuration, seed users and passwords, wait for health, start the user image, run the acceptance suite, and tear down containers and volumes.

### 4.5 Deterministic time and IDs

Many behaviors are time-based: actor idle reaping, goal rounds, retry backoff, stall detection, compaction pauses, warmup TTL, seen gating, schedule firing, memory review, and OIDC sessions. Tests must not wait for real minutes or sleep for intervals.

- Inject a clock into the packages that own these timers (or expose a package-level clock variable used only by tests). The soak lab already hides wall time behind a gateway; the agent, schedule, memory, and enterprise services need the same. Prefer `testing/synctest` for goroutine timers where it fits.
- Replace readiness sleeps with channels or bounded polling helpers (`h.wait`, `eventually` in the acceptance script). A fixed sleep is a hidden race.
- Generated session, message, and approval IDs are random. Tests should match them by the ID returned by the call. For golden wire frames, either clear the ID fields or inject an ID generator; do not hard-code a UUID.
- Use fixed seeds for randomized tests and record the seed on failure.

### 4.6 Fixtures, isolation, and cleanup

- Build fixtures from code: `newHarness`, `testStore`, `testUser`, `testRole`, `call`. Avoid checked-in copies of a whole data directory. Use `testdata/` for large or malformed payloads, protocol frames, and browser screenshots.
- Every server, client, subprocess, browser, and database is closed with `t.Cleanup`. Kill an agent process group, not just the process; close WebSockets; call `Manager.Shutdown`; kill background jobs. A leaked actor or browser hides itself until a soak test.
- Tests that change process state — `HOME`, `PATH`, `CHASKI_HOME`, environment variables, current directory, the global PATH cache, signals, or package-level singletons — must run in a subprocess or in a serialized test. Mark unit tests `t.Parallel` only when they do not touch that state. `chaski-eval` changes `HOME` and should remain a process-level harness.
- Fixed port numbers are forbidden. Use `:0`, `httptest`, or a listener you own. Parallel packages may still contend on the database server's connection limit; tune it or serialize those packages.
- Never point a test at a real home, real database, real container daemon, or the real network unless the test is explicitly a deployment or live-model test.

### 4.7 Flakiness rules

- No retries for ordinary test failures. Retry only an infrastructure wait (PostgreSQL startup, container pull) outside the test, never a race, a timeout, or an assertion.
- Quarantine a flaky test with a label, an owner, and a date. It runs nightly, with a linked issue. A quarantined test that is not fixed within two weeks is deleted; its invariant is still required and gets a new test.
- Run concurrency-sensitive packages with `-count=20` or more in nightly, always with `-race`. Failures must be reproducible commands in the issue.
- Use explicit timeouts. A hung test should fail with a diagnostic that names what it was waiting for.

## 5. Invariants and regression tests

### 5.1 Core invariants

These are the product's load-bearing promises. Each has a focused test and a place in the higher-level suites.

| Invariant | Where it lives | What to assert |
|---|---|---|
| A session's model requests share one frozen system prompt and tool set | `internal/agent/loop.go`, `internal/config/snapshot.go`, `internal/llm/request.go` | Capture every request in a session that compacts and runs tools; compare system prompt, tools, and `header_hash` bytes. A changed tool is allowed only after `/reload-tools` or a new session. |
| Every assistant tool call is followed by exactly one result | `internal/store/surface.go` | Random event sequences with interruptions, rewinds, and prunes always produce a valid surface; missing calls get placeholder results exactly once. |
| Event sequence numbers are contiguous and ordered under concurrency | `internal/store/events.go`, `internal/store/log.go` | N concurrent appenders to one session produce unique contiguous `seq` values and one notification per committed event. |
| A compaction checkpoint carries what the model needs for the next turn | `internal/compaction/folder.go`, `store.Checkpoint` | After a fold, the next request contains the date/context block, the current request, the todo list, and the newest messages; the summary is shorter than what it replaced. |
| Approval, question, and credential requests are first-answer-wins and scoped | `internal/agent/approval.go`, `internal/agent/question.go`, `internal/agent/credential.go` | Concurrent decisions produce one recorded decision; a stale ID returns gone; a session grant does not cross sessions; plan mode denies writes even with `allow`. |
| A stop, failure, restart, or crash leaves resumable history | `internal/agent/lifecycle_test.go`, `resume_test.go` | Interrupt mid-stream and mid-tool, restart after shutdown and after an abandoned active status; the surface is valid, the partial answer is kept, and resume continues the last request. |
| Peer turns use only their allowlist and never see local state | `internal/peer/runner.go`, `internal/peer/manager.go` | The tool JSON is exactly `peer_wiki_read`, `ask_owner`, `no_reply`; the prompt has no local path, workspace context, or `wiki/user`; an untrusted message cannot cause a local tool call. |
| Secrets do not cross the storage boundary | `internal/config/credentials.go`, `internal/config/runtime.go`, Enterprise `crypto.go` | Sentinel secrets never appear in events, model requests, API responses, logs, or tool output after redaction. |

### 5.2 Regression tests from the December 2026 review

These are the regression tests from the review. The hardened tree now carries the tests named under each item; the remaining notes say what is still missing. Keep every present test regardless of how the code is restructured.

1. **Peer attachments cannot execute as the Chaski origin.** In the relay, upload a `text/html` attachment and an `image/png` with a valid session token and assert the download response is treated as untrusted content (non-inline disposition or a sandboxing CSP, `X-Content-Type-Options: nosniff`). In the main API, a peer manager that returns `Content-Type: text/html` and `Content-Disposition: inline` must still produce a safe browser response; an image remains displayable. In Playwright, a peer message with an HTML attachment must not execute a script or make an authenticated `/api/*` call. Cover `chaski-relay/pkg/relay/server.go`, `internal/api/peers.go`, `internal/peer/manager.go`, and `web/src/components/PeersView.tsx`. **Present:** `TestPeerAttachmentHeaders` covers the main header policy (raster whitelist, attachment fallback, filename sanitizing, sandboxed inline images), `TestWriteAttachmentHeaders` covers the relay helper, and `test/browser/test_peer_attachment.py` drives the full manager/API/browser path against a hostile fake relay and asserts that opening the HTML attachment sends no authenticated API call. **Still required:** none; the real-relay round trip is exercised by `TestRealRelayPair` via `test/relaypair/run.py`.
2. **Relay sends never race a client disconnect.** Connect clients, start `SyncMember`, `RevokeMember`, and `SyncRoleChannels` calls, and disconnect the clients concurrently. Run under `-race` with many repetitions; no panic, no send on a closed channel, no deadlock. Repeat through Enterprise's embedded relay (`ChatBridge`) so both the standalone and in-process paths are covered. This is a permanent test for `chaski-relay/pkg/relay/server.go` and `chaski-enterprise/internal/relay/chat.go`. **Present:** `TestSendToDoesNotRaceWithClientRemoval` exercises `sendTo` and `removeClient` concurrently under the lock discipline; `TestAdminSyncRacesClientChurn` and `TestRevokeNotifiesOtherClientsWhileRecipientDisconnects` race `SyncMember`, `SyncRoleChannels`, and `RevokeMember` against client churn; `TestEmbeddedChatSyncAndRevokeRaceWithClientChurn` repeats the path through Enterprise's `ChatBridge`. **Still required:** a long client-churn soak.
3. **A peer connection pins the server fingerprint.** A fake relay records the fingerprint at join, then presents a different one on the next challenge, and another mismatch between `challenge` and `ready`. The manager must refuse to connect, record an error status, and send no application frames. A correct fingerprint still reconnects. Cover `internal/peer/manager.go` handshake and `connLoop`; the acceptance test must not rely on `wss` alone. **Present:** `TestHandshakePinsTheServerFingerprint` checks rejection of a changed fingerprint and acceptance of the pinned one, plus the `ready` fingerprint equality; `TestConnLoopRefusesChangedFingerprintAfterReconnect` and `TestConnLoopReconnectsWhenFingerprintMatches` drive the reconnect loop and caught a stalled reconnect in `pumpConn`. **Still required:** none; the real-relay pair is exercised by `TestRealRelayPair` via `test/relaypair/run.py`.
4. **Credential values are preserved exactly and never observable.** Save a password with leading and trailing spaces (and one that is exactly whitespace) through `request_credential`; assert byte-for-byte storage, exact environment variables in `execute`, and a clear rejection or acceptance policy for whitespace-only values. Scan events, model requests, API responses, and logs for a sentinel value. Assert that field names, not values, are broadcast and that values shorter than the redaction threshold are still not exposed by the credential handling path. Cover `internal/agent/credential.go`, `internal/config/credentials.go`, and `internal/api/credentials.go`. **Present:** `TestCredentialKeepsWhitespace` checks exact environment round-tripping; the existing credential tests cover events and connection behaviour. **Still required:** the API-level sentinel check for leading/trailing whitespace and logs.
5. **Warmup reaches only eligible endpoints.** Table-test the endpoint classifier with public providers, custom public hostnames, private and loopback addresses, link-local and cloud metadata addresses, `Provider` set and unset, and an explicitly opted-in self-hosted gateway. In an integration test, an `httptest` counter proves that opening or creating a session sends no warmup request to ineligible endpoints and at most one per header/model/effort within the TTL. Concurrent opens coalesce. Cover `internal/llm/warm.go`, `internal/agent/manager.go`, and the session API handlers. **Present:** the expanded `TestIsWarmableEndpoint` table and `TestWarmPrefixSendsOnceAndDeduplicates` cover classification, TTL deduplication, and request shape. **Still required:** a session-open integration test that counts requests for an ineligible endpoint.
6. **BYOK cannot reach local, loopback, link-local, or metadata networks.** At save time, reject a URL that is not HTTPS when required, contains userinfo, resolves to a private address, or points at a cloud metadata address. At dial time, re-resolve and revalidate, including after a redirect; inject the resolver so a public-looking hostname that resolves to `127.0.0.1` is tested without real DNS. A canary `httptest` listener on loopback must receive zero requests for rejected keys in both the chat-completions and model-discovery paths. Cover `chaski-enterprise/internal/relay/store.go` (`SaveUserKey`), `llmproxy.go`, and the URL validation helper. **Present:** `TestValidateUserUpstreamURL` covers save-time validation (scheme, userinfo, loopback, link-local, private, carrier-grade NAT, IPv6) and `TestPublicHTTPClientRefusesLocalAndPlainHTTP` covers dial-time refusal of loopback TLS and plain HTTP. **Still required:** redirect and DNS-rebinding cases through the proxy's model-discovery path.
7. **Provisioning names cannot collide or damage another user.** Create two OIDC identities whose raw usernames sanitize to the same slug, and concurrently create the first login for both. The second either receives a distinct identity or fails before touching any database role, container, or volume. Verify that a failed provisioning leaves the first user's `pg_pass_enc`, container token, and `auth_token` unchanged. Postgres role and database names derive from the user UUID; usernames, and therefore container and volume names, stay unique through the collision suffix. Cover `UpsertOIDCUser`, `ProvisionUserDB`, `ContainerName`, and `DockerClient`. **Present:** `TestOIDCUsernameCollisionDoesNotClobber`, `TestSuffixedUsername`, `TestStorageName`, and `TestIsUniqueViolationOn` cover distinct identities, UUID-derived Postgres names, suffixing, and unique-conflict detection; `TestCreateContainerPayloadKeepsTenancyAndSecretsBoundaries` checks the container name, volume, network, limits, labels, and absent upstream key. **Still required:** a concurrent first-login test and a payload check that two colliding users receive different container and volume names.
8. **Admin and role state follow the IdP on every login.** With the admin group present, the user is admin. After removal, the next login demotes them, and an existing session cookie loses admin access because authorization reloads the user. Role-scoped channel and shared-space membership follow the same sync. Define what a manual console override means and test that rule; do not leave promotion and demotion asymmetric. Cover `UpsertOIDCUser`, `syncUserRoles`, `requireAdmin`, and `ChatBridge.SyncUser`. **Present:** `TestOIDCAdminGroupIsAuthoritative` covers promotion, demotion, and the manual-admin case when the group is unset; `TestOIDCFlowSyncsRolesAndAdminGroupOnEveryLogin` drives the fake-provider login, role sync, admin demotion, and an existing session cookie losing admin access through the real `requireAdmin` path. **Still required:** the same against a real Dex, and role-scoped chat membership observed through the live login.
9. **Encrypted state survives a restart.** With a fixed `ENTERPRISE_ENCRYPTION_KEY` and session secret, create a managed key, a BYOK key, a user with a database password, and a container token; stop and reopen. All decrypt, the container token still authenticates `/internal/llm` and `/internal/team`, and a cookie issued before the restart remains valid. With the encryption key absent, startup loads or creates a persisted key at `ENTERPRISE_DATA_DIR`, never a different key per restart. Assert no key material is logged. Cover `chaski-enterprise/internal/relay/config.go`, `crypto.go`, and the store. **Present:** `TestLoadOrCreateKeyPersists` covers file mode, reuse across calls, and the explicit-key path. **Still required:** an end-to-end restart of the HTTP/store stack with encrypted rows and a session cookie.
10. **Every repository builds and releases from a clean copy.** Copy only the repository contents into an empty directory and run the documented build. For Enterprise, the relay is a versioned module dependency; the clean copy must resolve the pinned modules and pass tests without any sibling checkout, with `GOWORK=off`. Build every container image in the release workflow's context. Validate that every release binary referenced by the installer exists, that checksums, the license, and third-party notices are in the artifact set, and that the workflow's build targets match the actual commands. Run `actionlint` on workflow files and `sh -n` on shell entry points. **Present:** Enterprise has a `ci.yml` that tests, builds, builds and tests a clean copy without a sibling checkout, and builds the image; `release.yml` builds `cmd/chaski-enterprise` and copies `LICENSE`, `THIRD_PARTY_NOTICES.md`, `CHANGELOG.md`, and the relay license from the resolved module. All three repositories lint workflows with `actionlint`, check shell and Python syntax, and run `scripts/check-release.py` so a release target cannot disappear. **Still required:** verify the real image and installer release E2E (§9.3).

## 6. Security and adversarial testing

The threat model has four untrusted inputs: another user's browser, another peer or tenant, fetched web content, and model output. Plugins and MCP servers are configuration, but their pages, tools, and metadata still cross the browser and tool boundaries.

| Boundary | Required tests |
|---|---|
| Browser and CSRF | Reject cross-origin writes with `Origin` and `Sec-Fetch-Site`; reject the WebSocket origin; require a token or a private host when auth is unset; test login, logout, cookie flags, and OIDC state/nonce/PKCE; reject open redirects in `next`; test CSP and the sandboxed iframe for inline HTML/SVG; test every file-serving response for disposition, type, and `nosniff`. |
| XSS and rendering | Untrusted peer messages, peer attachments, Markdown links and HTML, wiki pages, plugin UI, session titles, task names, and notification text. Use a canary script and assert it did not run. Model-authored HTML and SVG render only in a sandbox with no same-origin access. |
| SSRF | `web_search`/`web_read` stay on configured services; peer invites and Enterprise BYOK keys cannot target loopback, link-local, metadata, or private networks; MCP URLs and plugin HTTP tools are admin-authored and still tested; redirects and DNS rebinding are revalidated; a canary listener proves no request escaped. |
| Filesystem | Path traversal and symlinks in read/write/edit, glob and grep, wiki slugs, shared pages, blob and attachment IDs, and plugin archive extraction. Check file modes, size caps, tar entry count, and that an edit does not write through a symlink outside the workspace. |
| Secrets | Config, credential, endpoint, MCP header, Enterprise key, and container-token sentinels never appear in events, requests, API responses, logs, errors, or downstream tool output. Check the "set or not set" settings shape and the redaction of short values. |
| Authentication and authorization | Every protected route needs a negative test. Missing, wrong, and expired tokens; cookie versus bearer; container tokens; admin versus user; role scope; deleted and demoted users; cross-session and cross-user IDs; approval grants; plan mode; managed mode disabling endpoints and plugins. |
| Resource limits | Request body, upload, attachment, file read, tool output, turn steps, subagent count, peer turn slots, relay message rate, job count, Enterprise daily/monthly token limits, and container limits. Test below, at, and above the limit. |
| Sandbox | Peer runner tool allowlist and absent local context; process-group kill; desktop token requirement; plugin environment; per-user container flags; no host mounts or Docker socket in user containers; no upstream API key in container environment. Assert the payload with the fake Docker engine rather than asking the container to behave. |
| Prompt and data integrity | Peer tables stay out of session search and memory; `wiki/user` is never readable by a peer; an untrusted message containing tool instructions cannot reach a local tool; compaction and memory never upgrade model output into instructions. These are code paths, not prompt tests. |

Two rules make these tests useful. First, assert at the boundary, not in the middle: a request that must not leave is proven by a canary server, not by a log line. Second, keep tests of model behavior out of the security suite; "the model was told not to" is not a control.

The hardened tree already covers part of the first row: the expanded `TestGuard` table checks public-host refusal, private and local addresses, origin and cross-site behavior, and `TestWSHubRejectsForeignOriginAndSurvivesDisconnects` exercises the WebSocket origin check under churn. The browser-execution, CSP, and remaining rows are still the target.

Fuzz targets, run nightly with a fixed short time and seeds committed under `testdata/fuzz` when they find a bug:

- `FuzzParseInviteURI` and `FuzzFormatInvite` for the relay protocol and the client parser.
- `FuzzWikiSlug`, `FuzzAttachmentID`, and `FuzzPluginArchivePath` for path safety; the archive fuzzer feeds headers, not just names.
- `FuzzCanonicalJSON` and `FuzzBuildRequest` for determinism, valid JSON, and no mutation of the input tool set.
- `FuzzSSE` for chunk boundaries, invalid UTF-8, partial frames, oversized lines, `[DONE]` handling, and usage extraction.
- `FuzzSanitizeSlug`, `FuzzIsSafeIdent`, `FuzzVerifyToken`, and `FuzzPickKeyForModel` in Enterprise.
- `FuzzEventSurface` over random event streams to check the surface invariants in §5.1.

## 7. Protocol contracts across the family

The relay wire protocol is versioned in `chaski-relay/proto/PROTOCOL.md`. Chaski and the relay import `github.com/hnasheralneam/chaski-relay/proto`; Enterprise imports the relay module. There is no vendored relay and no client-side copy of the wire types. The fixture package is shared, but a fake server can still disagree with server behavior, so contract tests must use both sides.

- **Golden frames.** The protocol module provides JSON fixtures for every frame in `proto/fixtures/testdata`, and relay and Chaski tests decode and round-trip them. A field renamed or omitted on one side fails a golden test even without a live server.
- **A real pair.** Start the real relay server with a temporary SQLite store, connect the real Chaski peer manager with a scripted model, and exercise invite, challenge, auth, channel creation, DMs, role scoping, backfill, message send, typing, read cursor, attachment upload/download, member updates, and disconnect. This is the test that would have caught the fingerprint and close-race classes of bug; keep the fake relay only for fast unit tests.
- **Version behavior.** A client with the wrong protocol number gets `bad_hello`; unknown frame types are ignored or rejected without closing a healthy connection; unknown JSON fields do not break a newer peer. Membership, invite expiry, invite exhaustion, bans, and revocation are tested on the server and observed on the client.
- **Enterprise internal API.** `/internal/llm/v1/chat/completions`, `/internal/llm/v1/models`, `/internal/llm/model/info`, `/internal/team`, `/internal/team/wiki/*`, `/internal/mcp/*`, and `/internal/chat/*` are contracts with the Chaski client. `test/team/run.py` already overlays a real team-client test onto Enterprise; extend that pattern to the streaming LLM proxy, usage-limit enforcement, MCP header injection, chat invites, and wiki conflicts. Test both embedded chat and an external relay.
- **Versioned dependency.** Enterprise pins relay `v0.2.0` and Chaski pins proto `v0.1.0`. The release includes the relay license from the resolved module. A clean-copy release check resolves each pinned version with `GOWORK=off` and no sibling checkout.
- **N-1 compatibility.** On nightly and before a release, run the current Chaski client against the previous released relay binary, and the previous Chaski client against the current relay. The protocol version promises compatibility; the test proves it.
- **One source of truth.** The wire types, limits, validators, and fixtures now live in the protocol module consumed by Chaski and the relay. Policy tests stay with their policies; a real-pair test is still required. The Enterprise internal API needs its own shared contract and tests; it must not reuse the relay protocol.

## 8. Frontend, PWA, and accessibility

The UI already has a good unit layer for pure logic. Keep it. The component layer is deliberately thin, and adding a DOM test stack just to mount components would duplicate what the browser suite proves. The split is:

- **Pure modules stay in Node.** `markdownBlocks`, `waiting`, `drafts`, `projects`, `commands`, `theme`/`palettes` (including contrast ratios), `desktop`, and any parser. Add property tests for Markdown incremental parsing and theme math. Test SSR output where it is cheap.
- **Behavior goes to Playwright.** Use the language already in the repo for browser work: Python Playwright, pinned to a specific version and a Chromium image. Start the real binary with a temporary `CHASKI_HOME`, a temporary database, the scripted model gateway, and a real or fake relay. Do not run the Vite dev server in CI; test the built artifact embedded in the binary.
- **A small PR suite and a full nightly suite.** The PR suite: create a session, send a message, see a streamed answer and one tool step, approve a tool, answer a question, open settings, and reload. The nightly suite adds the flows below.
- **Chat flows.** Queue, interrupt, stop, resume, edit and retry, branch, `/btw`, `/goal`, search and command palette, attachments (paste, drop, pick), Markdown tables and code, inline HTML/SVG sandbox, file changes with diff and undo, tasks with a run history, wiki edit and history, usage, and turn inspection.
- **PWA.** Manifest, icons, installability events, service worker registration, cached hashed assets, uncached index, offline shell, and the notification click behavior. Notifications need a granted permission and a fake push service; the service worker's handling can also be unit-tested with a synthetic message. Verify that a browser at a non-secure origin does not register push.
- **Offline and reconnect.** Drop the WebSocket or put the browser context offline; the UI shows the offline state, reloads the session with `after=<seq>` on recovery, does not duplicate messages, and keeps unsent drafts per session. Restart the server process to cover the server side of the same flow.
- **Accessibility.** Run axe-core on the main views in light and dark themes and fail on serious or critical findings. Add keyboard-only paths for the navigation rail, mobile bar, dialogs, approval cards, question pager, and composer. Check focus return after dialogs, labels on icon buttons, live regions for streaming status, reduced-motion behavior, and contrast for both fixed and generated palettes.
- **Visual regression.** A few stable views only: start page, a seeded conversation with a tool step and an approval, settings, tasks, and groups. Freeze clock, disable the backdrop, mask avatars and any random IDs, and rely on bundled fonts. Store baselines for Chromium light and dark; run Firefox and WebKit nightly. An intentional visual change updates the baseline in the same pull request.
- **Enterprise console.** With the fake OIDC provider and fake Docker engine, sign in as user and admin; check the console redirect, the starting splash, instance controls, keys (never echoed back), roles, spaces, MCP servers, usage, and user deletion with chat revocation. Test the proxied Chaski UI through the single-domain router and confirm the relay session cookie is not forwarded to the user container.
- **Browser support is a statement, not a hope.** Pick the minimum Chromium and Firefox versions the PWA supports, record them in the README, and put the corresponding Playwright projects in nightly. The service worker and `light-dark()`/view-transition features should have a stated fallback.

## 9. Soak, performance, leaks, and flake detection

The soak harness is one of the strongest parts of the repository. It must keep running after the current findings are closed, and its scope must grow beyond the agent loop.

- **Existing suite.** `go test -tags soak -timeout 60m -v ./internal/soak/... ./internal/memory` runs the scripted gateway cases for compaction, rules, cache churn, tool-call cycles, long-session scale, shared-file/wiki contention, memory preference flips, and months of simulated history. The live cases stay optional and run with `LIVE_URL`, `LIVE_KEY`, and `LIVE_MODEL`. `internal/soak/REPORT.md` records the current numbers; treat its open notes as backlog.
- **Add relay soak.** Dozens of clients over WebSocket with message bursts, reconnects, admin role sync, member revocation, attachment uploads, and deliberate disconnects while broadcasts are in flight. Measure goroutines, heap, file descriptors, and SQLite file growth. Assert no panic and no unbounded growth across repeated rounds.
- **Add Enterprise soak.** Provision and delete many users through the store and fake Docker engine; assert roles, databases, containers, volumes, and chat members are removed. Include concurrent first logins, key save/update cycles, usage-limit concurrency, LLM proxy streaming with failures, and restarts. Run one round with the real Docker stack nightly where a runner permits it.
- **Extend Chaski soak.** The REPORT already names the gaps: Discord, schedules, the web interface, and the browser. Add a fake Discord gateway transport (the tests already model a session transport), schedule storms across restarts, simultaneous event streams for many sessions, and long-lived WebSocket clients that reconnect.
- **Leak checks.** After each scenario, run a bounded leak check: actor count, goroutine count, open database connections, child processes, open browser sessions, background jobs, log-cache entries, and WebSocket subscribers. The Docker image should start with an init process or `tini` so git child processes are reaped; test that in the deployment smoke, not just the harness.
- **Benchmarks.** Keep `BenchmarkSurfaceOfALongSession` and add benchmarks for request buildup, compaction planning, search ranking, SSE parsing, bootstrap JSON size, the ingestion path for events, and Enterprise usage aggregation. Run `go test -bench . -benchmem` nightly and compare with `benchstat` against `main`. Do not fail a PR on a noisy microbenchmark; record the baseline, investigate a sustained regression, and require a benchmark when a hot path changes.
- **Performance tests.** Assert scaling and caps, not wall-clock luck: a step in a long session does not walk the whole history; the log cache does not evict the log in use; search uses the GIN index; a tool result beyond the cap is spilled; the number of database round trips for a turn stays bounded. The soak report has measured budgets; turn the budgets into assertions where the environment is stable.
- **Live model trials.** Weekly, not per PR. Record model, endpoint, prompt, and configuration. Treat a failure as a signal to inspect, not a deterministic unit test. A model changing behavior should not block an unrelated merge.

## 10. CI design

### 10.1 Pull request gate

These checks are required to merge:

- **Main Go:** `go vet ./...`; `go test -race ./...` with a PostgreSQL 17 service and `TEST_DATABASE_URL`; build the embeds and binaries. Keep the race detector on. `gofmt -l` (or `golangci-lint`'s formatting check) and `go mod tidy` diff checks are cheap and catch stale generated files.
- **Web:** `npm ci`, `npm test`, `npm run build`, and the desktop viewer build diff check (the existing desktop workflow already does the latter).
- **Relay:** `go test -race ./...`, `CGO_ENABLED=0 go build ./cmd/chaski-relay`, `sh -n install.sh`, and a Docker build.
- **Enterprise:** Enterprise is self-contained through module resolution. `.github/workflows/ci.yml` runs `go vet`, `go test -race ./...` with PostgreSQL, `govulncheck`, and builds the binary against the versioned relay module; `container.yml` builds the image. Add a clean-copy release check that resolves the pinned modules with `GOWORK=off` and no sibling checkout.
- **Cross-repo contract:** the current check is `test/team/run.py`, which checks out the sibling Enterprise repository and overlays a Go test onto it. It belongs on PRs that touch the team client or the Enterprise internal API and nightly for everything. A real Chaski-relay pair test is still to add; until the protocol types are shared it also needs a sibling relay checkout.
- **Builds:** produce the main binary, the relay binary, the Enterprise binary, and the container images (build only, no push) on every PR. The main release workflow currently reruns CI; use the same jobs rather than a second definition.
- **Workflow and shell validation:** `actionlint` on `.github/workflows/*.yml`; `sh -n` on every shell entry point; Python syntax checks for `test/*.py`; verify that every binary name referenced by `install.sh` is produced by release. The Enterprise workflow must build `cmd/chaski-enterprise`, not the relay's target.

Only the default Go build tags run in the pull-request gate. The `soak` tag, live-model environment variables, the real OIDC and Docker stack, and installer tests run nightly or on demand; a test that needs them skips clearly when they are absent.

The remaining cross-repo job needs the Enterprise checkout next to the main checkout:

```yaml
jobs:
  cross-repo:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:17-alpine
        env:
          POSTGRES_USER: chaski
          POSTGRES_PASSWORD: chaski
          POSTGRES_DB: postgres
        ports: ["5432:5432"]
        options: >-
          --health-cmd="pg_isready -U chaski -d postgres"
          --health-interval=3s
          --health-timeout=3s
          --health-retries=10
    steps:
      - uses: actions/checkout@v4
        with: { path: chaski }
      - uses: actions/checkout@v4
        with:
          repository: hnasheralneam/chaski-enterprise
          ref: <pinned-ref>
          path: chaski-enterprise
      - uses: actions/setup-go@v5
        with: { go-version-file: chaski/go.mod }
      - run: python3 test/team/run.py
        working-directory: chaski
        env:
          TEST_DATABASE_URL: postgres://chaski:chaski@localhost:5432/postgres?sslmode=disable
```

The PostgreSQL service is the same image and database used by the main suite. Each test creates and drops its own database. Enterprise's own CI needs no sibling checkout; only the main-to-Enterprise contract job checks out the other repository.

### 10.2 Nightly

- The full Playwright suite (Chromium, Firefox, WebKit), including accessibility and visual regression.
- The mock soak suite with a long timeout, plus the relay, Enterprise, memory, and schedule extensions. Publish the soak output as an artifact.
- Short fuzz runs for every target with the committed seed corpus.
- Benchmarks and `benchstat` output.
- The live evaluation if live-model secrets are configured; never on fork pull requests.
- The full Enterprise acceptance stack with real Dex, LLDAP, mock LLM, and (where the runner permits) real Docker. This is the only realistic place to test compiled containers and OIDC together.
- N-1 compatibility runs against the last released binaries.
- Dependency and image scanning (`govulncheck`, `npm audit` or equivalent, container scanning). These are advisories with owners, not silent failures.
- The installer tests requiring rootless Podman, a built test image, and Pi. They are too heavy for every PR and belong here and on demand.

### 10.3 Release

- A `v*` tag reruns the required suite and the release build matrix for linux/amd64, linux/arm64, darwin/amd64, and darwin/arm64 with `CGO_ENABLED=0`.
- Build and push the main, desktop, relay, and Enterprise images. The desktop image stays tag-only as it is today.
- Run the release smoke: install the built binary in a clean temporary home, verify the checksum path, start with a database and no model, sign in, confirm setup refuses to create a session until a model is configured, then point it at the mock gateway and create one. For Enterprise, verify the image starts and the version is reported.
- Publish checksums and the license with the binaries. Verify that the installer can fetch and validate them before the release is announced.
- Run `chaski-eval` against the release model configuration if one is designated; record the result in the release notes.
- Keep the published artifacts identical to the tested ones. If CI builds a different artifact after the tests, it is not the tested artifact.

### 10.4 Coverage, artifacts, and failures

- Upload coverage for Go and Node; report trends but enforce floors only where a missing branch would be a security or data-loss incident. Review new-code coverage on the pull request.
- Upload failed-test logs, coverage profiles, Playwright traces, screenshots, and network logs. On a failure, a reviewer should be able to see what the browser saw.
- Cache Go modules and npm dependencies; pin PostgreSQL, Go, Node, Playwright, and Python versions. Cache only dependencies, never test results; use `-count=1` for release and compatibility runs.
- Do not retry failed test jobs automatically. Rerun only the infrastructure startup when a service failed to become healthy. A test that fails once is information.
- Protect the default branch with the required checks above. A red required check cannot be merged by an administrator without an explicit, logged override.
- Secrets for live models, GitHub releases, and container pushes live in protected environments, not in pull-request jobs. Do not use `pull_request_target` to check out untrusted code with secrets.

## 11. Phased rollout

Priorities are P0 (before the next release), P1 (the next month), and P2 (ongoing). Effort is S (a day or less), M (a few days), or L (a week or more).

| Phase | Priority | Work | Effort | Exit criteria |
|---|---|---|---|---|
| 0. Close the findings | P0 | Keep the tests now present in §5.2; complete the remaining proofs (browser peer-attachment execution, reconnect-level fingerprint pinning, embedded-relay race, pinned-module release resolution, workflow lint); make the new Enterprise CI and the relay CI required checks; record the resolved contract for each finding. | M | Every hardening change has a permanent regression test; required checks cover main, relay, and Enterprise; CI fails when a pinned dependency or release target disappears. |
| 1. Foundations | P1 | Consolidate the scripted model gateway; extend the relay fake behind a real-pair test; add fake OIDC and fake Docker; automate the Enterprise fixture; add the PR Playwright smoke; make time injectable for the timer-heavy packages; add the route inventory and auth-negative tests. | L | Agent, API, and browser suites share one fake model; Enterprise tests run without Docker or Dex; the PR browser smoke is stable over 20 consecutive runs; route coverage has no unexplained public endpoint. |
| 2. Trust boundaries and breadth | P1 | Full security matrix from §6; fuzz targets and nightly runs; protocol golden files and both-ends contracts; browser suite for chat, approvals, questions, credentials, PWA offline/reconnect, accessibility, visual baselines; relay and Enterprise soak; benchmarks with baselines. | L | Every untrusted-input category has an automated test; fuzz and soak runs are green nightly for seven consecutive days; the visual and accessibility suites gate only the nightly and release. |
| 3. Operate at scale | P2 | Release E2E for the installer, upgrades, images, and checksums; nightly real OIDC/Docker stack; N-1 compatibility; shared protocol module; long live-model evaluations; coverage and benchmark trend dashboards; chaos tests (DB restart, network drop, killed process). | L | A release is cut from the same artifacts the E2E ran; no critical flow is manual; open flaky tests are zero or quarantined with expiry; the testing report is updated as part of the release. |

The order matters. Phase 0 is mostly writing tests against findings that are already known, so it shows value immediately. Phase 1 removes the reasons tests are slow or duplicated. Phase 2 covers the adversarial surface and the browser. Phase 3 is only useful if the earlier phases are stable; more tests on a flaky foundation are not a win.

## 12. Reviewer checklist and definitions of done

A pull request that changes behavior answers these in its description:

- [ ] The new or changed behavior has a test that would fail without this change.
- [ ] The test name and assertion describe the invariant, not the implementation.
- [ ] The test is deterministic, owns its database, files, ports, and processes, and has no unexplained sleep.
- [ ] A bug fix uses the same layer as the failure and leaves a regression test; a security fix asserts the boundary, not the prompt.
- [ ] The race detector was run for concurrency changes (`go test -race -count=10` where the code changed).
- [ ] Documentation, `ARCHITECTURE.md`, tool JSON, and UI copy still match behavior; a removed promise has removed its test in the same commit.
- [ ] New routes have an auth-negative test; new untrusted input has an input-cap and a hostile test.
- [ ] New dependencies for tests have the same review as production dependencies; no unnecessary browser or UI framework was added.
- [ ] Any new flake is quarantined with an owner and a date, not retried silently.
- [ ] A hot-path change has a benchmark or a complexity assertion; a release change has a build or install smoke.

Definitions of done:

- **Feature:** the happy path, the failure path, the authorization path, and the stored state are tested at the lowest layer that can prove them; the user-visible path has a smoke test if it changes a main flow. The description states which layers were not added and why.
- **Bug fix:** the reproduction is a test at the layer where the bug occurred; the test fails on the previous code and passes on the new code. If the previous code cannot be run, the PR explains how the failure was verified.
- **Security fix:** the test performs the attack (cross-origin request, path traversal, SSRF canary, HTML attachment, replay of a decision) and asserts the mitigation. The fix covers every entry point named in the finding, and the test runs in required CI.
- **Test-only change:** it removes duplication or makes a test faster without weakening the assertion; before/after runtime and failure signal are stated.
- **Schema or migration change:** tests cover an empty database, an existing database from the previous version, repeated migration, and restart. Production data is never a fixture.
- **Release:** the required checks and release smoke passed on the exact artifacts being published; checksums, the license, and third-party notices are present; the test report and any known open gaps are recorded with the release.

The testing goal is not a percentage. It is that a reviewer can name the test that proves each boundary, and that a deliberate violation of a boundary makes the required CI checks fail.
