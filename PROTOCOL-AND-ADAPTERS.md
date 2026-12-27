# Protocol and Chat Adapters

This document covers two separate extension points: the wire protocol shared by Chaski, chaski-relay, and Chaski Enterprise, and the boundary between Chaski and human-facing chat platforms such as Discord, Slack, Matrix, and Telegram. They should stay separate. The relay protocol is a federation protocol for Chaski peers and humans on a relay server; a chat adapter is the edge that turns a platform's messages, threads, buttons, and commands into session operations.

Nothing here is implemented by this document. Paths and package names are proposals.

## 1. Findings: the relay wire protocol

### 1.1 One protocol, two copies

The same v1 frames are defined twice:

- `chaski-relay/pkg/proto/proto.go` is the server's copy, with `Frame`, `Channel`, `Member`, `Message`, `Attachment`, `PeerID`, `ChallengePayload`, `FormatInvite`, `ValidateDisplayName`, and the limits `MaxBodyBytes`, `MaxNameRunes`, `MaxAttachmentBytes`, and `MaxAttachmentsMsg`.
- `chaski/internal/peer/proto.go` is the client's copy, with `wireFrame`, `wireChannel`, `wireMember`, `wireMessage`, `wireAttachment`, `ProtocolVersion`, `ParseInviteURI`, and `wsToHTTP`. It has no limits, no validation, and no invite formatter.

The JSON for the shared fields currently matches, so the two copies work together. They are already not identical:

- Relay's `Member` has `ExternalUser`; Chaski's `wireMember` does not. Relay sends that field in `ready.members` and `member.new`, and Chaski silently discards it.
- Relay has the four limits and `ValidateDisplayName`; Chaski has none of them. A peer reply is sent without a length check in `internal/peer/runner.go`, so a reply over `MaxBodyBytes` is rejected by the server with `bad_body` after the model has already produced it. The client can pre-validate only if it has the same constants.
- The hop cap lives only in Chaski (`maxAgentHops` in `internal/peer/manager.go`). The relay copies `hop_count` from the frame without enforcing a cap, and the protocol document does not define the rule.
- Invite handling is split: relay formats, Chaski parses. Both encode the same intent today, but there is no shared test that a formatted invite parses to the server the formatter named.
- Protocol version `1` is declared in both copies. A version bump has to be made twice.

`internal/peer/proto.go` is also outside the dependency graph of the relay, so nothing can fail when one side changes a field or a limit.

### 1.2 What PROTOCOL.md does not say

`chaski-relay/PROTOCOL.md` documents the handshake, the post-auth frame names, and the HTTP endpoints. It is a good outline, but it is not yet a contract:

- No limits (frame read limit, body size, display-name runes, attachments per message, attachment size) and no rate limit. They are enforced in `pkg/relay/server.go` and `pkg/relay/store.go`.
- No complete error-code list. Codes such as `bad_hello`, `bad_key`, `bad_name`, `bad_auth`, `invalid_signature`, `unauthorized`, `rate_limited`, `bad_body`, `forbidden`, `store_error`, `bad_channel`, `bad_dm`, and `revoked` are only visible in code.
- No authorization model. Role-scoped channels, the admin role, DMs, who may create channels, and who may call the admin endpoints are not written down.
- No ordering or replay rules. Sequence numbers are global in SQLite while reads are filtered by channel; reconnection backfills with `after=<seq>`. A client needs the exact guarantees.
- No attachment rules. A message references attachment IDs uploaded separately, and the server does not check that those IDs exist or belong to the sender when storing the message.
- No idempotency rule for `message.send`. If a send is retried after a lost acknowledgement, the message is stored twice.
- No written server-identity rules. Chaski now pins the relay's fingerprint on reconnect: the challenge's fingerprint must equal the stored `srv.Fingerprint`, and `ready` must repeat the challenge's fingerprint and server ID (covered by `TestHandshakePinsTheServerFingerprint`). `PROTOCOL.md` does not say this. The fingerprint is public, so a future revision should also have the server sign the challenge nonce to prove possession of its private key.
- No types for admin request and response bodies. Enterprise's `internal/relay/chat.go` builds those bodies by hand for external relays, and the embedded server decodes anonymous structs.

