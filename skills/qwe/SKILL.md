---
name: qwe
description: Organize project folders with the qwe command. Use when the user wants to find, list, create, move, rename, archive, restore, export or import projects, or asks where a project is.
---

# qwe

`qwe` manages project folders grouped in spaces, which are folders such as `~/work`. An archived project is compressed and hidden inside its space.

## Rules

- Add `--json` to every command and read stdout. Messages and errors go to stderr.
- Before a command that moves, archives, imports or deletes, run it with `--dry-run`.
- Never run `rm`, `untrack` or `uninstall` unless the user asked for exactly that. `rm` cannot be undone.
- Without a terminal qwe never asks: it fails with code 2. Add `--yes` only after the user agrees.
- Never edit or delete `.qwe` files or `.qwe-archive` folders.

## Naming a project

| Reference | Meaning |
|---|---|
| `api` | The project named `api`, in any space |
| `5` | Project number 5. Numbers never change |
| `work/api` | The project `api` in the space `work` |
| `work/` | The space `work` |

If a name matches several projects, qwe exits with code 4 and lists them. Ask the user or use a number.

## Common commands

```sh
qwe ls --json                    # spaces and active projects
qwe ls -a -l --json              # also archived projects, sizes and dates
qwe go api                       # print the path of a project
qwe new work/api --json          # create an empty project
qwe add ~/work/api --json        # track a folder that is already in a space
qwe add ./app work/ --json       # move a folder into a space and track it
qwe mv api personal/ --json      # move to another space
qwe mv api new-name --json       # rename
qwe archive api --json           # compress and hide
qwe restore api --json           # bring back
qwe export work/ blog -o /tmp --json
qwe import file.tar.gz work/ --json
qwe doctor --json                # report problems; add --yes to fix them
```

`qwe go` cannot change your folder. Use the path it prints: `cd "$(qwe go api)"`.

With `--dry-run --json`, the output is `{"dry_run": true, "result": ...}`.

## Exit codes

| Code | Meaning | What to do |
|---|---|---|
| 0 | Success | |
| 1 | Unexpected error | Report it |
| 2 | Wrong usage, or confirmation needed | Read stderr |
| 3 | Not found | Check `qwe ls -a --json` |
| 4 | Name matches more than one project | Use the number |
| 5 | The name or destination is taken | Choose another name |

For anything else, run `qwe help <command>`.
