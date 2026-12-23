---
name: mygo-maintenance
description: Maintain Go applications using github.com/egoist/mygo, including UI changes, crash fixes, and dependency upgrades. Apply MyGo-specific lifetime, identity, threading, and testing practices.
---

# MyGo app maintenance

Check the app's pinned MyGo version and existing conventions before changing APIs. Locate its source with `go list -m -f '{{.Dir}}' github.com/egoist/mygo`; read `ui/doc.go` and relevant implementation comments. Read `docs/ui/migration.md` only for major-version upgrades, including minor-version bumps while on `0.x` (for example, `0.2.x` to `0.3.x`, or `1.x` to `2.x`). Confirm API availability against the pinned source.

The native UI rules below apply where the app uses package `ui`; preserve a web app's frontend and typed Go/TypeScript bindings.

## Retained views and ownership

- The pinned MyGo 1.0 API mounts a `func()` view once. Use window-local `ui.NewSignal`, `ui.NewMemo`, `ui.Show`, `ui.DynamicOn`, `ui.Dynamic` and keyed `ui.For` for changing values. Style with attributes from `github.com/egoist/mygo/style`.
- Give controls stable `.Key(...)` identities before children. Bind widgets to signals and use `OnClick`, `OnChange` and `OnSubmit`. Keep persistent state independent of mounted elements. Release listeners and timers with `ui.OnCleanup`.
- `ui.Watch` applies its initial value. Guard changes that publish back to the same model. Read signals in reactive bindings, or use `Peek` for explicit one-time snapshots.
- Keep I/O and decoding off the UI thread. Capture `ui.Current()` before launching work and deliver updates through `Context.Post` or `Window.Update`. Discard callbacks belonging to replaced sessions. Keep the video bitmap on the native render path and repaint its image after updates.

## Verification

- Use `ui.NewTester` to exercise extra frames, typing, focus, shortcuts and unmounting. Check `Untracked()` and `StaticEffects()`. Run `go tool mygo vet .`, `go tool mygo i18n check` and `CGO_ENABLED=0 go test ./...`. Use race tests where supported.
- For upgrades check the pinned migration guide and run the migration preview before any mechanical changes. Review generated changes and verify behavior against the new module source and native renders.
