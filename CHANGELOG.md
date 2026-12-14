# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/en/1.0.0/)
and this project adheres to [Semantic Versioning](http://semver.org/spec/v2.0.0.html).

## [9.4.0] - 2026-12-14

### Added
- Add `conjur group` commands to manage groups: `create`, `get`, `list`, `update`, `delete`,
  `members list|add|remove` and `annotation delete`. Members are given as `<kind>:<id>`, e.g.
  `host:data/apps/myapp`. On Self-Hosted older than 1.29.0 the commands are hidden and fail with
  "not supported on Self-Hosted older than 1.29.0". CNJR-15229
- Add `conjur branch` commands to manage branches: `create`, `get`, `list`, `update` and `delete`.
  `delete` removes everything in the branch and asks for confirmation unless `--force` is given.
  On Self-Hosted older than 1.29.0 the commands are hidden and fail with "not supported on
  Self-Hosted older than 1.29.0". CNJR-15243
- Add `conjur authenticator create`, `get`, `list`, `update` and `delete` (authenticators v2 API).
  `delete` asks for confirmation unless `--force` is given.
  `enable` and `disable` now use the v2 API on Conjur Cloud and v1 on Self-Hosted. On Self-Hosted older
  than 1.29.0 the new commands are hidden and fail with "not supported on Self-Hosted older than 1.29.0".
  CNJR-15227
- Add `conjur annotation set`, `get`, `list` and `delete` (beta) to manage the annotations on branches, groups
  and workloads. Group annotations work on Self-Hosted 1.29.0 and later; branch and workload annotations only
  on Idira Secrets Manager, SaaS. A kind the platform doesn't support fails with a platform error before
  logging in, and the command is hidden on Self-Hosted older than 1.29.0. CNJR-15237
- Add `conjur permission grant`, `revoke` and `list` (beta) to manage the permissions on branches, groups,
  safes and workloads. Permissions are available only on Idira Secrets Manager, SaaS: on Self-Hosted the
  command is hidden and fails with a platform error before logging in. CNJR-15239
- Add `conjur safe` commands (beta) to create, get, list, update and delete safes and manage the permissions
  on them. Safes are available only on Idira Secrets Manager, SaaS: on Self-Hosted the command is hidden and
  fails with a platform error before logging in. CNJR-15233
- Add `conjur workload` commands (`create`, `get`, `list`, `update`, `delete`, and
  `authn-descriptor add`/`remove`/`list`) to manage workloads on Idira Secrets Manager, SaaS,
  without writing policy. Workloads are addressed by their fully-qualified `<branch>/<name>` ID.
  As in the published API, `create` takes a type, subtype and annotations, `update` takes
  annotations, and authn descriptors are added, listed and removed with `authn-descriptor`.
  `delete` asks for confirmation unless `--force` is given. On Self-Hosted the commands are
  hidden and fail with "not supported on Self-Hosted". CNJR-15235
- `conjur variable get --file <path>` (`-f -` for stdin) reads the variable IDs from a file, one
  per line, instead of `--id`. CNJR-16443
- `conjur variable get --status` (SaaS only) prints every variable with its status, value and
  description instead of failing on the first one that can't be retrieved, as a table or with
  `--output json|yaml|custom-columns|go-template`. It exits with 2 if some of the variables
  couldn't be retrieved and with 1 if none could; with the script formats only the result is
  printed. More than 250 IDs are split into several requests. Variables outside the `data` branch
  or under `data/dynamic`, which the V2 batch API doesn't take, aren't read: they are listed as not
  retrieved, so the others are still reported. CNJR-16443
- `conjur variable create <variable-id>`, `conjur variable show <variable-id>` and
  `conjur variable permissions list <variable-id>` (SaaS only, V2 static secrets API) create a
  variable with its MIME type, annotations and permissions, show that metadata, and list who
  holds a permission on it. They never print the value. CNJR-16443

### Changed
- `--output yaml` now uses the same key names and omissions as `--output json` (the `json` struct tags)
  for every command, e.g. `issuer`, `hostfactory hosts create` and `authn-ldap ... show`. Scripts that
  read those YAML keys may see different names. CNJR-15235
- `conjur variable get` reads through the V2 batch secrets API on SaaS, with the same output and
  errors as before. `--version` and variables outside the `data` branch or under `data/dynamic`
  still use the v1 API, as does Self-Hosted. CNJR-16443
- `conjur variable set` writes through the V2 static secrets API on SaaS, with the same output and
  errors as before: it reads the variable and replaces it with the new value, keeping its
  annotations and MIME type. An empty value, a value that isn't valid UTF-8, and variables outside
  the `data` branch or under `data/dynamic` still use the v1 API, as does Self-Hosted. CNJR-16443
- The interactive identity prompt of `conjur login` (authn and   LDAP) now
  rejects host identifiers (`host/<path>`). Passing a host with `--id` is unchanged. CNJR-15380
- Bump Go to 1.27.5 to pick up fixes for standard library vulnerabilities (GO-2026-7037, 7038, 7039, 7049, 7051, 7052). CNJR-15380


### Fixed
- Describe output lists an embedded struct's fields as the object's own (no `Authenticator Base:` heading),
  shows nested maps as dotted keys (`identity.token_app_property=...`) instead of Go's `map[...]`, and
  shows an empty string as `-`. CNJR-15227
- On the V2 path, `conjur variable get` accepts an ID with one leading `/` (`/data/app/db`) and the
  same variable written two ways (`data/app/db` and `conjur:variable:data/app/db`), printed once.
  v1 answered these with 404 and 400. CNJR-16443

### Security
- `--debug` now redacts variable values: the request body of `conjur variable set` and
  `conjur variable create`, and the response bodies of `conjur variable get` and
  `conjur variable show`, on the v1, V2 batch and V2 static secrets APIs. CNJR-16443

## [9.3.2] - 2026-10-29

### Security
- Upgraded Go to 1.27.3.
- Upgraded `github.com/go-jose/go-jose/v4` to v4.1.6 to address an inefficient algorithmic complexity vulnerability. CNJR-15715

### Added
- Add `conjur swa` commands to manage Secure Workload Access. CNJR-15190

### Changed
- Commands and flags that the backend doesn't support (`authn-ldap`, `pubkeys`, `policy fetch`, `--dry-run`, `swa`) are now hidden based on API capabilities and the cached server version, rather than on SaaS vs. self-hosted alone. CNJR-15451

## [9.3.1] - 2026-09-14

### Added
- Add a global `--output` flag (`json`, `yaml`, `plain`, `custom-columns=...`, `go-template=...`) supported
  across the CLI. When no `--output` is given output format is preserved with older versions.
- `list` now auto-paginates: requests for more resources than the server's per-request limit are
  fetched transparently in multiple, concurrently-issued requests (up to 3 in flight), reassembled in
  original order. `--limit -1` fetches all matching resources regardless of count.
- Add the `CONJUR_LIST_PAGE_SIZE` environment variable to override the per-request page size (1000 by
  default) that `list` uses when auto-paginating. Server operators who have configured
  `api_resource_list_limit_max` to a different value can set this to match.

### Changed
- `authn-ldap groups list` / `authn-ldap users list` with `--output json` now print a bare JSON array
  instead of `{"keys": [...]}`.
- `list --limit 0` now explicitly returns no resources without contacting the server, instead of behaving
  identically to omitting `--limit`.

### Security
- Bump Go to 1.27.1
- Bump `golang.org/x/text` to v0.39.0 to resolve CVE-2026-56852

## [9.3.0] - 2026-08-15

### Added
- Add `conjur authn-ldap` commands to manage LDAP group and user role mappings (create, show, list, delete). CNJR-14197

## [9.2.4] - 2026-08-15

### Fixed
- Properly handle host login with Secrets-Manager SaaS using credentials in environment variables. CNJR-14365

## [9.2.3] - 2026-06-18

### Changed
- Update dependencies to the latest versions. CNJR-14094

## [9.2.2] - 2026-06-17

### Changed
- Update dependencies to the latest versions. CNJR-14094

## [9.2.1] - 2026-05-26

### Fixed
- Normalize PodFQDN URL from Identity start authentication response to always include https:// scheme. CNJR-14037

## [9.2.0] - 2026-05-22

### Changed
- Rebranding in the UI. CNJR-13739

## [9.1.4] - 2026-04-20

### Changed
- Improved error message for OIDC token validation failures. CNJR-12880

### Security
- Remove grpc and containerd dependencies to address CVE-2026-33186, CVE-2024-21626, CVE-2024-25621. CNJR-13643

## [9.1.3] - 2026-03-10

### Fixed
- Fix tenant discovery 404s by calling the platform-discovery endpoint for identity URL (CNJR-13092)

## [9.1.2] - 2026-01-21

### Fixed
- Fix the Secrets Manager SaaS host login flow (CNJR-12607)

## [9.1.1] - 2026-01-12

### Security
- Update Golang to 1.25.5 to address CVE-2025-61729

## [9.1.0] - 2025-11-13

### Added
- Added ability to support localhost as redirect URI in oidc authenticators.
  CNJR-11471
- Update Go to 1.25 (CONJSE-2067)

### Security
- Update UBI base image to latest to resolve CVE-2025-6965 (CNJR-11779)

## [9.0.0] - 2025-09-04

### Added
- Add support for CyberArk Secrets Manager SaaS
  CNJR-9039, CNJR-9043, CNJR-9349, CNJR-9046, CNJR-9040, CNJR-9344
- Integration with identity for CyberArk Secrets Manager SaaS authentication
  CNJR-9044
- Added copyright disclaimer to version command
  CNJR-9042

### Changed
- Use huh library instead of survey for user input prompts
  CNJR-10253

### Fixed
- Prepare identity implementation for responses missing vital user facing information
  by providing default values when missing information from the server
  CNJR-11332
- Enable identity security question flow with multiple questions answered at once
  CNJR-11333
- Add timeout to identity MFA multiple security questions prompt
  CNJR-11387

## [8.1.3] - 2025-09-12

### Added
- Add `-f/--file` flag to `variable set` command to read secret values from files. (CNJR-6876)

### Changed
- Update documentation to align with Conjur Enterprise name change to Secrets Manager. (CNJR-10975)
- Update Go dependencies to reflect conjur-api-go v0.13.2
- Improve error handling for missing .netrc file. ([cyberark/summon-conjur#83](https://github.com/cyberark/summon-conjur/issues/83), CNJR-10190)
- Remove `-go` suffix from CLI binaries. (CNJR-3725)

### Security
- Change base image to `ubi9/ubi-minimal:9.6` (CNJR-10624)

## [8.1.2] - 2025-04-09

### Added
- New `issuer create` command used for adding a dynamic secrets issuer to Conjur CNJR-9167
- New `issuer list` command used for listing dynamic secrets issuers from Conjur CNJR-9170
- New `issuer get` command used for retrieving a dynamic secrets issuer from Conjur CNJR-9169
- New `issuer delete` command used for deleting a dynamic secrets issuer in Conjur CNJR-9168
- New `issuer update` command used for updating a dynamic secrets issuer in Conjur CNJR-9171

### Changed
- Updated Go to 1.24 (CNJR-8641)

## [8.1.1] - 2025-04-01

### Changed
- Updated Go dependencies

## [8.1.0] - 2025-03-24

### Added
- New `--count` option for the `conjur list` command to allow getting only the amount
  or resources after applying filters without actually listing the resources.
  CNJR-8654

### Changed
- Use go 1.23 and 1.24

### Fixed
- Fix URL for rotating API keys when using authn-ldap
  (CNJR-9014, [cyberark/conjur-cli-go#153](https://github.com/cyberark/conjur-cli-go/issues/153))

## [8.0.19] - 2025-02-03

### Fixed
- Fix false positive on version check
  (CNJR-7876, [cyberark/conjur-cli-go#152](https://github.com/cyberark/conjur-cli-go/issues/152))

## [8.0.18] - 2025-01-10

### Security
- Update multiple dependencies to latest versions

## [8.0.17] - 2024-12-27

### Added
- Add user-friendly error message on timeout and add HTTP timeout flag.
  CNJR-7343 [#150](https://github.com/cyberark/conjur-cli-go/issues/150)

### Fixed
- `role memberships` command now returns all memberships, including inherited memberships (CNJR-5213)
- Checks Conjur server version before using policy dry-run and fetch
  (CNJR-7207, [#149](https://github.com/cyberark/conjur-cli-go/issues/149))

### Security
- Run the CLI as a non-root user in the Docker image (CNJR-6439)
- Use Sha256 certificate fingerprint when confirming server's authenticity (CNJR-6438)
- Change base image to `ubi9/ubi-minimal:9.5` (CNJR-7189)

## [8.0.16] - 2024-07-25

### Added
- Support for `-jwt-file` and `-jwt-host-id` init params for use with JWT authentication (CNJR-4966)
- Publish `latest` tag for Docker image (CNJR-5310)
- Add `--dry-run` support for the policy operations (CNJR-4593)
- Add `fetch` subcommand for policy commands to retrieve policy from Conjur (CNJR-5673)
- Return requested variable duplicate instead of displaying 500 error (CNJR-5006)
- Fixed a json when using batch retrieval of secrets (CNJR-6362)

### Fixed
- Fixed bug causing JSON output to be HTML escaped (CNJR-4574)

### Security
- Updated to Go 1.22 and use Microsoft's Golang image for FIPS compliance (CNJR-4923)

## [8.0.15] - 2024-03-19

### Fixed
- Restored `tar` binary to container to allow for `kubectl cp` (CNJR-3913)

## [8.0.14] - 2024-03-14

### Changed
- Change base image to `ubi9/ubi-minimal:latest` (CNJR-3913)

## [8.0.13] - 2024-03-14

### Added
- OIDC redirect URI supports IPv6 addresses (CNJR-3851)

### Fixed
- FIPS-compliant binaries work on RHEL 7/8 (CNJR-3544)
- FIPS-compliant binaries report correct version when passed `--version` flag
  (CNJR-3547)
- RPM and DEB packages contain correct version in installed package names
  (CNJR-3547)

### Security
- Upgrade golang.org/x/net to v0.17.0, golang.org/x/crypto to v0.14.0,
  golang.org/x/sys to v0.13.0, golang.org/x/text to v0.13.0, and
  golang.org/x/term to v0.13.0 (CNJR-3913)

## [8.0.12] - 2023-10-17

### Fixed
- Update busybox container image to 1.36.1
  [cyberark/conjur-cli-go#147](https://github.com/cyberark/conjur-cli-go/pull/147)

## [8.0.11] - 2023-08-25

### Fixed
- Handle trailing slash on appliance URL
  [cyberark/conjur-cli-go#142](https://github.com/cyberark/conjur-cli-go/pull/142)
- Allow API key rotation for logged-in host
  [cyberark/conjur-cli-go#143](https://github.com/cyberark/conjur-cli-go/pull/143)
- Make `amd64` binary FIPS compliant on FIPS-enabled systems
  [cyberark/conjur-cli-go#145](https://github.com/cyberark/conjur-cli-go/pull/145)

## [8.0.10] - 2023-06-29

### Security
- Upgrade golang.org/x/net to v0.10.0
  [cyberark/conjur-cli-go#139](https://github.com/cyberark/conjur-cli-go/pull/139)
- Upgrade golang.org/x/net to v0.10.0, golang.org/x/crypto to v0.9.0,
  golang.org/x/sys to v0.8.0, golang.org/x/text to v0.9.0, and Go to 1.20
  [cyberark/conjur-cli-go#138](https://github.com/cyberark/conjur-cli-go/pull/138)

### Fixed
- Fixed missing example commands in help output
  [cyberark/conjur-cli-go#134](https://github.com/cyberark/conjur-cli-go/pull/134)

## [8.0.9] - 2023-04-21

### Security
- Redact credentials dumped to logs with `--debug` flag
  [cyberark/conjur-cli-go#130](https://github.com/cyberark/conjur-cli-go/pull/130)

## [8.0.8] - 2023-04-19

### Fixed
- Fixed piping input to `conjur init` confirmation prompts
  [cyberark/conjur-cli-go#127](https://github.com/cyberark/conjur-cli-go/pull/127)
- Made command help text more consistent
  [cyberark/conjur-cli-go#123](https://github.com/cyberark/conjur-cli-go/pull/123)

## [8.0.7] - 2023-04-18

### Fixed
- Fixed not using hosts file on Windows
  [cyberark/conjur-cli-go#121](https://github.com/cyberark/conjur-cli-go/pull/121)

## [8.0.6] - 2023-04-17

### Fixed
- Improved error message when using self-signed certificates
  [cyberark/conjur-cli-go#119](https://github.com/cyberark/conjur-cli-go/pull/119)
- Fix double prompt in Windows
  [cyberark/conjur-cli-go#120](https://github.com/cyberark/conjur-cli-go/pull/120)

## [8.0.5] - 2023-03-24

### Changed
- OIDC login now supports a custom redirect URL port
  [cyberark/conjur-cli-go#117](https://github.com/cyberark/conjur-cli-go/pull/117)

### Fixed
- Reject OIDC login if configured port is in use
  [cyberark/conjur-cli-go#117](https://github.com/cyberark/conjur-cli-go/pull/117)

## [8.0.4] - 2023-03-03

### Fixed
- Allow hostfactory cidrs to specify a subnet
  [cyberark/conjur-cli-go#113](https://github.com/cyberark/conjur-cli-go/pull/113)
- Update variable get to retrieve multiple variables
  [cyberark/conjur-cli-go#114](https://github.com/cyberark/conjur-cli-go/pull/114)

## [8.0.3] - 2023-02-21

### Fixed
- Fix rotating api key of the logged-in user
  [cyberark/conjur-cli-go#107](https://github.com/cyberark/conjur-cli-go/pull/107)
- Support fully- and partially-qualified IDs for API key rotation
  [cyberark/conjur-cli-go#111](https://github.com/cyberark/conjur-cli-go/pull/111)

### Added
- Added Transition guide from the Docker based CLI
  [cyberark/conjur-cli-go#86](https://github.com/cyberark/conjur-cli-go/pull/86)

## [8.0.2] - 2023-02-16

### Fixed
- Fix default value of `hostfactory tokens create --cidr` parameter.
  [cyberark/conjur-cli-go#105](https://github.com/cyberark/conjur-cli-go/pull/105)

## [8.0.1] - 2023-02-15

### Added
- Update Hostfactory help as the fully qualified hostfactory name is no longer required.
  [cyberark/conjur-cli-go#104](https://github.com/cyberark/conjur-cli-go/pull/104)

## [8.0.0] - 2023-02-09

### Added
- Initial release of Conjur CLI written in Golang

## [0.0.0] - 2023-01-01

### Added
- Placeholder version to capture the reset of the repository

[Unreleased]: https://github.com/cyberark/conjur-cli-go/compare/v9.1.1...HEAD
[9.1.1]: https://github.com/cyberark/conjur-cli-go/compare/v9.1.0...v9.1.1
[9.1.0]: https://github.com/cyberark/conjur-cli-go/compare/v9.0.0...v9.1.0
[9.0.0]: https://github.com/cyberark/conjur-cli-go/compare/v8.1.3...v9.0.0
[8.1.3]: https://github.com/cyberark/conjur-cli-go/compare/v8.1.2...v8.1.3
[8.1.2]: https://github.com/cyberark/conjur-cli-go/compare/v8.1.1...v8.1.2
[8.1.1]: https://github.com/cyberark/conjur-cli-go/compare/v8.1.0...v8.1.1
[8.1.0]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.19...v8.1.0
[8.0.19]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.18...v8.0.19
[8.0.18]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.17...v8.0.18
[8.0.17]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.16...v8.0.17
[8.0.16]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.15...v8.0.16
[8.0.15]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.14...v8.0.15
[8.0.14]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.13...v8.0.14
[8.0.13]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.12...v8.0.13
[8.0.12]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.11...v8.0.12
[8.0.11]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.10...v8.0.11
[8.0.10]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.9...v8.0.10
[8.0.9]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.8...v8.0.9
[8.0.8]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.7...v8.0.8
[8.0.7]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.6...v8.0.7
[8.0.6]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.5...v8.0.6
[8.0.5]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.4...v8.0.5
[8.0.4]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.3...v8.0.4
[8.0.3]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.2...v8.0.3
[8.0.2]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.1...v8.0.2
[8.0.1]: https://github.com/cyberark/conjur-cli-go/compare/v8.0.0...v8.0.1
[8.0.0]: https://github.com/cyberark/conjur-cli-go/releases/tag/v8.0.0
