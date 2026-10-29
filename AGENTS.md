# AGENTS.md — conjur-cli-go

Guidance for AI coding agents working in this repository.

## What this is

The `conjur` command-line tool for CyberArk Conjur / Idira™ Secrets Manager
(SaaS, Self-Hosted and OSS). It's built on [cobra](https://github.com/spf13/cobra)
and uses the Go SDK [`conjur-api-go`](https://github.com/cyberark/conjur-api-go)
for all server calls.

- Module path: `github.com/cyberark/conjur-cli-go`
- Default branch: `master`.
- Entry point: `cmd/conjur/main.go` → `cmd.Execute()` in `pkg/cmd/root.go`.
- Tests sit next to the source as `*_test.go`, in the same package (white-box).
  Integration tests are separate, in `cmd/integration*` (build tag `integration`).

## Repository layout

```
cmd/
  conjur/                  main package (binary entry point)
  integration/             Integration tests against Conjur OSS in Docker (build tag `integration`)
  integration_cloud/       Integration tests against a SaaS tenant (build tag `integration`; not run in CI, the Jenkinsfile stage is commented out)
pkg/
  cmd/                     package cmd: every cobra command, one file per command group
    style/                 fang/lipgloss theme and Execute wrapper
  clients/                 Building the conjurapi client, login flows (authn, OIDC, cloud/Identity), --debug wiring
    qr/                    QR rendering for MFA
    test/identity_mock/    Identity mock server for tests
  output/                  --output rendering layer (json, yaml, plain, table, interactive, custom-columns, go-template)
  pagination/              Concurrent auto-pagination for list commands
  prompts/                 Interactive prompts (huh)
  utils/                   HTTP dump transport with redaction (--debug), TLS/cert helpers, JSON helpers
  version/                 Version/Tag set via ldflags, telemetry version
test/wiremock/             WireMock mappings used by unit tests (bin/test_unit)
vhs/                       VHS terminal recordings: tapes/ + golden/ outputs (TTY regression tests)
ci/                        Docker Compose test environments (OSS, Keycloak, Okta, LDAP, JWT, Identity)
dev/                       Local dev environment (start/stop/exec)
bin/                       Build, unit-test, release and publish scripts
Jenkinsfile                CI pipeline
.goreleaser.yml, nfpm.yaml Release packaging
CHANGELOG.md               Keep a Changelog format — update on every user-visible change
NOTICES.txt                Third-party licenses — regenerate when dependencies change (see CONTRIBUTING.md)
```

## Architecture

### Commands (`pkg/cmd`)

- `rootCmd` is built by `newRootCommand()` in `root.go`. Each command file
  registers itself in `init()` with `rootCmd.AddCommand(...)`.
- New command groups use a constructor that takes a client factory, so tests
  can inject a fake: a narrow `widgetClient` interface, a
  `type widgetClientFactoryFunc func(*cobra.Command) (widgetClient, error)`,
  a default factory wrapping `clients.AuthenticatedConjurV2ClientForCommand`,
  `newWidgetCmd(clientFactory)`, and `rootCmd.AddCommand(newWidgetCmd(widgetClientFactory))`
  in `init()`. See `variable.go` (`newVariableCmd`), `policy.go`
  (`newPolicyCommand`) and `authn_ldap.go`. Some files still keep a
  package-level parent command var (e.g. `issuerCmd`). Match the file you're
  editing; use the factory style for new groups.
- Keep the client interface narrow: list only the SDK methods the command
  calls. v1 calls go through `clients.ConjurClient` (`pkg/clients/clients.go`).
  v2 calls go through `clients.AuthenticatedConjurV2ClientForCommand`.
- **Never define `PersistentPreRunE` on a subcommand.** The root's
  `PersistentPreRunE` resolves `--output`, and cobra doesn't chain them. Use
  `PreRunE` instead.
- Get the client inside `RunE`, after validating args and flags, so bad input
  fails before a login prompt.
- Positional args and required flags: `requirePositionalArgs`,
  `requireFlags`, `requireFlagsAfterPrompt`, `promptForMissingRequiredFlags`
  (`required.go`). These prompt for missing values only with `--interactive`
  (or `--output interactive`) and a TTY (`interactivePromptingEnabled`); on a
  TTY without it they fail. Only the `swa` commands prompt on a TTY alone.
  Unknown subcommands are rejected by `rejectUnknownSubcommands`.
- New commands take a single required identifier as a positional argument, not
  `--id`/`-i` (ADR 0004). `variable get -i` and `issuer get --id` predate this
  and stay.
- Every command needs `Use`, `Short` and a `Long` with an `Examples:` list in the
  existing format (`- conjur widget get <id>`). Other interface decisions are in
  `design/design-decisions.md`.

### Clients (`pkg/clients`)

- `LoadAndValidateConjurConfig(timeout)` loads `.conjurrc` and `CONJUR_*` env
  vars. `LoadConfigOrDefault()` is for decisions made while commands are built.
- `AuthenticatedConjurClientForCommand` tries environment credentials first,
  then logs in according to `AuthnType` (`authn`/`ldap`, `oidc`, `cloud`,
  `jwt`). It applies `--timeout` and `--debug`. All clients send
  `clients.TelemetryData`.
- `--debug` wraps the HTTP transport with `utils.NewDumpTransport`. If a new
  endpoint carries secrets in its request or response body, add a redaction
  rule in `pkg/utils/http_dump_transport.go`, ordered from most to least
  specific. Look at the `/secrets/static` and `/api/swa/` rules.

### Output (`pkg/output`)

- The global `--output` flag (and shorthands such as `--json`, `--table`) is
  resolved once in the root and stored on the command context.
- Render through `pkg/output`; don't write `fmt.Println` JSON yourself:
  - `output.Describe(cmd, v)` — single object (new commands).
  - `output.DescribeOrJSON` / `DescribeOrOrderedJSON` — existing commands
    whose default output must stay byte-for-byte as before.
  - `output.Emit`, `PlainList`, `PlainListOrJSON`, `PlainJSON` — lists and
    legacy shapes.
- **Default output is a compatibility contract.** When no `--output` is given,
  existing commands must print exactly what they printed before; scripts rely
  on it.
- Never render a response type that holds a secret value. Copy it into a type
  without that field first (see `secretMetadata` in `secret.go`). Output is
  built by reflection, so every field shows up in every format.

### Capability gating

- Commands and flags that the backend may not support are hidden or not
  registered based on `capabilityAvailable(config, contract.Capability...)`
  (`capability.go`). It never contacts the server: it uses `config.IsSaaS()`
  and the server version cached in `.conjurrc`.
- Patterns in use:
  - Don't register the command at all when unsupported (`swa.go` `init()`).
  - Register it, but fail early in `PreRunE` with a helpful message.
  - Ignore the flag when unsupported (`--dry-run`, `policy.go`).
- New capabilities, their version ranges and route mappings belong in
  `conjur-api-go` (`conjurapi/contract`), not here. If the SDK doesn't yet have
  the capability or endpoint, it has to land there first (see "Rules" below).
- If the ticket doesn't say which platforms and versions support the feature,
  ask. Don't guess.
- Environments (SaaS, Self-Hosted, OSS): use `config.IsSaaS()` /
  `IsSelfHosted()` / `IsConjurOSS()`, or the capability check for anything
  version-dependent. `conjur init` (`init*.go`) writes the profile.

## Go style

Match the surrounding code.

```shell
gofmt -w <files you touched>     # only touched files; don't reformat unrelated code
go vet ./... && go build ./...
GOOS=windows go build ./... && GOOS=windows go vet ./...   # GoReleaser builds Windows binaries
```

- Some files on `master` aren't gofmt-clean; don't reformat files you aren't
  otherwise changing. Use `any` instead of `interface{}` in new code.
- Give every exported identifier a doc comment that starts with its name;
  comments explain *why*. In new files order code: consts, vars, types,
  exported funcs, then unexported helpers.
- Start new error messages lowercase. Don't change existing ones; tests match
  on them.
- Wrap errors with `%w` so callers can use `errors.As`/`errors.Is`. Check for
  `*contract.FeatureNotSupportedError` when a backend may be too old.
- Only validate what would make a request unsendable; leave policy to the server.

## Testing

- Use testify: `require` for setup, `assert` for checks. Test names are
  `TestType_Method` or `TestCommand_Scenario`; use `t.Run` subtests,
  table-driven cases, `t.Helper()` and `t.Cleanup` to restore package vars.
- Command tests run the real cobra tree against a fake client:
  - New style: a `mock<Group>Client` struct with func fields, where calling an
    unset one fails the test, injected through the command constructor. See
    `runSecretCmd` and `mockSecretClient` in `secret_test.go`.
  - Helpers in `utils_test.go`: `executeCommandForTest`,
    `executeCommandForTestWithPromptResponses`, `mockStdio`, `withStdin`, ...
  - Vars such as `secretConfig`, `promptingAvailable` and `askForValue` can be
    overridden in tests.
- Assert on stdout, stderr and the error. For secrets, assert the value never
  appears in any output (see `secretValueSentinel`).
- Every new command needs unit tests for the happy path, validation errors
  (missing or invalid args and flags, conflicting flags), server errors passed
  through, and output formats (default and at least `--output json`). Add
  integration tests where an OSS server can exercise the command.
- `*_dev.go` files and some tests need `-tags=dev`.
- When TTY output changes (prompts, interactive view, help text), update the
  matching `vhs/tapes/*.tape` and `vhs/golden/*.txt`.

```shell
go test -tags=dev -count=1 ./...   # unit tests (also: make test); ./bin/test_unit as in CI
make build                         # -> ./dev/tmp/conjur
make integration                   # needs a configured Conjur server; or ci/test_integration
./ci/test_vhs                      # compare VHS recordings against vhs/golden
./dev/start; ./dev/exec; ./dev/stop
```

Integration tests (`//go:build integration`) run the installed `conjur` binary
through `newConjurTestCLI(t)` and read connection details from `CONJUR_*` env vars.

## Rules

- **CHANGELOG**: never add to `[Unreleased]`. Add to the newest unreleased
  version section (update its date) or create a new version. Put the Jira key
  at the end of the entry, e.g. `... CNJR-12345`. The Jenkins stage
  "Validate changelog and set version" derives the build version from it.
- **Backwards compatibility**: this is a published CLI used in scripts. Don't
  rename or remove commands or flags, change default output, or change exit
  behaviour without a CHANGELOG `Changed`/`Removed`/`Deprecated` entry.
  Deprecate first (see `design/design-decisions.md`).
- **`conjur-api-go` dependency**: `go.mod` must keep
  `replace github.com/cyberark/conjur-api-go => github.com/cyberark/conjur-api-go latest`
  (the "DO NOT REMOVE" line). Use a local-path replace only for local
  development, and never commit it. See CONTRIBUTING.md, "Working with
  Unreleased Changes in `conjur-api-go`".
- **Dependencies**: keep `go.mod` at the Go version used by `Dockerfile.test`
  and CI. The other `replace` directives pin CVE-flagged transitive modules;
  don't remove them. Regenerate `NOTICES.txt` when dependencies change.
- **Secrets hygiene**: no credentials or secret values in output, logs,
  `--debug` dumps, errors, test fixtures or shell-history-prone flags. Prefer
  `--file`/stdin or prompts for secret input (`prompts.AskForSecretValue`).
- **Scripts**: `conjurctl` is OSS-only; use `evoke` on the Enterprise appliance.
- Branch names and commit subjects usually carry the Jira key
  (`CNJR-12345 short description`).

## Further reading

`README.md`, `CONTRIBUTING.md` (unreleased `conjur-api-go`, releases, NOTICES),
`dev/README.md`, `design/design-decisions.md`, and `conjur-api-go`'s `AGENTS.md`
(SDK internals, capability matrix, v2 endpoint templates).
