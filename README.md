# qwe

Organize your project folders: create them, find them, jump to them, archive them and bring them back.

One executable for macOS and Linux, with no dependencies, accounts or background services.

## Install

There is no published release yet. With Go 1.27 or later, from this folder:

```sh
mkdir -p ~/.local/bin
go build -o ~/.local/bin/qwe .
qwe setup
```

`~/.local/bin` must be in your `PATH`. `qwe setup` adds a small function to bash, zsh or fish, because a program cannot change the folder of the shell that runs it.

## Use

```console
$ qwe space add ~/work --all     # track everything already in ~/work
$ qwe ls
work  ~/work  default
   1  api
   2  billing

$ qwe go api                     # jump to it; without a name, pick from a list
$ qwe new blog                   # create a project
$ qwe archive billing            # compress, verify and hide it
$ qwe restore billing            # bring it back intact
```

Name a project by name, number or `space/name`. Run `qwe help` for every command.

## Move to another computer

```sh
qwe export --all -o /path/to/usb     # on the old one
qwe import qwe-export-<date>.tar.gz  # on the new one
```

The file is not encrypted. An import leaves out symlinks that point outside their project, such as the ones in a Python `.venv`, and names each one.

## Uninstall

```sh
qwe uninstall --dry-run   # see what it removes
qwe uninstall
```

Projects and archives stay. Archives are ordinary `.tar.gz` files that open without qwe.

## Your data

- An original is deleted only after its copy or archive has been compared with it, byte by byte.
- Nothing is ever overwritten. Only `qwe rm` destroys a project, and only an archived one.
- Archives keep files, permissions, dates and symlinks. They do not keep owners, extended attributes or hard links between files.

## Development

See [AGENTS.md](AGENTS.md) for the workflow, [docs/design-doc.md](docs/design-doc.md) for what qwe does and [DESIGN.md](DESIGN.md) for how it looks.
