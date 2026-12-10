#!/bin/sh
# llmcap installer for macOS and Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/Naveenchand06/llmcap/main/install.sh | sh
#
# Environment variables:
#   LLMCAP_VERSION      version to install, e.g. v0.1.0 (default: latest release)
#   LLMCAP_INSTALL_DIR  where to put the binary (default: /usr/local/bin if
#                       writable or sudo is available, else ~/.local/bin)

set -eu

REPO="Naveenchand06/llmcap"
BINARY="llmcap"

if [ -t 2 ] && [ -z "${NO_COLOR:-}" ]; then
  b='\033[1;34m' y='\033[1;33m' r='\033[1;31m' n='\033[0m'
else
  b='' y='' r='' n=''
fi
info() { printf "${b}==>${n} %s\n" "$*" >&2; }
warn() { printf "${y}warning:${n} %s\n" "$*" >&2; }
fail() { printf "${r}error:${n} %s\n" "$*" >&2; exit 1; }

need() { command -v "$1" >/dev/null 2>&1 || fail "'$1' is required but not installed"; }

# --- download helper (curl, falling back to wget) -------------------------
if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL "$1" -o "$2"; }
  latest_tag() {
    curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" | sed -n 's#.*/tag/##p'
  }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -qO "$2" "$1"; }
  latest_tag() {
    wget -qS --spider "https://github.com/$REPO/releases/latest" 2>&1 \
      | sed -n 's#.*[Ll]ocation: .*/tag/\([^[:space:]]*\).*#\1#p' | tail -n 1
  }
else
  fail "curl or wget is required"
fi

need tar
need uname

# --- detect platform -------------------------------------------------------
os=$(uname -s)
case "$os" in
  Darwin) os=darwin ;;
  Linux)  os=linux ;;
  *) fail "unsupported OS: $os (llmcap supports macOS and Linux)" ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64 | amd64)  arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "unsupported architecture: $arch (llmcap supports amd64 and arm64)" ;;
esac

# An x86 shell under Rosetta reports x86_64 on an Apple Silicon Mac.
if [ "$os" = darwin ] && [ "$arch" = amd64 ] && \
   [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
  arch=arm64
fi

# --- resolve version -------------------------------------------------------
tag=${LLMCAP_VERSION:-}
if [ -z "$tag" ]; then
  tag=$(latest_tag) || true
  [ -n "$tag" ] && [ "$tag" != "latest" ] || fail "could not find the latest release of $REPO"
fi
case "$tag" in v*) ;; *) tag="v$tag" ;; esac
version=${tag#v}

archive="${BINARY}_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/$tag"

# --- download and verify ---------------------------------------------------
tmp=$(mktemp -d 2>/dev/null || mktemp -d -t llmcap)
trap 'rm -rf "$tmp"' EXIT INT TERM

info "Downloading $BINARY $tag ($os/$arch)"
fetch "$base/$archive" "$tmp/$archive" || fail "download failed: $base/$archive"

if fetch "$base/checksums.txt" "$tmp/checksums.txt" 2>/dev/null; then
  expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$tmp/$archive" | awk '{ print $1 }')
  elif command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')
  else
    actual=""
  fi
  if [ -z "$expected" ] || [ -z "$actual" ]; then
    warn "could not verify checksum; continuing"
  elif [ "$expected" != "$actual" ]; then
    fail "checksum mismatch for $archive (expected $expected, got $actual)"
  else
    info "Checksum verified"
  fi
else
  warn "checksums.txt not found; skipping verification"
fi

tar -xzf "$tmp/$archive" -C "$tmp" "$BINARY" || fail "could not extract $BINARY from $archive"
chmod +x "$tmp/$BINARY"

# --- install ---------------------------------------------------------------
# can_sudo asks for the password once (sudo reads it from the terminal, so
# this works under `curl | sh`). It fails without a terminal, or when the
# user isn't allowed to use sudo.
can_sudo() {
  command -v sudo >/dev/null 2>&1 || return 1
  [ "$(id -u)" -eq 0 ] && return 1
  sudo -n true 2>/dev/null && return 0
  ( : </dev/tty ) 2>/dev/null || return 1
  info "Installing to /usr/local/bin needs sudo; you may be asked for your password"
  sudo -v 2>/dev/null </dev/tty
}

user_dir="$HOME/.local/bin"
sudo=""
dir=${LLMCAP_INSTALL_DIR:-}
if [ -n "$dir" ]; then
  # An explicit directory: use sudo if needed, but don't silently go elsewhere.
  if ! mkdir -p "$dir" 2>/dev/null || [ ! -w "$dir" ]; then
    can_sudo || fail "$dir is not writable and sudo isn't available; choose another LLMCAP_INSTALL_DIR"
    sudo mkdir -p "$dir" || fail "could not create $dir"
    sudo=sudo
  fi
elif [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
  dir=/usr/local/bin
elif [ -d /usr/local/bin ] && can_sudo; then
  dir=/usr/local/bin
  sudo=sudo
else
  dir=$user_dir
  warn "can't write to /usr/local/bin without sudo; installing to $dir instead"
  mkdir -p "$dir" || fail "could not create $dir"
fi

info "Installing to $dir"
if ! $sudo mv "$tmp/$BINARY" "$dir/$BINARY"; then
  [ -z "$sudo" ] && fail "could not write $dir/$BINARY"
  # sudo was usable a moment ago but failed now: fall back rather than stop.
  warn "sudo install failed; installing to $user_dir instead"
  dir=$user_dir sudo=""
  mkdir -p "$dir" && mv "$tmp/$BINARY" "$dir/$BINARY" || fail "could not write $dir/$BINARY"
fi

# Drop macOS quarantine flag, if any, so Gatekeeper doesn't block the binary.
if [ "$os" = darwin ]; then
  $sudo xattr -d com.apple.quarantine "$dir/$BINARY" 2>/dev/null || true
fi

info "Installed $("$dir/$BINARY" --version 2>/dev/null || echo "$BINARY $tag")"

case ":$PATH:" in
  *":$dir:"*) info "Run: $BINARY" ;;
  *)
    warn "$dir is not on your PATH. Add this to your shell profile:"
    printf '\n    export PATH="%s:$PATH"\n\n' "$dir"
    ;;
esac