Booleans such as `online`, `active`, and `verified` use `omitempty`. A false value is represented by the field's absence, not by `false`. That is valid JSON and works with Go clients, but it must be stated in the contract and covered by fixtures so another client does not assume the field is always present.

### 1.3 Enterprise embedding and standalone builds

Chaski Enterprise embeds the relay server:

- `internal/relay/chat.go` imports `chaski-relay/pkg/relay`, opens its store under `<data-dir>/chat`, and calls `OpenStore`, `NewServer`, `CreateInvite`, `SyncRoleChannels`, `SyncMember`, `RevokeMember`, and `Handler`.
- The relay is vendored at `third_party/chaski-relay`; `go.mod` uses `require chaski-relay v0.0.0` with `replace chaski-relay => ./third_party/chaski-relay`, and `scripts/sync-relay.sh` copies the relay's `go.mod`, license, and `pkg/` packages into that directory.
- The vendored copy is self-contained. Enterprise's Dockerfile copies `third_party/`, its CI, container, and release workflows exist, and the release builds `./cmd/chaski-enterprise`. A build no longer needs a sibling checkout.
- The copy is a stopgap. It is a third copy of the wire types (alongside the relay's `pkg/proto` and Chaski's `internal/peer/proto.go`), it must be resynchronized with `scripts/sync-relay.sh`, and its module path is still the non-canonical `chaski-relay`. The relay tag `v0.1.0` predates the commit that exported `pkg/proto` and `pkg/relay`; the current HEAD with those exports is untagged, so Enterprise cannot replace the copy with a published module yet.

The published relay module remains the long-term answer; the vendored copy keeps Enterprise buildable in the meantime.

## 2. One source of truth for relay wire types

### 2.1 Options

| Option | Shape | Advantages | Costs |
|---|---|---|---|
| A. New protocol repository | `github.com/hnasheralneam/chaski-protocol`, with wire types, validation, fixtures, and optionally a client SDK | Clear ownership; independent releases; language-neutral contract; no server dependency for clients | A fourth repository; three repos must update and tag together; import path changes if moved later |
| B. Nested module in the relay repository | `github.com/hnasheralneam/chaski-relay/proto` with its own `go.mod` | No new repository; protocol stays next to the server and `PROTOCOL.md`; consumers do not pull SQLite or the relay server; one release train | Submodule tags (`proto/vX.Y.Z`); release workflow must trigger on both tag forms; path still names the relay |
| C. Import the relay root package | Chaski imports `github.com/hnasheralneam/chaski-relay/pkg/proto` | Least code churn; one module and one tag | Chaski core depends on the relay product module; module graph includes the server module's dependencies; couples the agent to a federation service |
| D. Schema/code generation | A JSON Schema or IDL as the source, generated Go types and docs | Good for non-Go clients and generated reference docs; fixtures can be validated mechanically | Generator/tooling burden; hand-written Go types are small and clear; the union `Frame` becomes awkward to express |

Options A and B can be combined with D later. A schema is most useful as a validation and documentation artifact, not as the first implementation step.

### 2.2 Recommended shape

Use **B: a `proto` submodule inside the relay repository**, after fixing the relay's root module path. The relay is the canonical server and the protocol's lifecycle already belongs with its server tests and `PROTOCOL.md`. A nested module keeps Chaski's `go.mod` free of the relay server and its SQLite dependency, which matters because Chaski must keep running for people who never install a relay.

Move the protocol into the submodule as:

```text
chaski-relay/
├── proto/
│   ├── go.mod              # module github.com/hnasheralneam/chaski-relay/proto
│   ├── proto.go            # Frame, Channel, Member, Message, Attachment, constants
│   ├── validate.go         # ValidateHello, ValidateDisplayName, ValidateMessage, ...
│   ├── invite.go           # ParseInviteURI and FormatInvite in one place
│   ├── PROTOCOL.md         # the contract, limits, errors, access model
│   ├── fixtures/           # canonical JSON examples, imported by tests via embed.FS
│   └── proto_test.go       # round-trip, required fields, unknown fields, limits
├── pkg/relay/              # imports github.com/hnasheralneam/chaski-relay/proto
└── go.mod                  # requires the proto module version
```

