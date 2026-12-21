---
version: alpha
name: qwe
description: Terminal interface for the qwe CLI. Quiet, plain and fast.
colors:
  primary: green
  warning: yellow
  error: red
---

# DESIGN.md

How `qwe` looks and speaks in a terminal. For what each command does, see `docs/design-doc.md`.

## Overview

A calm tool with a small hacker accent: one green, a prompt mark and plenty of space. It should look native in any terminal, shell, font and theme.

Apple's Human Interface Guidelines do not cover command lines, so qwe applies their [design principles](https://developer.apple.com/design/human-interface-guidelines/design-principles):

| Principle | In qwe |
|---|---|
| Simplicity | Every line earns its place. No boxes or filler. |
| Familiarity | Standard flags, keys and words, used the same way everywhere. |
| Agency | Say what changed and how to undo it. |
| Responsibility | Say exactly what will be deleted before deleting it. |
| Flexibility | Works without color, on narrow screens and with screen readers. |
| Delight | The wordmark, the green and a fast response. Nothing more. |

## Colors

Color names are the terminal's own ANSI colors, so the user's theme decides the exact shade. Never use hex, 256-color or background colors.

| Role | ANSI | Use |
|---|---|---|
| `primary` | green | Wordmark, project numbers, selected row |
| `warning` | yellow | The word `warning` |
| `error` | red | The word `error` |
| Muted | dim attribute | Paths, dates, hints |
| Text | terminal default | Everything else |

- Color never carries meaning alone; the words must be enough.
- Turn color off for any stream that is not a terminal, and everywhere with `NO_COLOR`, `TERM=dumb` or `--no-color`.

## Typography

The font belongs to the user.

- Print only ASCII in the interface: no emoji, icons, box drawing or Nerd Font glyphs. User-supplied names print as they are.
- Bold is for space names only. No italics, underline or all caps.
- Align by display width, not bytes, so names like `diseño` or `設計` line up.

## Layout

- Indent content 2 spaces. Separate columns with at least 2 spaces.
- Put one blank line between groups, never two.
- Right-align numbers and sizes; left-align the rest.
- Design for 80 columns and stay usable at 40. When space runs out, drop columns in this order: created, modified, size. Then shorten paths with `...`. Never shorten a project's name or number.
- When output is piped, print full values with no color, wordmark or shortening.
- Show home as `~`, dates as `2026-12-21` and sizes as `12 MB`.

## Motion

- Under 1 second, show nothing. After that, show one line that updates in place: `Archiving api  42%`.
- Clear that line when done. If the stream is not a terminal, print no progress.
- No spinners, typing effects or artificial delays.

## Voice

- Short, plain sentences, result first: `Archived api`, not `Successfully archived project api!`.
- Suggest a next step only when it helps.
- No jokes, apologies or exclamation marks.
- Use the terms defined in `docs/design-doc.md`: space, project, tracked, archived.

## Components

### Home

Shown by `qwe`. The wordmark appears only here.

```text
  __ ___ __ _____
 / _` \ V  V / -_)
 \__, |\_/\_/\___| _
    |_|

  Your projects, one command away.

  ls         list projects
  go         jump to a project
  new        create a project
  add        track an existing folder
  archive    put a project away
  restore    bring it back

  2 spaces, 3 projects, 1 archived
  qwe help   all commands
```

- The wordmark is green; the trailing `_` is a static cursor. Hide both below 40 columns or when output is piped.
- Before setup, replace the counts with `Start here: qwe setup`.

### List

`qwe ls`:

```text
work  ~/work  default
   1  api
   2  billing

personal  ~/personal
   3  homelab
   4 untracked folders
```

`qwe ls work -l`:

```text
work  ~/work  default
   1  api       12 MB  2026-12-20  2026-03-02
   2  billing  340 MB  2026-11-02  2025-08-14
```

- Columns: number, name, size, modified, created.
- With `-a`, archived projects go last in their space, dimmed and followed by `archived`.
- An empty list says what to run: `No projects yet. Create one: qwe new <name>`.

### Picker

```text
filter: bil
> 2  billing  work
  7  mobile   personal

enter open   esc cancel
```

- Typing filters. Up/Down or Ctrl+P/Ctrl+N move, Enter opens, Esc or Ctrl+C cancels.
- `>` marks the selected row, as well as green. Show at most 10 rows.
- Draw inline and clear on exit; never take over the full screen.
- Draw on stderr. Stdout carries only the chosen path, which the shell function reads.

### Result

```text
Archived api  12 MB to 3 MB
Undo: qwe restore api
```

One line for what changed, plus one for undo when it exists.

### Error

```text
error: "api" matches 2 projects

  1  work/api
  9  personal/api

Use a number or a full name: qwe go 1
```

What happened, the facts, then the fix. No stack traces.

### Confirmation

```text
Permanently delete api (archived, 3 MB)? This cannot be undone.
Type the project name to confirm:
```

Only `rm` asks for the name. Other confirmations use `[y/N]`. Actions that can be undone do not ask.

### Help

`qwe <command> --help` prints, in order: one-line purpose, usage, up to 3 examples and flags. It fits on one screen.

## Do's and Don'ts

- Do check every screen at 40 and 80 columns, on light and dark themes, and with `NO_COLOR=1`.
- Do keep output identical in bash, zsh and fish.
- Don't add a color, symbol or screen that is not defined here.
- Don't print anything besides JSON to stdout with `--json`.
