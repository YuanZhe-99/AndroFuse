# AGENTS.md

Operating guide for agents working on **AndroFuse**. This file holds **only** rules about how to
work in this repository. Everything describing what the product *is* or *does* belongs in
`doc/en-us/` — see [Where to read what](#where-to-read-what).

AndroFuse is an open-source Windows desktop integration client for Samsung DeX devices and general
Android devices, paired with an optional same-repository Android Companion APK. It uses **MyGo**
native UI (`package ui`, with shared `MyGo-UI`, `MyGo-Helper`, and `MyGo-Network` modules), **Go**
orchestration (`cmd/androfuse`, `cmd/androfuse-svc`), Java UID 2000 device helpers (`server/dexhelper`,
`server/appdisplay`), and a **Rust** core library (`core/androfuse-core`) shared across Windows
(`x64` and native `ARM64`) and Android (`arm64-v8a`). Treat the user's message as the change
request: plan, implement, verify, report.

## Required workflow

1. **Treat the user's message as the modification request.**
2. **Before any edit, run both pre-flight checks — every time, not only for releases:**
   - `git fetch` every configured remote (`origin` and `github`) and check whether the local branch
     is behind or diverged. Resolve any divergence before starting.
   - Check upstream dependencies (`go run ./tools/fetchdeps -check-upstream` for the embedded
     EasyTier release, plus `MyGo`, `MyGo-UI`, `MyGo-Helper`, and `MyGo-Network` module tags). If an
     upstream moved, follow [Upstream versions](#upstream-versions) first.
   - Repeat both checks right before a release commit.
3. **Read in order** per [Reading order](#reading-order). Plan when the work is non-trivial;
   multi-step plans live in `PLAN.md`.
4. **Keep changes scoped.** Do not revert or disturb unrelated work in the tree, and do not create
   empty placeholder crates or stub packages for future milestones.
5. **Update documentation in the same change set** per
   [Documentation standards and maintenance](#documentation-standards-and-maintenance).
6. **Verify** per [Verification](#verification).
7. **Report briefly, in English and Chinese:** what changed, what was verified (with concrete
   evidence), the current version, the configured remotes (masked per
   [Remotes, secrets, and licensing](#remotes-secrets-and-licensing)), and anything that could not
   be run.
8. **Ask before pushing.** Never commit, tag, push, or release without explicit user confirmation.

## Reading order

When you need to understand code, read in this order and stop as soon as you have what you need:

1. **`doc/en-us/`** — start here, always: `architecture.md` for system shape and cross-cutting
   invariants, `functions/INDEX.md` to locate the right package or crate, and the topic docs for
   behavior.
2. **`PLAN.md`** — while a multi-step plan is open, for active milestones, compatibility matrices,
   and unimplemented designs.
3. **Comments in the source** — the Function Explanation Layer on each declaration.
4. **The implementation** — only when the docs and comments are insufficient, or when you must
   confirm actual behavior before changing it.

Do not jump straight to reading source bodies. Where docs and code disagree on something you are
about to change, verify against the code, then fix the docs in the same commit.

## Where to read what

| Question | Read |
|---|---|
| Active multi-step implementation plan (only while a plan is open) | `PLAN.md` |
| Documentation map and pinned toolchain / upstream versions | `doc/en-us/README.md` |
| Installation, everyday usage, work modes, Companion sharing, cross-network setup, CLI & shortcuts, local data & uninstallation, troubleshooting | `doc/en-us/user-guide.md` |
| Processes, packages, crates, shared modules, C ABI (`androfuse_abi_version`), state directory, cross-cutting invariants | `doc/en-us/architecture.md` |
| Single-row-per-package/crate directory of roles and entry declarations | `doc/en-us/functions/INDEX.md` |
| Wire protocols (`scrcpy v5.0.1`, isolated app displays, DeX loopback, UID 2000 daemon, Companion TLS 1.3, NV12 ABI v6, leases, camera/mic, MCP) | `doc/en-us/protocols.md` |
| Verified upstream contracts (MyGo, MyGo-UI/Helper/Network, Kyokai, scrcpy, EasyTier, ScrcpyDeX, DX-Manager, MyDeX, DeXDesk, DeXter, AOSP display/power services) | `doc/en-us/upstream.md` |
| Reused third-party code, licenses, and trademark notices | `doc/en-us/third-party.md` |
| Per-platform OS integration details, verification coverage, and known limitations across Windows x64/ARM64 and Android/One UI | `doc/en-us/platform-notes.md` |
| Build prerequisites, commands, Android bridge template check, `displayprobe`, release signing, CI & release verification | `doc/en-us/development.md` |
| Structural mirror rules and English→Chinese terminology glossary | `doc/en-us/translation-guide.md` |
| Release changelog and historical upstream version pins | `doc/en-us/version-history.md` |
| Shared UI, file/IPC, and networking modules (`MyGo-UI`, `MyGo-Helper`, `MyGo-Network`) | [Working with shared Go modules](#working-with-shared-go-modules) |

New concept docs are added with the code they describe; add their rows here and in `doc/*/README.md`
in the same commit.

## Documentation standards and maintenance

**Docs are the primary artifact. Update them first, and never let them drift.** Put product and
architecture explanations in `doc/`, never in `AGENTS.md`. Follow these 12 long-term maintenance
rules on every change:

1. **Distinct document roles**:
   - **Root `README.md`**: Public landing page for users and evaluators — concise product overview
     and use cases, supported platforms table, grouped core capabilities, download/install & quick
     start, CLI and keyboard shortcut quick reference, source build instructions, network/privacy
     transparency, documentation links, upstream acknowledgments, and license/trademark summary. Do
     not paste release-note banners, progress blurbs, or `PLAN.md` links into `README.md`.
   - **`doc/*/user-guide.md`**: Task-oriented end-user documentation covering installation, phone
     pairing and connection, workspace navigation, independent app windows, Samsung DeX, phone
     mirroring, camera, Companion sharing, cross-network setup, built-in Android VM, tray & CLI
     reference, local data/credentials/updates/uninstallation, and troubleshooting.
   - **Topic & concept docs (`architecture.md`, `protocols.md`, `platform-notes.md`, `upstream.md`,
     `third-party.md`)**: Authoritative, timeless specifications of **current** design, wire
     contracts, OS integration, and licensing.
   - **Developer & operations docs (`development.md`, `translation-guide.md`)**: Build toolchains,
     verification gates, Android bridge template checks, `displayprobe`, release signing, CI/CD
     delivery pipelines, and bilingual glossary rules.
   - **`doc/*/version-history.md`**: Chronological release changelog and historical upstream pins.
2. **Audience and tone**: Write for general users and external developers — never as progress
   reports to the maintainer. Never write status-report banners, work summaries, debugging diaries,
   QA run transcripts, dated lab-notebook experiments, AI conversation artifacts, or references to
   "the owner", "the maintainer's computer/phone", or internal working-tree status in `README.md` or
   `doc/`.
3. **Platform neutrality and source-verified accuracy**: Windows (`x64` and native `ARM64`) and
   Android (`arm64-v8a` Companion plus rootless ADB targets and the optional headless VM) are
   first-class supported targets. Never describe one OS or CPU architecture as the "primary
   development platform" or call other supported targets "experimental backends". Verify every
   documented flag, path, version, protocol field, and UI label against actual source code, and
   state genuine scope boundaries and known limitations objectively in `platform-notes.md`.
4. **No patch-summary accumulation, `PLAN.md` leaks, or inline changelogs**: Never prepend or append
   raw commit or patch summaries to the top or bottom of a file, and never narrate historical
   version progression inside concept or user docs (avoid `"In 0.3.0..."`, `"Since V3..."`,
   `"As 0.2.3 did..."`). Active multi-step plans live **only** in `PLAN.md` — never in `doc/` or
   `README.md`, and `doc/` must never cite `PLAN.md` section or milestone IDs (such as
   `PLAN §9.1-1`, `M1a`, `M3b`, or `Spike S1`; durable architectural invariant IDs `INV-01`–`INV-13`
   remain valid). Delete items from `PLAN.md` as soon as they move into implemented concept docs,
   and delete `PLAN.md` when the plan is complete.
5. **`doc/*/functions/INDEX.md` single-unit-per-row rule**: Maintain strictly **one table row per
   repository-owned package, Java helper, or Rust crate** (`cmd/*`, `internal/*`, `locales`,
   `server/*`, `tools/*`, `core/*`), reconciled against actual repository directories and real
   source declarations. Never add multi-package rows, PR/commit-scoped rows, wildcard pseudo-symbols,
   or rows for packages owned by external `MyGo-*` modules; merge new symbols into their owning
   unit's row.
6. **Complete `doc/en-us/` ↔ `doc/zh-cn/` structural mirroring and terminology**: Every language
   directory under `doc/` (`en-us` and `zh-cn`) must mirror the others file-for-file with identical
   relative paths, identical heading counts and heading level sequences (`#`–`####`), identical
   pipe-table row counts, and byte-identical fenced code blocks. `doc/en-us/` is authoritative;
   write natural, idiomatic Simplified Chinese technical prose in `doc/zh-cn/` (never awkward
   machine-translation phrasing) aligned with `doc/*/translation-guide.md` and shared MyGo-series
   terminology, adding new recurring terms to the glossary in the same commit.
7. **Link, anchor, and source-comment compatibility**: Verify all relative links and `#anchor`
   fragments across `README.md`, `AGENTS.md`, `doc/en-us/**`, `doc/zh-cn/**`, and source comments.
   Ensure `doc/zh-cn/` links point to `doc/zh-cn/` files and matching Chinese heading anchors; when
   renaming headings or files, update all incoming links in the same commit.
8. **Mandatory same-commit code-to-doc synchronization**: Any change to behavior, data or wire
   formats, FFI exports, local IPC, work modes, UI workflows, CLI flags, platform support,
   dependency versions, or CI/release workflows must update the affected docs and the
   `functions/INDEX.md` row in the **same commit**.
9. **Mandatory navigation index synchronization**: Whenever adding, merging, or reorganizing topic
   documents, update both `doc/*/README.md` and [Where to read what](#where-to-read-what) in
   `AGENTS.md` in the same commit.
10. **Read full sections before editing**: Always read the target section (and surrounding file
    structure) in full before editing documentation, weaving updates cohesively into the existing
    hierarchy rather than dropping unintegrated paragraphs at section boundaries.
11. **Mandatory documentation verification gate**: Always run `go run ./tools/checkdocs` and verify
    links/anchors before finishing any documentation edit. Never weaken, skip, or bypass
    `tools/checkdocs`.
12. **No version bumps or tags on documentation-only commits**: Documentation-only commits never
    modify `internal/version/version.go` or `mygo.json`, never create Git tags, and never trigger
    formal releases.

## Code, FFI, and UI authoring rules

**Function Explanation Layer.** Every function, method, and significant type carries a doc comment
(Go doc comments; Rust `///`) whose first sentence states its purpose (`"RunSelfCheck probes …"`).
Non-trivial declarations add short lines as needed:

- `Inputs:` important parameters only
- `Returns:` what the caller receives
- `Side effects:` state, file, network, process, or UI effects
- `Notes:` assumptions, edge cases, invariants (reference `INV-xx` where enforced)

Keep comments accurate in the same change as the code. Every Rust `unsafe` block carries a
`// SAFETY:` comment (`clippy::undocumented_unsafe_blocks` is denied), and every FFI export states
who owns each pointer it takes or returns.

**Code guidelines** (shared by the MyApps projects):

- Do not over-scope: make only requested or clearly necessary changes; no speculative flags or empty
  modules waiting for later work.
- Do not over-abstract: no single-implementation traits/interfaces, no builders for simple structs;
  fewer cohesive files beat thin wrappers.
- Do not over-defend: validate at true boundaries (FFI entry points, ADB/RTSP/socket inputs, disk
  files, OS APIs) and trust internal callers.
- Use the pinned language versions idiomatically (Go 1.27, Rust 2024 edition).
- Name concisely; reuse existing helpers; nothing allocates per frame on video/input paths.

**UI, localization, and test-fixture conventions:**

- MyGo UI code follows `.agents/skills/mygo-maintenance/SKILL.md`: window views mount once,
  controls use stable `.Key(...)` identities before children, and state changes use signals. Post
  background results with `Context.Post` or `Window.Update` and detach subscriptions with
  `ui.OnCleanup`.
- Interface copy is written in plain language for people using the app (no raw internal error codes,
  hashes, or file paths in main views; diagnostics belong in Technical details / Diagnostics).
- Interface strings go through the four ARB catalogs (`locales/en.json`, `locales/zh-Hans.json`,
  `locales/zh-Hant.json`, `locales/ja.json`); `go tool mygo i18n check` must pass, and
  `go tool mygo generate` commits `locales/catalog_gen.go`.
- Layout numbers and colors are named tokens in `internal/gui/style.go`, not scattered literals.
- Secret-shaped test fixtures (tokens, device keys, hashes) begin with `0123456789abcdef` or
  contain `fixture`, `dummy`, or `fake`, so `.gitleaks.toml` covers them; never add per-commit
  fingerprints to `.gitleaksignore` for test fixtures.

## Working with shared Go modules

Resolve `github.com/YuanZhe-99/MyGo-UI`, `github.com/YuanZhe-99/MyGo-Helper`, and
`github.com/YuanZhe-99/MyGo-Network` through `go.mod` with `GOWORK=off`. Read each module's
`doc/en-us/architecture.md` and `doc/en-us/functions/INDEX.md` in the directory reported by
`go list -m`. Import public packages and keep shared implementation in the owning repository:

- **MyGo-UI**: Reuse shell layout, caption buttons, reactive bindings, scroll retention, theme
  roles, tray flyout helpers, and `uitest` utilities. Keep AndroFuse's launcher state, device
  actions, session windows, and ARB catalogs in this repository.
- **MyGo-Helper**: Reuse `fsutil` bounded reads and atomic writes. Keep AndroFuse's per-user
  `internal/localapi` schema, `internal/bundlesig` / `tools/sign` keys, and `internal/lease`
  recovery rules in this repository.
- **MyGo-Network**: Reuse unified 4×4 `nodeid`, `bridge` (`mygo-netbridge/v1` App Network Assistant
  IPC), `arbitrator` (duplicate built-in EasyTier deduplication with 3-second disconnect debounce),
  `endpoints` (`ListenDynamicTCP`), `peerdisc` / `landisc` discovery, `dialer` (TUN vs. userspace
  SOCKS5 dialing), and `netaddr` (proxy-clean local address detection). Keep AndroFuse's Companion
  TLS protocol, `BridgeForwarder`, and UI in this repository, and verify the four synced Android
  bridge Kotlin templates (`MyGoBridgeClient.kt`, `MyGoCertAllowlist.kt`,
  `MyGoIdentityProvider.kt`, `MyGoNetworkSnapshot.kt`) with `./tools/check-androidbridge.ps1`.

Use an external `go.work` only for local joint development; never edit the Go module cache or
commit a `replace` directive. Test upgrades with `GOWORK=off`, verify `Replace` is `<nil>`, run full
[Verification](#verification), and preserve MIT license notices in `THIRD_PARTY_NOTICES.md`.

## Upstream versions

Keep `MyGo`, `MyGo-UI`, `MyGo-Helper`, `MyGo-Network`, and the embedded **EasyTier** stable release
current:

1. Run `go run ./tools/fetchdeps -check-upstream`. When a newer stable EasyTier release is
   available, update the `easytier-ffi` revision in `core/androfuse-core/Cargo.toml`, the engine
   label in `core/androfuse-core/src/mesh.rs`, `easyTierTag` / `easyTierRev` in
   `tools/fetchdeps/main.go`, and user-facing engine version strings (`internal/gui/settings.go`,
   `locales/*.json` + `go tool mygo generate`, `THIRD_PARTY_NOTICES.md`, `doc/*/README.md`).
2. When the EasyTier revision moves, review `core/deny.toml` by clearing `[advisories].ignore`,
   re-running `cargo deny --manifest-path core/Cargo.toml check licenses bans sources advisories`,
   and re-adding only upstream transitive advisories that still apply with explicit reasons.
3. Re-run `cargo test --manifest-path core/Cargo.toml --workspace` and `go test ./internal/mesh`
   against the rebuilt core library before committing.
4. Note that `scrcpy-server` (`v5.0.1`) is SHA-256-pinned across `tools/fetchdeps`,
   `tools/builddex` (`server/appdisplay` source extension), `internal/scrcpy`, and `Daemon.java`;
   advance it only with a full wire-protocol and live-device verification pass.

## Behavior contract

Do not change these invariants without the user explicitly deciding to:

- **Three modes are never artificially mutually exclusive (`INV-01`).** Samsung DeX, Android Phone
  Mirroring, and Independent App Windows coexist when device hardware/encoders allow; incompatible
  combinations trigger capability detection, clear user notice, and safe fallback.
- **Single-device arbitration and lease cleanup (`INV-02`, `INV-03`).** One physical phone's USB,
  encrypted Wi-Fi ADB, and Companion transports merge under one hardware identity; every virtual
  display, DeX loopback, and port forward is recorded in `leases.json` and cleaned up on close,
  disconnect, or startup recovery.
- **Native GPU video path (`INV-04`).** Video decoding uses Windows native Media Foundation / DXVA
  directly into `ui.Bitmap.UpdateYUV` (D3D11) without JS/webview frame forwarding or per-frame
  allocations.
- **Honest telemetry (`INV-05`).** Target resolution/FPS settings are never presented as guarantees;
  always show actual negotiated resolution and measured FPS.
- **Real DeX vs fallback (`INV-06`).** Never misrepresent a plain AOSP virtual display as full
  Samsung DeX; validate DeX multi-window, taskbar, Recents, and pointer behavior and label the
  active backend.
- **Secure defaults (`INV-07`, `INV-08`, `INV-09`).** Encrypted TLS wireless ADB pairing is
  preferred; plaintext `adb tcpip` is disabled by default and requires explicit confirmation;
  automatic Wireless debugging shutdown runs only when **Enhance Wi-Fi security** is enabled, the
  Companion has an independent route, and wireless work is idle (and never turns debugging on);
  remote access / EasyTier networks and MCP control are off by default; credentials are sealed
  locally with DPAPI / Android Keystore and secrets and device identifiers are scrubbed in logs;
  never require Root or bypass Android security/`FLAG_SECURE`.
- **Native ARM64 parity (`INV-10`).** Windows 11 `x64` and native `ARM64` are equal first-release
  targets; never claim ARM64 support via x64 emulation.
- **Zero APK dependency for base modes & per-window focus isolation (`INV-11`, `INV-12`).** Base
  USB and encrypted Wi-Fi ADB mirroring, Native DeX, and awake/unlocked app windows work without
  installing the Companion APK; keyboard and pointer input route strictly to the active window's
  display with `Ctrl+Alt+Esc` focus release.
- **No fake implementations (`INV-13`).** Never claim an unverified feature, device, or
  architecture as supported, and never copy proprietary code or assets from commercial apps.

## Verification

For daily edits, reuse caches and start with a changed package, e.g. `go test -p 1 ./internal/lease`.
Use `-count=1` for a deliberate fresh run. Keep Rust builds on CI for this workflow. The dev/test
profiles retain workspace line tables and omit dependency symbols. Avoid routine cache purges.
Clean up only owned staging files on errors and check idle loops for unchanged writes.
The full CI and release checks below still apply.

```bash
gofmt -l cmd internal tools
go vet ./...
CGO_ENABLED=0 go test ./...
go tool mygo vet .
go tool mygo i18n check
go run ./tools/checkdocs
./tools/check-androidbridge.ps1 -NetworkRoot (go list -m -f '{{.Dir}}' github.com/YuanZhe-99/MyGo-Network)
python3 -B -m unittest discover -s .github/scripts -p 'test_*.py'
cargo fmt --manifest-path core/Cargo.toml --all --check
cargo clippy --manifest-path core/Cargo.toml --workspace --all-targets -- -D warnings
cargo test --manifest-path core/Cargo.toml --workspace
cargo deny --manifest-path core/Cargo.toml check licenses bans sources advisories
go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --no-banner --redact -v .
```

- Set `GOWORK=off` when running standalone verification if a parent directory has a `go.work` file.
- Run `go run ./tools/checkpe -dir <bin-dir> -arch arm64|amd64` whenever packaging Windows binaries.
- Run the `ui.NewTester` render checks (`internal/gui`) across `en`, `zh-Hans`, `zh-Hant`, and `ja`,
  light and dark themes, and desktop/mobile viewports whenever UI changes.
- **Never claim "verified" without an actual run;** record verified hardware, OS, and architecture
  evidence objectively in `doc/en-us/platform-notes.md`.

## Release, versioning, and git policy

### Version bumps and release sequence

The single product version lives in `internal/version/version.go` (`Version`); `mygo.json` must
match (enforced by `internal/version/version_test.go`). Documentation-only changes do not bump
versions or create tags. Do not bump versions or create tags until the user confirms. Once
confirmed:

1. Set the version in `internal/version/version.go` and `mygo.json` (plus
   `core/androfuse-core/Cargo.toml` and `android.versionCode` when applicable).
2. Re-check `git fetch` (`origin` and `github`) and upstream pins, and re-run full
   [Verification](#verification).
3. Commit, including the new `doc/en-us/version-history.md` entry and its `doc/zh-cn/` mirror.
4. Push the commit to `main` first (`origin` and `github`), wait for the full `main` CI workflow to
   pass on that exact commit (`release.yml` preflight enforces `main` CI certification), and only
   then create and push the annotated git tag `vX.Y.Z` to configured remotes.

### Agent co-author attribution

An agent that made a real, material contribution to a commit may add its own accurate
`Co-authored-by:` trailer using its documented identity; never copy trailers automatically or list
non-contributing models.

### Remotes, secrets, and licensing

- `origin` → `<local_gitea_address>` (private Gitea)
- `github` → `https://github.com/YuanZhe-99/AndroFuse.git`

**Masking rule:** keep `origin` written literally as `<local_gitea_address>` in every committed file
and message. Never write the underlying host, Tailscale domain, port, or machine-specific absolute
paths anywhere in the repository.

**Never commit:** secrets, signing keys or certificates, `.dev/`, `build/`, `.mygo/`, `core/target/`,
built binaries under `resources/<goos>-<goarch>/`, or machine-specific state.

**Licensing:** AndroFuse is licensed under `GPL-3.0-only` (`LICENSE`). Keep third-party notices in
`THIRD_PARTY_NOTICES.md` and `doc/en-us/third-party.md`. Never copy proprietary code or assets from
commercial apps. Keep commercial comparison identifiers only in the root `README.md` acknowledgments
and raw observations outside the repository. Preserve all required license and copyright notices.