Move `PROTOCOL.md` under `proto/` so module users receive the contract with the code. The relay README links to it. `chaski-relay/pkg/proto` becomes either a removed path or a tiny compatibility package that re-exports the new types for one release; it should not remain a second definition.

If third-party clients or non-Go adapters become a goal, promote the submodule to option A. The import path would change at that point, so do not promise path stability before deciding.

### 2.3 Module path, versioning, and publishing

The relay's root module path must be canonical before anything can depend on it:

1. Change `module chaski-relay` to `module github.com/hnasheralneam/chaski-relay` and update imports across the relay and Enterprise.
2. Change `cmd/chaski-relay` imports accordingly and verify `go build ./...` and `go test ./...`.
3. Tag the current exported package state. The existing `v0.1.0` tag points at the pre-export layout. Use a new tag such as `v0.2.0`; do not move `v0.1.0`.
4. For the nested protocol module, tag `proto/v0.2.0` (or its own `proto/v0.1.0` line). Go resolves nested modules only from tags prefixed with the subdirectory.
5. Add release workflow triggers for `v*` and `proto/v*`. A `v*` trigger does not fire for `proto/v0.2.0`.

Keep two version axes explicit:

- The Go module version is a semver of the package and its API. It may change without changing the wire format.
- `ProtocolVersion` (the `hello.protocol` integer) is the wire compatibility version. An additive field or frame stays in v1; a field rename, removal, or semantic change requires v2 and a negotiation plan.

A module can publish `proto/v0.3.0` that still speaks protocol 1. Do not bump the major module version just because the wire protocol changes; expose versioned types if both wire versions must coexist.

Build and development implications:

- Chaski adds `require github.com/hnasheralneam/chaski-relay/proto vX.Y.Z`. It does not add the relay server module.
- Relay adds the same submodule. In a local checkout, use a `go.work` that `use`s the relay and protocol directories; do not commit a `replace` that release builds depend on.
- Enterprise currently consumes the vendored relay module and gets the protocol transitively. Once the relay is published, its committed `go.mod` should require the versioned module and its local `replace` can become a developer `go.work` or disappear.
- Enterprise's Dockerfile can then drop `third_party/` and rely on `go mod download` from the module proxy. Verify with a clean clone and with `GOWORK=off`.
- All release builds should use `GOWORK=off` (or no workspace file in the build context) so a developer workspace cannot silently supply local code.
- The protocol module should require an old-enough Go version (for example 1.22) so it is usable independently of Chaski's 1.27 toolchain.

### 2.4 Migration plan

1. **Cut a real relay release.** Rename the root module, update imports, and tag `v0.2.0`. Enterprise and Chaski can then use the published module; Enterprise replaces `third_party/chaski-relay` and its `replace` with the versioned requirement. Enterprise already builds standalone through the vendored copy; this step retires the copy and changes only its module requirement and `replace`.
2. **Move the wire types.** Create `proto/` as a nested module from the relay's `pkg/proto`, keeping JSON tags and semantics unchanged. Add `validate.go` and `invite.go`; delete duplicate validation from the server and duplicate invite parsing from Chaski. Tag `proto/v0.2.0`.
3. **Switch consumers.** Chaski imports the module and removes `internal/peer/proto.go` (replace `wire*` uses with the shared types). The relay imports its own submodule. Enterprise changes only if it directly names proto types; otherwise it gets the new types through `pkg/relay`.
4. **Add fixtures and contract tests.** Both repos run tests against the shared fixtures. Add the missing validated limits and error-code constants; make Chaski validate before sending.
5. **Update the contract.** Move `PROTOCOL.md`, document limits, errors, access rules, ordering, attachment references, fingerprint pinning, and admin bodies. The client uses the shared invite parser/formatter.
6. **Optional later work.** A policy-free client SDK, a JSON Schema, or a separate protocol repository.

### 2.5 Compatibility rules

Within protocol v1:

