# qwe: Design Doc

| | |
|---|---|
| **Author** | Rigel |
| **Status** | Draft |
| **Updated** | 2026-12-21 |
| **Scope** | What qwe does and why. Looks: `DESIGN.md`. Code and workflow: `AGENTS.md`. |

## Overview

`qwe` is a command-line tool that organizes project folders. It creates them, finds them, jumps to them, archives them and brings them back.

People accumulate projects across many folders and lose track of which exist, where they are and which are still active. `qwe` answers those questions from any directory with one short command.

It ships as a single Go executable for macOS and Linux.

## Goals

- Reach any project from anywhere in one command.
- Bring existing folders under management without reorganizing them by hand.
- Put inactive projects away and recover them intact.
- Move to a new computer in three steps.
- Work equally well for people and AI agents.
- Install and uninstall in one step.

## Non-goals

- Replacing git, a backup tool or a task manager.
- Keeping machines in sync. Moving projects is supported; continuous sync is not.
- Windows support, for now.

## Concepts

| Term | Meaning |
|---|---|
| **Space** | A registered folder that holds projects, such as `~/work`. One is the default. Spaces cannot be nested. |
| **Project** | A tracked folder directly inside a space. |
| **Tracked** | The folder contains a `.qwe` marker file, so qwe manages it. |
| **Untracked** | An ordinary folder inside a space. qwe counts it but never changes it. |
| **Archived** | A project compressed and hidden inside its space. |
| **Number** | A short ID for each project. Unique across all spaces, permanent and never reused. |

### Referring to things

| You type | It means |
|---|---|
| `api` | The project named `api`, in any space |
| `5` | Project number 5 |
| `work/api` | The project `api` in the space `work` |
| `work/` | The space `work` (note the trailing slash) |

If a name matches more than one project, the command stops and lists the matches. It never guesses. Project names cannot be only digits.

## Quick start

```console
$ curl -fsSL https://raw.githubusercontent.com/rigelcarbajal/qwe/main/install.sh | sh
$ qwe setup                          # once
$ qwe space add ~/work --all         # track everything already in ~/work

$ qwe ls
work  ~/work  default
   1  api
   2  billing

personal  ~/personal
   3  homelab
   4 untracked folders

$ qwe go 3
~/personal/homelab $
```

## Commands

### Everyday

