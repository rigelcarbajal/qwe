---
name: qwe
description: Finds, lists, creates, moves, renames, archives, restores, exports and imports project folders with the qwe command. Use when the user asks where a project is, wants to open or organize projects, put one away or bring it back, or move projects to another computer.
license: Apache-2.0
compatibility: Requires the qwe command on macOS or Linux
metadata:
  author: Rigel Carbajal
---

# qwe

Manage project folders with `qwe`. A **space** is a folder that holds projects, such as `~/work`. An **archived** project is compressed and hidden inside its space.

## Steps

1. Find the project: `qwe ls -a --json`.
2. Preview any command that moves, archives, imports or deletes by adding `--dry-run`.
3. Run it with `--json`. Results go to stdout; messages and errors go to stderr.
4. Check the exit code, then tell the user what changed.

## Safety

- Never run `rm`, `untrack`, `space untrack` or `uninstall` unless the user asked for exactly that. `rm` cannot be undone.
- Without a terminal qwe never asks: it exits with code 2. Add `--yes` only after the user agrees.
- Never edit or delete `.qwe` files or `.qwe-archive` folders.

## Naming a project

- `api`: by name, in any space
- `5`: by number, which stays the same when a project moves
- `work/api`: by space and name
- `work/`: the space itself, with a trailing slash

## Examples

```sh
qwe ls --json                         # spaces and active projects
qwe ls -a -l --json                   # also archived ones, sizes and dates
qwe go api                            # print a project's path
qwe new work/api --json               # create an empty project
qwe add ~/work/api --json             # track a folder already in a space
qwe add ./app work/ --json            # move a folder into a space
qwe mv api new-name --json            # rename
qwe mv api personal/ --json           # move to another space
qwe archive api --json                # compress and hide
qwe restore api --json                # bring back
qwe export work/ blog -o /tmp --json  # save to one file
qwe import file.tar.gz work/ --json   # bring in an export, .zip or .tar.gz
qwe doctor --dry-run --json           # report problems
```

`qwe archive api --dry-run --json` prints, shortened:

```json
{"dry_run": true, "result": {"project": {"number": 1, "name": "api"}, "size_before": 3}}
```

## Edge cases

- `qwe go` cannot change your folder. Use the path it prints: `cd "$(qwe go api)"`.
- Exports are not encrypted. Warn the user if the projects may hold secrets.

| Exit code | Meaning | What to do |
|---|---|---|
| 1 | Unexpected error | Report it |
| 2 | Wrong usage, or confirmation needed | Read stderr |
| 3 | Not found | Check `qwe ls -a --json` |
| 4 | Several projects match | Ask the user, or use the number |
| 5 | Name or destination taken | Suggest another name |

For anything else, run `qwe help <command>`.
