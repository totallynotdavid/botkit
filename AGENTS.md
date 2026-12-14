# Agent rules

The package map is in [docs/architecture.md](docs/architecture.md). The tasks
are in [.github/contributing.md](.github/contributing.md).

- Run `mise run check` before you report a change done.
- Do not edit `.env.example`. Change the setting in code, explain it in
  `internal/envfile/envfile.go`, and run `mise run env:example`.
- Import whatsmeow only in `internal/whatsapp` and disgo only in
  `internal/discord`. Other packages use the types in `internal/bot`. The linter
  enforces this.
- Tests do not connect to a messaging service. Use `internal/bot/fake`. Only
  `mise run test:discord` does, in a server made for tests.
- Keep `docs/` in step with the behavior it describes, in the same change.
- Format Markdown the way `.github/contributing.md` says.
