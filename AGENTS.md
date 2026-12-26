# Agent rules

The package map is in [docs/architecture.md](docs/architecture.md). The tasks
are in [.github/contributing.md](.github/contributing.md).

- Run `mise run check` before you report a change done.
- Do not edit `.env.example`. Change the setting in code, explain it in
  `internal/envfile/envfile.go`, and run `mise run env:example`.
- Import whatsmeow only in `whatsapp` and disgo only in `discord`. Other
  packages use the types in `messaging`. The linter enforces this.
- Run SQL only in the `store.go` of a feature. The linter enforces this too,
  except in the older files that `.golangci.toml` lists. Never add one to that
  list.
- Do not edit a `*.sql.go` file. Change the `.sql` file it comes from, and run
  `mise run sql`.
- Tests do not connect to a messaging service. Use `internal/bot/fake`. Only
  `mise run test:discord` does, in a server made for tests.
- Keep `docs/` in step with the behavior it describes, in the same change.
- Format Markdown the way `.github/contributing.md` says.