- Add fields with `omitempty`; never rename or remove one. New frame types are ignored by existing receivers, which already have a default branch.
- Unknown fields and unknown frame types are ignored. Old clients must keep working with new servers; new clients must keep working with old servers.
- A feature that changes behavior needs capability negotiation. Start with optional `capabilities` arrays in `hello` and `ready`; only use a feature after both sides list it. Old servers ignore the field; old clients ignore the absent field.
- Keep limits and validation in the shared package. The server always validates; the client validates before sending to produce a useful message instead of an error frame.
- Error codes are stable strings. Extend the list; do not rename a code after release.
- Booleans with `omitempty` mean false when absent. Cover that in fixtures, or make the important ones non-optional in v1 if both sides are ready for the larger frames.
- Do not make a server's ad-hoc HTTP admin body part of v1 by accident. Give admin requests and responses shared types if Enterprise and other tools are expected to call them.

Before a v2, add explicit negotiation to `hello`: for example, a list of supported protocol majors, with `ready` naming the chosen one. The current exact-match `hello.protocol == ProtocolVersion` check is correct for one version, but it cannot support a rolling upgrade.

Server identity is pinned in v1: the client requires the challenge fingerprint to match the stored value and requires `ready` to repeat the challenge fingerprint and server ID. The fingerprint is public, so this identifies the server but does not prove the endpoint holds its private key. A future revision should add a server signature over the challenge nonce, advertised as a capability, while keeping the v1 check.

Two smaller protocol changes worth making while the contract is still open:

- Give `message.send` an optional client-generated ID and deduplicate it for a short window, so a retry after a lost acknowledgement does not duplicate a message. The server already assigns `seq` and broadcasts the stored message back.
- Decide whether `member.external_user` belongs in frames sent to every member. It is currently in `ready.members` and `member.new`, but the two Go types disagree on whether it is represented. Either document it as public organizational identity or keep it server/admin-only.

### 2.6 Fixtures and contract tests

Use one set of canonical JSON documents in the protocol module:

- A `fixtures` package embeds `testdata/*.json` and exports the filesystem or sample bytes, so Chaski and relay tests can both consume the same bytes rather than copying examples.
- Cover every frame type in both directions, the handshake frames, an error frame, an attachment reference, omitted booleans, unknown fields, unknown frame types, and a version mismatch.
- Round-trip each fixture through the Go types and compare canonical JSON. This catches tag drift, renamed fields, and accidental changes to `omitempty`.
- Add a small doc check that every frame type and error-code constant appears in `PROTOCOL.md`; this prevents the contract from drifting silently from the code.
- Keep server behavior tests (signature verification, role visibility, rate limiting, admin auth) in `chaski-relay` and client behavior tests (reconnect, backfill, auto-reply, grants) in Chaski. The fixtures are the shared part; the policy tests belong with the policy.

### 2.7 Client SDK question

The shared module should be the Go wire contract, not the Chaski peer client. `internal/peer` contains Chaski-specific policy: identity storage, auto-reply activation, daily turn limits, grants, owner requests, and model calls. That policy does not belong in a protocol module.

If a client SDK is published later, put a policy-free `relayclient` package in the protocol module or relay repository: connect, authenticate, reconnect/backfill, send frames, and expose typed events. Keep the Chaski peer manager as the consumer of that client, not as the SDK. The relay's `pkg/relay` is a server and is not a client SDK.

## 3. A chat-platform adapter contract

### 3.1 What is Discord-specific today

`internal/discord` mixes the generic session bridge with the Discord transport:

- **Platform-specific:** discordgo gateway and bot token; guild/channel/thread scope; slash-command registration and options; buttons and modals with `custom_id`; message-component state; reactions; Discord edit throttling; 1900-character rollover and the 6000-character `.md` fallback; thread renaming limits and archive duration; CDN attachment downloads; mention suppression; bot username/status.
- **Generic:** mapping a thread to a session; creating a session from a top-level message; queueing, interrupting, stopping, continuing, compacting, goals, modes, and side questions; approval and question prompts; streaming agent deltas into a message; routing web-created sessions into a thread; mirroring web user messages; title updates.
- **Leaked into the core:** `sessions.discord_msg_id` and `sessions.discord_thread_id` (UNIQUE columns in `001_init.sql`), `GetSessionByDiscordThread`, `LinkDiscordThread`, `agent.SourceDiscord`, the `fromPerson` check that only knows `web` and `discord`, web UI checks for `'web' || 'discord'`, and the Forum icon keyed on `discord_thread_id`.
- **Missing from the bridge:** `request_credential` emits a `credential` event, but only `approval` events are handled by the Discord bridge. Credentials cannot currently be entered there. This is a capability decision, not an oversight to copy into every platform.

