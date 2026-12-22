#!/bin/sh
# Installs or updates qwe in ~/.local/bin:
#   curl -fsSL https://raw.githubusercontent.com/rigelcarbajal/qwe/main/install.sh | sh
set -eu

url=https://github.com/rigelcarbajal/qwe/releases/latest/download

fail() {
  echo "error: $1" >&2
  exit 1
}

download() {
  curl --proto '=https' --tlsv1.2 -fsSL -o "$tmp/$1" "$url/$1" || fail "could not download $url/$1"
}

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1"
  else
    shasum -a 256 "$1"
  fi | cut -d ' ' -f 1
}

path_help() {
  shell=${SHELL:-}
  shell=${shell##*/}
  echo "The folder ~/.local/bin is not in your PATH. Run this, then open a new terminal:"
  # shellcheck disable=SC2016 # The user's shell expands $HOME and $PATH.
  case $shell in
    fish) echo '  fish_add_path ~/.local/bin' ;;
    zsh) echo '  echo '\''export PATH="$HOME/.local/bin:$PATH"'\'' >> ~/.zshrc' ;;
    *)
      rc=.bashrc
      [ "$os" = linux ] || rc=.bash_profile
      echo '  echo '\''export PATH="$HOME/.local/bin:$PATH"'\'" >> ~/$rc"
      ;;
  esac
}

# Everything runs from here, so a partly downloaded script does nothing.
main() {
  case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail "qwe runs on macOS and Linux only" ;;
  esac
  case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) fail "there is no build for $(uname -m)" ;;
  esac
  command -v curl >/dev/null || fail "curl is missing"

  bin=$HOME/.local/bin
  mkdir -p "$bin"
  # On the same disk, so the last step is a rename and never leaves half a file.
  tmp=$(mktemp -d "$bin/.qwe-install-XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  file=qwe_${os}_$arch.tar.gz
  download "$file"
  download checksums.txt
  want=$(awk -v file="$file" '$2 == file { print $1 }' "$tmp/checksums.txt")
  [ -n "$want" ] && [ "$(sha256 "$tmp/$file")" = "$want" ] || fail "the checksum of $file does not match; nothing was installed"
  tar -xzf "$tmp/$file" -C "$tmp" qwe
  version=$("$tmp/qwe" --version) || fail "the program does not run on this computer; nothing was installed"
  mv -f "$tmp/qwe" "$bin/qwe"

  echo "Installed $version  ~/.local/bin/qwe"
  case :$PATH: in
    *":$bin:"*) ;;
    *) path_help ;;
  esac
  echo "Finish with: qwe setup"
}

main
