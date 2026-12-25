#!/bin/sh
# The clean copy of a checkout the real-CLI tests and `make in-image` work on (#612): its tracked files
# only, with their working-tree content, so no untracked local file changes an outcome.
#
#   clean-copy.sh archive <checkout>  writes a tar of the tracked files on standard output. A new file
#                                     counts once `git add` has added it; a deleted one is left out. It
#                                     writes nothing in the checkout or its .git.
#   clean-copy.sh commit <dir>        makes the extracted directory a git repository with one commit that
#                                     holds every file, ignored ones included.
set -eu

# A caller's GIT_DIR, GIT_INDEX_FILE and the like (a git hook sets them) must not redirect git here.
# shellcheck disable=SC2046 # one name per word
unset $(git rev-parse --local-env-vars)

archive() {
	cd "$1"
	cd "$(git rev-parse --show-toplevel)"
	objects=$(cd "$(git rev-parse --git-path objects)" && pwd -P)
	index=$(git rev-parse --git-path index)
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM
	# The working-tree content is staged in a copy of the index, and its objects go to a directory of
	# their own, which reads the checkout's as an alternate.
	cp "$index" "$tmp/index"
	mkdir -p "$tmp/objects/info"
	printf '%s\n' "$objects" >"$tmp/objects/info/alternates"
	export GIT_INDEX_FILE="$tmp/index" GIT_OBJECT_DIRECTORY="$tmp/objects"
	git -c core.splitIndex=false -c core.fsmonitor=false add -u
	tree=$(git write-tree)
	git archive --format=tar "$tree"
}

commit() {
	cd "$1"
	if [ -e .git ]; then
		echo "clean-copy.sh: $1 is a git repository already" >&2
		exit 1
	fi
	# Nothing of the user's git configuration: no signing, no hook, no template, no global ignore file.
	export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
	export GIT_AUTHOR_NAME=clean-copy GIT_AUTHOR_EMAIL=clean-copy@example.invalid
	export GIT_COMMITTER_NAME=clean-copy GIT_COMMITTER_EMAIL=clean-copy@example.invalid
	# The random part lets a test tell that an agent read the subject, not guessed it.
	id=$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
	git init --quiet --template= --initial-branch=main
	git add --all --force
	git -c maintenance.auto=false commit --quiet --allow-empty -m "clean copy $id"
}

case "${1:-}:$#" in
archive:2) archive "$2" ;;
commit:2) commit "$2" ;;
*)
	echo "usage: clean-copy.sh archive <checkout> | commit <dir>" >&2
	exit 2
	;;
esac