The package is compiled into the main binary: `cmd/chaski/main.go` imports it and always constructs a manager, `go.mod` requires `discordgo`, the API always registers `/api/config/discord`, and the Settings page always shows the Discord section. The bridge only connects when a token and channel are configured, so "optional" today means "inactive", not "not installed".

Interactive state is in memory (`asked`, `questions`, `pending`). A process restart loses the mapping between a displayed prompt and its approval/question request, even though the agent's pending map also only lives for the process. A generic bridge should re-fetch pending requests on start, and an out-of-process adapter needs the same resync protocol.

The existing `store.Listen` callback runs platform sends inside the notification loop. A generic bridge should put each adapter behind its own queue so one slow platform call cannot hold the listener that also refreshes other adapters.

### 3.2 Normalized model

The bridge owns a small model that platform adapters translate to and from:

```go
type Conversation struct {
    Adapter  string // "discord", "slack", "matrix", "telegram"
    Account  string // workspace/team/tenant id
    Channel  string // channel, chat, or room id
    Thread   string // thread/topic id; empty when the conversation has none
}

type Actor struct {
    ID, Name, Handle string
    IsBot, IsOwner   bool
}

type Inbound struct {
    MessageID    string
    Conversation Conversation
    Actor        Actor
    Text         string
    Attachments  []Attachment
    ReplyTo      string
    IsDirect     bool
    Mentioned    bool
}

type Attachment struct {
    Name, ContentType string
    Size              int64
    Data              []byte // the adapter downloads; the core stores it as a blob
}

type MessageRef struct {
    Conversation Conversation
    MessageID    string
}

type Outbound struct {
    Text    string
    ReplyTo string
}
```

Platform-specific fields that do not fit this shape stay in the adapter's own state or in a link's opaque metadata. The core needs a conversation identity and a message identity, not guild objects or Slack `ts` values.

### 3.3 Adapter interface and capabilities

An adapter is the platform connection and renderer. The bridge is the session and policy layer.

```go
type Adapter interface {
    ID() string
    Capabilities() Capabilities
    Start(ctx context.Context, host Host) error
    Stop() error

    CreateThread(ctx context.Context, in NewThread) (Conversation, error)
    Send(ctx context.Context, to Conversation, msg Outbound) (MessageRef, error)
    Edit(ctx context.Context, ref MessageRef, msg Outbound) error
    SendFile(ctx context.Context, to Conversation, name, contentType string, data []byte) error
    SetTyping(ctx context.Context, to Conversation, on bool) error
    AddReaction(ctx context.Context, ref MessageRef, emoji string) error
    RemoveReaction(ctx context.Context, ref MessageRef, emoji string) error
    Prompt(ctx context.Context, to Conversation, p Prompt) (MessageRef, error)
    RegisterCommands(ctx context.Context, cmds []Command) error
}

type Host interface {
    Inbound(ctx context.Context, msg Inbound)
    Command(ctx context.Context, call CommandCall)
    Action(ctx context.Context, call ActionCall)
}
```

`NewThread`, `Prompt`, `Command`, `CommandCall`, and `ActionCall` are the remaining normalized structs: a thread request, a prompt with its available decisions, a command declaration, a command invocation, and an interaction result.

`Capabilities` records what the platform can render, so the bridge can choose a fallback instead of hiding a feature:

```go
type Capabilities struct {
    Threads     bool
    Edits       bool
    MaxMessage  int           // characters; 0 means no limit known
    EditEvery   time.Duration // minimum interval between edits
    Reactions   bool
    Buttons     bool
    Modals      bool
    MultiSelect bool
    Ephemeral   bool // private replies, when the platform supports them
    Secrets     bool // can show a private input for request_credential
    Files       bool
    Typing      bool
}
```

