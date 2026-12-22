# AGENTS.md

`qwe` is a command-line tool that organizes project folders: one Go executable for macOS and Linux.

## Read first

| File | Owns | Read it when |
|---|---|---|
| `docs/design-doc.md` | What qwe does | Changing behavior |
| `DESIGN.md` | How it looks and speaks | Changing output |
| `skills/qwe/SKILL.md` | How agents use qwe | Changing commands, flags or exit codes |

If a task contradicts one of these, stop and ask. Do not change the design on your own.

## Commands

```sh
go build -o qwe .                           # build
go test -run TestName ./internal/archive    # one test
golangci-lint fmt                           # format
```

All must pass before every commit:

```sh
go mod tidy -diff && golangci-lint run && go test -race ./... && go build ./...
```

CI runs the tests on Linux and macOS, plus `shellcheck install.sh` and `govulncheck ./...`.

To release, push a `vX.Y.Z` tag on `main`. The workflow checks, builds, publishes and then installs the release on every platform.

## Stack

Go 1.27 and golangci-lint v2. Standard library only: ask before adding a dependency.

- `flag` for commands, `encoding/json/v2` for config, markers and metadata
- `archive/tar`, `archive/zip`, `compress/gzip`, `crypto/rand.Text` for IDs
- `os.Root` for contained file access, `syscall.Flock` for locking
- `stty` for the picker's raw mode: it works on every macOS and Linux

## Layout

```text
main.go              embeds the skill, calls internal/cli, exits
internal/
  cli/               commands, prompts, text and JSON output, exit codes
  workspace/         rules: naming, lookup, lifecycle, conflicts
  store/             config, markers, archive metadata, locking
  archive/           compress, extract, verify
  transfer/          move and copy, within a disk or across disks
  integrate/         shell function and agent skill files
skills/qwe/SKILL.md
install.sh           downloads, verifies and installs the latest release
.github/workflows/   ci.yml checks every branch; release.yml publishes v* tags;
                     install.yml installs the latest release on every platform
main_test.go         end-to-end tests: they run the real program
terminal_test.go     the same, inside a pseudo-terminal
install_test.go      runs install.sh against a fake release
```

- Dependencies go one way: `cli` → `workspace` → `store`, `archive`, `transfer`. The last three do not import each other. `integrate` is used only by `cli` and imports only `store`.
- Only `cli` prints, prompts or parses flags. One file per command: parse, call `workspace`, print.
- No `utils`, `helpers` or `common` packages.

## Code style

Follow [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments). Also:

- Write the simplest code that meets the current requirement. No speculative options or layers.
- Add an interface only when two real implementations exist.
- Pass dependencies explicitly. No mutable globals, no `init()`.
- Comments explain why, never what. Exported names get a doc comment.
- No dead code, commented-out code or placeholders.
- Wrap errors with `%w` and context. Handle or return an error, never both.
- Use sentinel or typed errors for not found, ambiguous and conflict; `cli` maps them to exit codes.
- Only `main.go` calls `os.Exit`. Do not `panic`.

## Protecting user data

No exceptions:

- Never delete an original until its copy or archive is complete and verified.
- Never overwrite an existing file or folder.
- Write to a temporary path on the destination disk, sync, then rename.
- Lock before changing config, markers or archives.
- Treat imports as hostile: extract through `os.Root`; reject absolute paths, `..` and links that leave the destination.
- Preserve symlinks; never follow them when copying, archiving or deleting.
- On Ctrl+C, cancel through `context` and leave the disk in a valid state.

## Performance

- Stream with `io.Copy`. Memory use must not grow with project size.
- A plain list reads only markers. Calculate sizes only for `-l`.
- Limit concurrency and give every goroutine a way to stop.
- Check the error from `Close` on files you wrote.
- Measure before optimizing, and put the numbers in the commit.

## Tests

- Every behavior change has a test. Every bug fix starts with a failing one.
- Use `main_test.go` for commands and table-driven tests for rules.
- Cover failures: name conflicts, interruption, full disk, corrupt archives, malicious paths.
- Point `HOME` and `XDG_CONFIG_HOME` inside `t.TempDir()`. Never touch the real home folder or the network.
- Never weaken, skip or delete a test to make it pass.

## Git

Git flow. Never commit directly to `main` or `develop`; merge with `--no-ff`.

| Branch | From | Into |
|---|---|---|
| `feature/<name>` | `develop` | `develop` |
| `release/<version>` | `develop` | `main` and `develop` |
| `hotfix/<version>` | `main` | `main` and `develop` |

- [Conventional Commits](https://www.conventionalcommits.org): `feat(archive): verify checksum before removing source`.
- One purpose per commit; each builds and passes.
- SemVer tags on `main`, such as `v0.1.0`. Changing or removing a command, flag, exit code or `--json` field is breaking.
- Ask before pushing, merging into `main`, tagging or releasing. Never force-push.
- `.gitignore`: `/qwe`, `/dist/`, `/.qwe`, `.env`, coverage, profiles, editor and OS files.

## Done means

- Behavior and output match the design files.
- Checks pass, and the diff contains only the task.
- `SKILL.md`, help text and `README.md` match any usage change.

## Optional skills

Use them if installed; this file wins over any skill. Do not install one without asking.

- `JetBrains/go-modern-guidelines`: `use-modern-go`
- `samber/cc-skills-golang`: `golang-cli`, `golang-error-handling`, `golang-safety`, `golang-security`, `golang-testing`, `golang-performance`
