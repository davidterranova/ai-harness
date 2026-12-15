#!/bin/sh
# install.sh [--claude] [--prefix DIR] VERSION installs a harness release on this machine: a
# runner (in an Actions job) or a laptop. It is a release asset, fetched and run on its own, so it
# sources nothing from this repository. Needs sh, curl, tar and sha256sum or shasum.
#
#   VERSION     the release, vMAJOR.MINOR.PATCH.
#   --prefix    where to install: <DIR>/ai-harness/<VERSION>/. Default: $RUNNER_TOOL_CACHE when set
#               (the runner's cache, kept between jobs), else ${XDG_DATA_HOME:-$HOME/.local/share}.
#   --claude    also install the Claude Code CLI at the version the release pins (cli.version of
#               its claude.yaml) with the official installer, and set the two variables the runner
#               image sets: DISABLE_AUTOUPDATER=1 and CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1.
#
# It downloads harness_<VERSION>_<os>_<arch>.tar.gz and harness_<VERSION>_checksums.txt from
# ${HARNESS_DOWNLOAD_URL:-<the public release URL>}/<VERSION>/ (a mirror keeps that layout).
#   - HARNESS_SHA256SUMS, when set, is the SHA-256 of the checksum file. A file that differs is
#     refused, so a host that serves a changed release is caught (the checksum file alone comes
#     from the same host as the archive). Onboarding writes it into the generated workflows.
#   - The archive must match its line of the checksum file.
#   - It is unpacked in a temporary directory beside the final one and moved into place in one
#     step, only once it has been checked and reports VERSION. A failure leaves no install behind.
#
# An install already in <prefix>/ai-harness/<VERSION>/ whose bin/harness reports VERSION is reused:
# nothing is downloaded. The checksum file of the install is kept in it, so with HARNESS_SHA256SUMS
# set an install is reused only when that file matches the pin, and is otherwise replaced by one
# that does, or the run fails. A reuse never trusts more than the run that made the install did.
#
# In a job (GITHUB_PATH and GITHUB_ENV set) it appends bin/ to GITHUB_PATH and HARNESS_HOME to
# GITHUB_ENV. Elsewhere it prints the lines to put in a shell profile on stdout (eval "$(...)"
# works), and the log goes to stderr.
#
# HARNESS_DOWNLOAD_TOKEN, when set, is a read-only token of the release host, for a host that
# requires sign-in. It is sent as "Authorization: token <value>" on the downloads from the release
# URL (the checksum file and the archive) and on no other request: not to the Claude installer, which
# is another host, and the Claude installer's process does not get it either. It goes to curl in a
# config read from stdin, so it is on no command line (ps shows those), and it is never printed.
#
# Environment: HARNESS_DOWNLOAD_URL, HARNESS_DOWNLOAD_TOKEN, HARNESS_SHA256SUMS, RUNNER_TOOL_CACHE,
# XDG_DATA_HOME, and for --claude HARNESS_CLAUDE_INSTALLER_URL (default https://claude.ai/install.sh).
set -eu

log() { echo "install: $*" >&2; }
die() { echo "install: $*" >&2; exit 1; }
usage() { die "usage: install.sh [--claude] [--prefix DIR] VERSION"; }

claude=0
prefix=
version=
while [ $# -gt 0 ]; do
  case $1 in
    --claude) claude=1 ;;
    --prefix) [ $# -ge 2 ] || usage; prefix=$2; shift ;;
    --prefix=*) prefix=${1#--prefix=} ;;
    -*) usage ;;
    *) [ -z "$version" ] || usage; version=$1 ;;
  esac
  shift
done
[ -n "$version" ] || usage
printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$' ||
  die "version \"$version\" is not of the form vMAJOR.MINOR.PATCH"

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) die "unsupported operating system $(uname -s): releases are built for Linux and macOS" ;;
esac
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "unsupported architecture $(uname -m): releases are built for amd64 and arm64" ;;
esac

# sha256 FILE prints the SHA-256 of a file, in lower case hex.
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{ print tolower($1) }'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{ print tolower($1) }'
  else
    die "neither sha256sum nor shasum is installed"
  fi
}

# The download token stays in a shell variable that is not exported: no child process gets it.
token=${HARNESS_DOWNLOAD_TOKEN:-}
unset HARNESS_DOWNLOAD_TOKEN
case $token in
  *[!A-Za-z0-9._~+/=-]*) die "HARNESS_DOWNLOAD_TOKEN has a character a token does not (it would not be a safe header value): check the secret" ;;
esac

# fetch URL FILE downloads a file, naming it when that fails.
fetch() {
  curl -fsSL --retry 3 -o "$2" "$1" || die "download $1 failed"
}

# fetch_release URL FILE is fetch for the release host: with a token, it sends the Authorization
# header. A redirect to another host does not carry it (curl drops it unless --location-trusted).
fetch_release() {
  if [ -z "$token" ]; then
    fetch "$1" "$2"
  else
    printf 'header = "Authorization: token %s"\n' "$token" |
      curl -fsSL --retry 3 -K - -o "$2" "$1" || die "download $1 failed"
  fi
}