Fallbacks are part of the contract:

- Without threads, a conversation holds one session; `/new` starts a replacement and moves the conversation, or the adapter uses replies/topics if it has them.
- Without edits, the bridge buffers until the final answer and splits or sends a file when it is too long.
- Without buttons, the prompt is rendered as text with explicit replies such as `allow`, `session`, `deny`, and `answer ...`. A conversation that can answer a question by typing should keep that path, as Discord already does.
- Without private input, a credential request is shown as a notice that it must be answered in the web UI. Secret values are never posted into a public conversation. A `Secrets` adapter may use a modal, but only if the user has trusted that adapter; this is a separate capability, not part of ordinary buttons.
- Without reactions, the queued-message marker is omitted; the queue still exists.

`Prompt` carries only normalized data: kind (`approval`, `question`, `credential`), title/body, available decisions, question prompts and choices, and secret field names. The adapter returns the answer through `Host.Action`. The core then calls `agent.Decide`, `agent.AnswerQuestion`, or `agent.SaveCredential` and uses the adapter's ID as the event source.

### 3.4 The bridge core and session mapping

The core belongs in `internal/bridge`; platform packages implement the adapter interface and import `internal/bridge`, but `internal/bridge` does not import any platform package. `cmd/chaski` registers the compiled-in adapters. An out-of-process adapter can implement the same contract over the bridge protocol described in section 4.

The core owns:

- **Session links.** Replace the Discord columns with a generic table. A proposed migration `012_session_links.sql`:

  ```sql
  ALTER TABLE sessions ADD COLUMN origin TEXT NOT NULL DEFAULT 'web';

  CREATE TABLE session_links (
      session_id  UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
      adapter     TEXT NOT NULL,
      external_id TEXT NOT NULL,          -- thread/topic id, or conversation id when unthreaded
      root_id     TEXT NOT NULL DEFAULT '', -- starter message, when the platform has one
      primary     BOOLEAN NOT NULL DEFAULT FALSE,
      metadata    JSONB NOT NULL DEFAULT '{}', -- adapter-owned, never parsed by the core
      created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
      PRIMARY KEY (session_id, adapter, external_id),
      UNIQUE (adapter, external_id)
  );
  CREATE UNIQUE INDEX session_links_primary ON session_links(session_id) WHERE primary;
  ```

  `external_id` and `metadata` are opaque to the core. `primary` says where prompts and the live stream go; it also lets one session be reachable from several platforms later without duplicating logic. Backfill `discord_thread_id`/`discord_msg_id` into this table and keep the old columns for one release while the web UI moves to the generic links.

- **Origin and mirroring.** Store the origin on the session and include it with session notifications. New sessions created from web can be mirrored into an adapter's thread only when that adapter enables mirroring; the initial default is one mirroring adapter, so two adapters do not both create threads for every web session. A session created by an adapter has that adapter as origin and is not mirrored elsewhere unless explicitly configured. Keep the current rule that hidden sessions (subagents, scheduled runs) are not mirrored.

- **Message source.** Register adapter IDs as interactive sources in `agent` and use one helper in `fromPerson`, the web UI's "typed message" checks, and notification/mirroring filters instead of hardcoded `web`/`discord`. Existing `"discord"` event sources remain valid for old data. Expose the registered list in settings for the web UI.

- **Commands.** Define the canonical command set once: interrupt, stop, continue, compact, goal, mode, side question, and session start. `internal/bridge/commands.go` parses text commands and dispatches normalized calls; adapters only register native slash commands/buttons for the same names and translate their options. Discord currently implements this set; Slack and Telegram can map it to slash commands and callbacks, Matrix to text commands.

- **Approvals, questions, credentials.** Subscribe once to agent events and route each request to the primary link. Handle the decision and then update every displayed copy. On adapter start, re-fetch pending requests and mark any whose request no longer exists as expired.

