# qwe

Your projects, one command away.

`qwe` keeps your project folders in order. Find them, jump to them, put away the ones you're not using, and bring them back when you need them. It's one small program for macOS and Linux, with no accounts and nothing running in the background.

```console
$ qwe ls
work  ~/work  default
   1  api
   2  billing

personal  ~/personal
   3  homelab

$ qwe go homelab
~/personal/homelab $
```

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/rigelcarbajal/qwe/main/install.sh | sh
qwe setup
```

The [installer](install.sh) checks the download and puts qwe in `~/.local/bin`. If that folder isn't in your `PATH`, it tells you how to add it. `setup` connects qwe to bash, zsh or fish so that `qwe go` can change folders. Open a new terminal and you're ready.

To update, run both lines again. With Go 1.27 or later, you can also use `go install github.com/rigelcarbajal/qwe@latest`.

## Two ideas to know

- A **space** is a folder that holds projects, like `~/work`.
- A **project** is a folder inside a space. Each one gets a number that stays the same when you move, rename or archive it.

Call a project by name (`api`), number (`1`) or space and name (`work/api`). A space ends in a slash: `work/`.

## Examples

**Start with the folders you already have**

```sh
qwe space add ~/work --all       # track every folder in ~/work
qwe space add ~/personal         # add a space, track nothing yet
qwe space default personal       # new projects go here
```

**Find and open**

```sh
qwe ls                           # active projects
qwe ls -a -l                     # also archived ones, with sizes and dates
qwe go api                       # jump to a project
qwe go                           # pick one from a list
```

**Create or add**

```sh
qwe new blog                     # in the current space, or the default one
qwe new work/shop                # in a specific space
qwe add ~/Downloads/app work/    # move a folder into a space
qwe add ./site work/ --copy      # copy it and keep the original
```

**Move or rename**

```sh
qwe mv api backend               # rename
qwe mv backend personal/         # move to another space
```

**Put away and bring back**

```sh
qwe archive billing              # compress and hide
qwe restore billing              # bring it back
qwe restore billing --as old     # or bring it back under another name
```

**Move to another computer**

```sh
qwe export --all -o /path/to/usb           # on the old one
qwe import qwe-export-2026-12-21.tar.gz    # on the new one
```

You can also export just a part, or import an ordinary archive:

```sh
qwe export work/ blog -o . --slim    # leave out folders like node_modules
qwe import app.zip work/             # a .zip or .tar.gz of one project
```

Exports are not encrypted, so take care if your projects hold secrets. Imports leave out symlinks that point outside their project, and tell you which ones.

**Stop tracking or delete**

```sh
qwe untrack blog                 # the folder stays
qwe space untrack work           # everything in the space stays
qwe rm billing                   # delete an archived project forever
```

**Check and get help**

```sh
qwe doctor                       # find problems and offer to fix them
qwe help archive                 # help for any command
```

Not sure what a command will do? Add `--dry-run` to see it first.

## Your files are safe

- qwe deletes an original only after comparing its copy or archive with it, byte by byte.
- It never overwrites a project.
- Only `qwe rm` deletes a project, and only an archived one.
- Archives are ordinary `.tar.gz` files that open without qwe. They keep permissions, dates and symlinks, but not owners, extended attributes or hard links.

## Scripts and AI agents

Every command accepts `--json`. An [agent skill](skills/qwe/SKILL.md) comes built in, and `qwe setup` offers to install it for the agents it finds.

```sh
qwe ls --json
qwe archive api --dry-run --json
```

## Uninstall

```sh
qwe uninstall --dry-run          # see what goes
qwe uninstall                    # your projects and archives stay
```

## Contributing

Start with [AGENTS.md](AGENTS.md) for the workflow. The [design doc](docs/design-doc.md) covers what qwe does, and [DESIGN.md](DESIGN.md) how it looks and speaks.

## License

[Apache 2.0](LICENSE), by [Rigel Carbajal](mailto:dev@rigelcarbajal.com). Use it, change it and share it. If you distribute a fork, keep the credit in [NOTICE](NOTICE).