| Command | Result |
|---|---|
| `qwe` | Show the home screen: common commands and a one-line summary. |
| `qwe ls [space]` | List spaces and active projects. `-a` adds archived projects and names untracked folders. `-l` adds size and dates. Alias: `list`. |
| `qwe go [project]` | Go to a project. With no argument, open a searchable picker. Accepts a unique prefix, or `work/` for a space. |
| `qwe new <name>` | Create a project in the current space, or in the default space when outside one. |
| `qwe add <folder> [space/]` | Track an existing folder. See [Adding a folder](#adding-a-folder). |
| `qwe archive <project>` | Compress and hide a project. |
| `qwe restore <project>` | Bring an archived project back. `--as <name>` restores it under another name. |

### Spaces

| Command | Result |
|---|---|
| `qwe space add <folder>` | Register a folder as a space, creating it if missing. `--all` also tracks every folder inside. `--name` overrides the folder name. |
| `qwe space ls` | List spaces. |
| `qwe space default <space>` | Set the default space. The first one registered is the default. |
| `qwe space untrack <space>` | Forget a space. Deletes nothing. |

### Occasional

| Command | Result |
|---|---|
| `qwe mv <project> <destination>` | Move and/or rename: `personal/`, `new-name` or `personal/new-name`. |
| `qwe untrack <project>` | Stop managing a project. The folder stays where it is. |
| `qwe export <item>... -o <folder>` | Save projects, spaces or everything (`--all`) to one compressed file. Changes nothing. |
| `qwe import <file> [space/]` | Bring in a file made by `export`, or any `.zip` or `.tar.gz` of a project. |
| `qwe rm <project>` | Permanently delete an **archived** project, after confirmation. |

### Maintenance

| Command | Result |
|---|---|
| `qwe setup` | Add shell integration (bash, zsh or fish), create the first space and offer the agent skill. |
| `qwe skill` | Print the agent skill. |
| `qwe doctor` | Find and offer to fix problems, such as a duplicate ID or an outdated agent skill. |
| `qwe uninstall` | Remove qwe. Projects are not touched. |
| `qwe help`, `qwe --version` | Help and version. |

Global flags: `--json`, `--yes`, `--dry-run`, `--no-color`.

**One verb, one meaning:**

- `add` takes a folder; `import` takes a file.
- `untrack` never deletes files; `rm` always does, and it is the only command that destroys a project.

## Project lifecycle

```mermaid
stateDiagram-v2
    Untracked --> Active: add
    [*] --> Active: new / import
    Active --> Untracked: untrack
    Active --> Archived: archive
    Archived --> Active: restore
    Archived --> [*]: rm
```

A project keeps its number when it is moved, renamed, archived or restored. Untracking gives the number up; adding the folder again assigns a new one.

## Use cases

### Registering a folder that already has projects

`qwe space add ~/work` registers the space only. Its folders stay untracked, and qwe reports how many it found. The user can then track one with `qwe add ~/work/api`, or all with `qwe space add ~/work --all`.

`--all` considers only folders directly inside the space. It skips hidden folders and loose files.

Repeating the command is safe. It never duplicates a space or renumbers a project:

| Situation | Result of `qwe space add ~/work --all` |
|---|---|
| Space is new | Registers it and tracks every folder |
| Space exists | Tracks only the folders that are missing |
| Everything already tracked | Changes nothing and says so |

Folders created later are not tracked automatically. Running the command again picks them up.

### Adding a folder

| Where the folder is | Result of `qwe add` |
|---|---|
| Directly inside a space | Tracked in place |
| Outside every space | Moved into the given space, or the default, then tracked |
| Outside every space, with `--copy` | Copied; the original stays |
| Already tracked | Nothing changes |

`qwe add ./app work/api` also renames the folder. qwe refuses to move the home folder, a disk root or a folder that contains a space.

With `--copy`, the source may also be a tracked project. The copy becomes a separate project with its own number.

### Moving to another computer

```console
old$ qwe export --all -o /Volumes/usb     # 1. creates qwe-export-2026-12-21.tar.gz
new$ curl -fsSL https://raw.githubusercontent.com/rigelcarbajal/qwe/main/install.sh | sh    # 2. install
new$ qwe import /Volumes/usb/qwe-export-2026-12-21.tar.gz    # 3. everything is back
```

`import` works before `qwe setup` and finishes by offering it.

`export` accepts any mix: `qwe export work/ blog` saves one space, with its archived projects, and one project from another.

- `--slim` leaves out folders that can be regenerated, such as `node_modules` and `.venv`, and lists what it skipped.
- Untracked folders and loose files are not included. qwe reports them before exporting.
- The file is not encrypted and may contain secrets such as `.env` files. qwe says so when it finishes.

Spaces, project names, numbers, creation dates and archived projects all come back:

| Situation on the new computer | Result of `qwe import` |
|---|---|
| Space does not exist | Created at the same path relative to the home folder, or at `~/<space>` if it was outside home |
| Space already exists | Projects are added to it |
| Destination given: `work/` | Every project goes into that space |
| Project already imported (same ID) | Skipped, so an interrupted import can be repeated |
| Another project has that name | Skipped and reported; the rest continues |
| Number already in use | The imported project gets a new number |
| File is a plain `.zip` or `.tar.gz` | Imported as one new project, into the given or default space |

Copying the whole space folder, hidden files included, also works: `qwe space add ~/work` recognizes its projects, numbers and archives.

### Stopping tracking

- **A project:** `qwe untrack api` removes only the `.qwe` marker.
- **A space:** `qwe space untrack work` makes qwe forget the space. Markers and archives stay on disk, so adding the space again brings back its projects and their numbers.

If the untracked space was the default, no default remains until the user picks one.

### Uninstalling

`qwe uninstall` removes the shell integration, the agent skill, the configuration and the executable. If Homebrew installed it, qwe prints the brew command to run instead of deleting the executable.

- Project folders and archives are always kept.
- If archived projects exist, qwe first shows where they are. They are ordinary `.tar.gz` files that open without qwe.
- `--clean` also removes the `.qwe` markers from active projects. Without it, reinstalling and adding the spaces again restores the previous state.

### Name conflicts

qwe never overwrites a project.

| Situation | Result |
|---|---|
| Create, add or move onto an active project's name | Fails |
| Create a project whose name exists only in the archive | Allowed, with a notice |
| Restore onto an active project's name | Fails and suggests `--as` |
| Two archived projects share a name | Lists both; the user picks by number |

### Changes made outside qwe

| What happened | What qwe does |
|---|---|
| Project renamed or moved between spaces by hand | Follows it; the number is kept |
| Project folder deleted by hand | It disappears from the list |
| Marker deleted | The folder appears as untracked |
| Project folder duplicated | `qwe doctor` gives the copy its own ID and number |
| Space on a disconnected disk | Shown as unavailable, never forgotten |

## How it works

```text
~/.config/qwe/config.json         registered spaces, default, last number used
~/work/api/.qwe                   project ID, number, creation date
~/work/.qwe-archive/<id>.tar.gz   archived project
~/work/.qwe-archive/<id>.json     its name, number, dates and checksum
qwe-export-<date>.tar.gz          projects, archives and a manifest of spaces
```

- **The disk is the source of truth.** There is no central project index. Lists come from reading the markers.
- **The folder name is the project name.** It is not stored in the marker.
- **Archiving is verified.** qwe compresses, checks the result and only then removes the original. Nothing is excluded silently.
- **Moving between disks** follows the same order: copy, verify, remove.
- **Imports are contained and verified.** qwe rejects files that would be written outside the destination. A project appears only once it is complete.
- **`go` needs shell integration.** A program cannot change its parent shell's directory, so `qwe setup` installs a small shell function. Without it, `qwe go` prints the path.

## Use by agents

- Every command accepts `--json`.
- Results go to stdout; messages and errors go to stderr.
- Without a terminal, qwe never prompts. It fails and names the missing flag, such as `--yes`.
- `--dry-run` previews any command that moves, archives, imports or deletes.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | Unexpected error |
| 2 | Wrong usage, or confirmation needed |
| 3 | Not found |
| 4 | Name matches more than one project |
| 5 | Conflict: the name or destination is taken |

### Agent skill

The project must include `skills/qwe/SKILL.md`, in the open [Agent Skills](https://agentskills.io/specification) format, so any compatible agent knows when and how to use qwe.

- **Contents:** when to use qwe, common commands with `--json`, how to refer to a project, exit codes and safety rules. For anything else it points to `qwe help <command>`.
- **Safety rules:** preview with `--dry-run`; never run `rm`, `untrack` or `uninstall` unless the user asked for it.
- **Size:** under 100 lines. It teaches how to use qwe, not how it is built.
- **Delivery:** embedded in the executable, so it always matches the version. `qwe setup` offers to install it for the agents it finds.

## Alternatives considered

| Decision | Alternative | Reason |
|---|---|---|
| "Space" | "Repo" | "Repo" already means a git repository |
| Permanent numbers | Position in the list | Positions shift, so a number could hit the wrong project |
| Marker in each project | Central index | An index goes stale when folders are changed by hand |
| Explicit `--all` | Track everything by default | A folder may hold things that are not projects |
| One export file, copied by the user | Sync service | No accounts, servers or conflicts to manage |
| `archive` only | Archive plus soft delete | Both mean "hide it, but keep it" |
| CLI plus skill | MCP server | Agents with a shell can already use the CLI |

## Open questions

- Will qwe also be published as a Homebrew tap?
