#!/bin/sh
# package.sh TAG OUTDIR builds the archives of a release into OUTDIR, from the current commit:
#   harness_<TAG>_<os>_<arch>.tar.gz     one per target, holding
#       harness_<TAG>_<os>_<arch>/bin/harness     a static binary (same flags as image/Dockerfile)
#       harness_<TAG>_<os>_<arch>/harness/        the catalog and agents of the commit, and
#                                                 releases.md, a copy of docs/releases.md, which
#                                                 `harness upgrade` reads the release notes from
#   install.sh                           release/install.sh, a copy: runners and laptops fetch it
#                                        from the release page to install an archive
#   harness_<TAG>_checksums.txt          the SHA-256 of each archive and of install.sh, as
#                                        `sha256sum -c` reads it
# The binary is in bin/ because it looks for `harness` relative to the working directory, and a
# file cannot sit next to a directory of that name: run bin/harness from the top directory and it
# finds the catalog. TARGETS ("os/arch ...") overrides the targets, for a local run.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: package.sh TAG OUTDIR}
out=${2:?usage: package.sh TAG OUTDIR}
targets=${TARGETS:-$(release_targets)}

mkdir -p "$out"
out=$(cd "$out" && pwd)
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

for target in $targets; do
  os=${target%/*}
  arch=${target#*/}
  name="harness_${tag}_${os}_${arch}"
  mkdir -p "$stage/$name/bin"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$stage/$name/bin/harness" ./cmd/harness
  cp -R harness "$stage/$name/harness"
  cp docs/releases.md "$stage/$name/harness/releases.md"
  tar -C "$stage" -czf "$out/$name.tar.gz" "$name"
  log "built $name.tar.gz"
done

cp "$(dirname "$0")/install.sh" "$out/install.sh"

sums="harness_${tag}_checksums.txt"
(
  cd "$out"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "harness_${tag}_"*.tar.gz install.sh
  else
    shasum -a 256 "harness_${tag}_"*.tar.gz install.sh
  fi > "$sums"
)
while read -r sum file; do
  log "$file sha256 $sum"
done < "$out/$sums"