# reports DIR says whether DIR holds an install whose harness reports VERSION.
reports() {
  [ -x "$1/bin/harness" ] && [ "$(HARNESS_HOME="$1/harness" "$1/bin/harness" version 2>/dev/null)" = "$version" ]
}

# pinned FILE succeeds when no HARNESS_SHA256SUMS is set, or FILE has that digest.
pinned() {
  [ -z "${HARNESS_SHA256SUMS:-}" ] || [ "$(sha256 "$1")" = "$(printf '%s' "$HARNESS_SHA256SUMS" | tr 'A-F' 'a-f')" ]
}

# add_path DIR and set_env NAME VALUE tell the rest of the job, or print for a shell profile.
add_path() {
  if [ -n "${GITHUB_PATH:-}" ]; then echo "$1" >> "$GITHUB_PATH"; else echo "export PATH=\"$1:\$PATH\""; fi
}
set_env() {
  if [ -n "${GITHUB_ENV:-}" ]; then echo "$1=$2" >> "$GITHUB_ENV"; else echo "export $1=\"$2\""; fi
}

if [ -z "$prefix" ]; then
  prefix=${RUNNER_TOOL_CACHE:-${XDG_DATA_HOME:-${HOME:?HOME is not set: pass --prefix}/.local/share}}
fi
mkdir -p "$prefix/ai-harness" || die "cannot create $prefix/ai-harness"
root=$(cd "$prefix/ai-harness" && pwd)
dest=$root/$version
name=harness_${version}_${os}_${arch}
archive=$name.tar.gz
sums=harness_${version}_checksums.txt
base=${HARNESS_DOWNLOAD_URL:-https://git.cbx95.kitesize.fr/homelab/ai-harness/releases/download}
base=${base%/}

tmp=$(mktemp -d)
stage=
trap 'rm -rf "$tmp" ${stage:+"$stage"}' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

if reports "$dest" && [ -f "$dest/.checksums.txt" ] && pinned "$dest/.checksums.txt"; then
  log "reusing $dest"
else
  log "installing $version for $os/$arch into $dest"
  fetch_release "$base/$version/$sums" "$tmp/$sums"
  pinned "$tmp/$sums" || die "$sums does not match HARNESS_SHA256SUMS: refusing $base/$version/$sums"
  fetch_release "$base/$version/$archive" "$tmp/$archive"
  want=$(awk -v f="$archive" '$2 == f || $2 == "*" f { print tolower($1); exit }' "$tmp/$sums")
  [ -n "$want" ] || die "$sums has no line for $archive"
  [ "$(sha256 "$tmp/$archive")" = "$want" ] || die "$archive does not match its checksum in $sums"

  stage=$(mktemp -d "$root/.install.XXXXXX")
  tar -xzf "$tmp/$archive" -C "$stage" || die "unpack $archive failed"
  [ -x "$stage/$name/bin/harness" ] && [ -d "$stage/$name/harness" ] || die "$archive does not hold $name/bin/harness and $name/harness"
  reports "$stage/$name" || die "the harness in $archive does not report $version"
  cp "$tmp/$sums" "$stage/$name/.checksums.txt"

  rm -rf "$dest"
  mv "$stage/$name" "$dest" || die "cannot move the install into $dest"
  # Another job may have installed in between: mv then moved ours inside its directory.
  rm -rf "${dest:?}/$name"
  log "installed $dest"
fi

add_path "$dest/bin"
set_env HARNESS_HOME "$dest/harness"

if [ "$claude" = 1 ]; then
  cli=$(HARNESS_HOME="$dest/harness" "$dest/bin/harness" claude-version) || die "$version does not pin a Claude Code version (harness claude-version failed)"
  claude_now() { PATH="$HOME/.local/bin:$PATH" claude --version 2>/dev/null | awk '{ print $1; exit }'; }
  if [ "$(claude_now)" = "$cli" ]; then
    log "Claude Code $cli is already installed"
  else
    log "installing Claude Code $cli"
    command -v bash >/dev/null 2>&1 || die "bash is needed to run the Claude Code installer"
    installer=${HARNESS_CLAUDE_INSTALLER_URL:-https://claude.ai/install.sh}
    fetch "$installer" "$tmp/claude-install.sh"
    # The installer fails now and then on its CDN, as it does in the image build.
    for attempt in 1 2 3; do
      bash "$tmp/claude-install.sh" "$cli" >&2 && break
      [ "$attempt" -lt 3 ] || die "the Claude Code installer $installer failed for $cli"
      sleep "${HARNESS_RETRY_SLEEP:-5}"
    done
    [ "$(claude_now)" = "$cli" ] || die "claude does not report $cli after the installer ran"
  fi
  add_path "$HOME/.local/bin"
  set_env DISABLE_AUTOUPDATER 1
  set_env CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC 1
fi
