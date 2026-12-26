# Agent rules

The package map is in [docs/architecture.md](docs/architecture.md). The tasks
are in [.github/contributing.md](.github/contributing.md).

- Run `mise run check` before you report a change done.
- Do not edit `.env.example`. Change the setting in code, explain it in
  `internal/envfile/envfile.go`, and run `mise run env:example`.
- Import whatsmeow only in `whatsapp` and disgo only in `discord`. Other
  packages use the types in `messaging`. The linter enforces this.
- Write the SQL of a feature in its `.sql` files, and call the queries from its
  store. The linter refuses SQL in Go code there.
- Do not edit a `*.sql.go` file. Change the `.sql` file it comes from, and run
  `mise run sql`.
- Tests do not connect to a messaging service. Use `internal/bot/fake`. Only
  `mise run test:discord` does, in a server made for tests.
- Keep `docs/` in step with the behavior it describes, in the same change.
- Format Markdown the way `.github/contributing.md` says.