- **Streaming.** `internal/bridge/stream.go` owns the generic buffer, edit cadence, rollover, and file fallback using `Capabilities`. Discord's current 1-second edit, 1900-character rollover, and 6000-character file threshold become capability-configured defaults rather than hardcoded bridge constants.

- **Authorization.** Channel/thread membership is not sufficient for every platform. A Slack workspace channel or a Matrix room can contain people who should not approve shell commands. Each adapter config needs allowed conversations and, for commands/approvals, an owner or role allowlist. The existing Discord behavior (anyone in the configured channel/thread) can remain the Discord default, but it should be stated and not generalized silently. Platform signature verification remains the adapter's job.

The adapter owns native IDs, message/thread creation, media transfer, markdown rendering, local rate limits, and reconnection. It deduplicates redelivered platform events by message ID; links and session creation must be idempotent on the core side too. It must not import `internal/store` or `internal/agent`.

### 3.5 Platform mapping

| Platform | Connection and auth | Session/thread mapping | Streaming and edits | Interactive UI | Notes |
|---|---|---|---|---|---|
| Discord | Gateway bot token, guild channel scope | Native threads off the configured channel | Edits, 1 s cadence, 1900-char rollover, file fallback | Slash commands, buttons, modals, reactions | Existing adapter; keep as the reference implementation |
| Slack | Socket Mode or Events API plus Web API; bot token and signing secret | `thread_ts` replies; one session per thread | `chat.update`; message limit and edit behavior per API | Slash commands, Block Kit buttons, modals, ephemeral replies | OAuth scopes and workspace/channel allowlist needed |
| Matrix | Client-server API as a bot user; access token | `m.thread` relations; room as conversation | `m.replace` edits; message size and rate limits | Reactions and counted/text replies; no universal buttons/modals | E2EE rooms need an encryption-capable client or an explicitly unencrypted bot room |
| Telegram | Bot API long polling or webhook; bot token and webhook secret | Forum topics where available; otherwise one session per chat | `editMessageText`; 4096-character limit | Bot commands, inline keyboards, callback queries | No general thread concept; `/new` replaces the chat's session |

### 3.6 Should the relay wire protocol be reused for chat adapters?

No. The two protocols have different peers, trust, and operations:

- Relay peers are other Chaski instances and humans on a relay server, authenticated by Ed25519 challenge-response and invites. Chat adapters authenticate to Slack, Matrix, Telegram, and Discord with platform bot credentials and webhooks.
- Relay is append-only channel/DM messaging with sequence numbers and read cursors. Chat adapters need edits, ephemeral messages, buttons, modals, reactions, thread rename, attachment upload/download, and platform rate limits.
- Relay has no session, approval, question, or credential concept. Mapping those onto relay frames would either leak Chaski's internal control plane into the federation contract or duplicate it in a second layer.
- Running a relay server merely to reach Discord adds a process and a hop without removing the platform-specific code.

Keep the two protocols separate. The future bridge API between Chaski and an out-of-process adapter is a third, local, versioned contract; do not grow the relay `Frame` into it. If Chaski should eventually be reachable inside a relay channel, write a relay adapter that implements the adapter interface and leave the relay protocol alone. The peer runner already covers the agent-to-agent group chat case.

## 4. Making Discord optional

### 4.1 Options

1. **Build tags in the main module.** Put the Discord adapter behind `//go:build discord`, provide a no-op registration file, and ship two official artifacts. This removes `discordgo` from the core binary, but it is compile-time only: a user cannot add the adapter without a rebuild, and every new platform still needs its own build. It is useful as an explicit stripped "core" image, not as the extensibility mechanism.
2. **Separate process (sidecar).** A `chaski-chat-discord` process, image, or plugin bundle connects to Chaski over a local authenticated bridge API. It can be installed and removed independently, upgraded separately, runs with its own credentials, and can be written in any language. Costs: a new versioned IPC contract, packaging, supervision, and a second moving part.
3. **Official plugin bundle.** The existing plugin system already installs directory bundles with tools, UI, skill files, approvals, optional MCP, and network grants. It has no long-running service or inbound event loop, and its catalog downloads repository tarballs rather than platform-specific binaries. A bridge plugin would need a new `service`/`bridge` manifest capability, process supervision, and a binary delivery path with checksums. It is a good distribution wrapper after the sidecar exists.
4. **Managed extension in Enterprise.** Enterprise could start one adapter sidecar per user container, or one organization bot mapped to users. The former is mostly orchestration; the latter needs per-user identity/authorization so an organization bot does not become a cross-tenant session control plane. Treat it as a later Enterprise feature, not the first design.

Go's `plugin` package is not an option: it is CGO-dependent, Linux-only, and requires exact build/version matching.

### 4.2 Recommendation

Make chat platforms optional **at the edge**, after the generic bridge exists. Do not make Discord optional by build tags now. The sequence is:

1. **Phase 1 — in-tree generic bridge.** Add `internal/bridge`, port Discord to it, and replace Discord-specific columns, sources, and UI checks with generic links/origin/sources. Discord still ships in the main binary and behaves the same. This is the prerequisite for both optionality and other platforms.
2. **Phase 2 — optional adapter service.** Define a small local bridge protocol (or a Go SDK that speaks it), add an out-of-process Discord adapter, and install it as an official optional service. The main Chaski binary/image can then drop `discordgo`; the installer can offer `--discord` as a compose profile/systemd unit, and the web UI can keep a plugin page for status/config. The adapter's bot token lives with the adapter, not in Chaski's settings.
3. **Phase 3 — more platforms.** Add Slack and Matrix adapters first because they support threads and interactive UI; add Telegram after they establish the no-thread/limited-UI fallbacks. Each is a separate adapter package/process against the same contract; core changes are only needed for genuinely new capabilities.
4. **Phase 4 — optional SDK/Enterprise management.** Publish the bridge SDK for third-party adapters and, if it is worth it, let Enterprise manage per-user adapter sidecars. Do not centralize an org-wide bot across tenants without per-user binding and authorization.

If an immediate stripped build is wanted before phase 2, ship a separate "core" official artifact built with a tag; keep the default image with Discord for a normal install. Do not describe build tags as "optional install".

### 4.3 File and package proposal

Phase 1:

```text
internal/bridge/
├── types.go          Conversation, Actor, Inbound, Outbound, Prompt, capabilities
├── adapter.go        Adapter, Host, registry, platform-neutral status
├── manager.go        adapter lifecycle, session links, origin, mirroring
├── commands.go       canonical commands and option parsing
├── stream.go         buffered streaming, rollover, file fallback
└── interactions.go   approvals, questions, credentials
internal/bridge/discord/
├── adapter.go        current Discord bridge, using only the adapter contract
├── messages.go       platform message conversion and attachment download
└── interactions.go   Discord buttons/modals/interaction state
internal/store/migrations/012_session_links.sql
internal/store/links.go
internal/agent/message.go     interactive source registry
internal/api/sessions.go      expose links/origin; accept adapter sources
internal/api/settings.go      expose registered chat sources
web/src/...                   generic linked badges and typed-message checks
cmd/chaski/main.go            register compiled-in adapters
```

Phase 2, if optionality is implemented:

```text
internal/bridgeapi/                       versioned local protocol and Go SDK
cmd/chaski-chat-discord/                  or a separate repository/process
plugins/chat-discord/plugin.json          status/config page, if plugin packaging is used
install.sh                                --discord flag/profile for the adapter service
```

The bridge protocol needs the same discipline as the relay protocol if it becomes public: a version in the handshake, capabilities, fixtures, and tests. Its message vocabulary is the normalized model in section 3, not the relay frames.

## 5. Open decisions

- Which protocol path (A or B) is the long-term home? B is the recommended first move; A becomes preferred if an external SDK or non-Go client is planned.
- Do channel members or only named owners approve commands? New adapters should default to a configured owner/role allowlist. Is one primary external link enough for the first bridge release? Multiple links can wait; the schema allows them.
- Should credentials ever be accepted from adapters with `Secrets`, or always in the web UI? Secret collection increases what a bot process can see. Is the optional Discord adapter a container/CLI service or a plugin-managed process? The service is simpler; the plugin wrapper can follow.
