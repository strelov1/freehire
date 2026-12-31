#!/bin/sh
# Rehearses a blue-green SearchDB upgrade on disposable data: the recovery tests,
# the A -> B -> A scenario and the race cases of cmd/search-drain.
# SEARCHDB_COVERPROFILE=/absolute/new.out also writes the coverage of its processes.
# See docs/agents/workers/searchdb.md#rehearsing.
set -eu
: "${FREEHIRE_NATIVE_BIN:?set it to the absolute path of the SearchDB service under test}"
profile=${SEARCHDB_COVERPROFILE:-}
if [ -n "$profile" ]; then
	# A new file only, so that a failed run cannot leave an older report under the name.
	case $profile in
	/*[!/]) dir=$(dirname "$profile") ;;
	*) dir= ;;
	esac
	if [ -z "$dir" ] || [ ! -d "$dir" ] || [ ! -w "$dir" ] || [ -e "$profile" ] || [ -L "$profile" ]; then
		echo "SEARCHDB_COVERPROFILE: give the absolute path of a new file in a writable directory: $profile" >&2
		exit 1
	fi
fi
cd "$(dirname "$0")/.."
bin=$(mktemp -d)
part=
trap 'rm -rf "$bin"; [ -z "$part" ] || rm -f "$part"' EXIT
if [ -z "$profile" ]; then
	for cmd in search-rollout search-drain reindex; do
		sh scripts/heavy.sh go build -o "$bin/$cmd" "./cmd/$cmd"
	done
else
	# The scenarios run these as processes, which go test -cover does not see.
	sh scripts/heavy.sh go build -cover -covermode=atomic \
		-coverpkg='./cmd/search-drain,./cmd/search-rollout,./cmd/reindex,./internal/search/rollout,./internal/search/search,./internal/platform/pgerr' \
		-o "$bin/" ./cmd/search-rollout ./cmd/search-drain ./cmd/reindex
	mkdir "$bin/covdata"
	export GOCOVERDIR="$bin/covdata"
fi
FREEHIRE_ROLLOUT_BIN="$bin/search-rollout" FREEHIRE_DRAIN_BIN="$bin/search-drain" FREEHIRE_REINDEX_BIN="$bin/reindex" \
	sh scripts/heavy.sh go test -count=1 -tags=integration -v -timeout "${SEARCHDB_REHEARSAL_TIMEOUT:-30m}" \
	-run SearchDB ./cmd/search-drain
if [ -n "$profile" ]; then
	# Written beside the target and linked into place: an empty or half-written
	# report never gets the name, and ln overwrites nothing.
	part=$(mktemp "$profile.XXXXXX")
	sh scripts/heavy.sh go tool covdata textfmt -i="$bin/covdata" -o="$part"
	# covdata succeeds on no data at all, leaving an empty file.
	if ! awk 'NR > 1 && $NF > 0 { ran = 1 } END { exit !ran }' "$part"; then
		echo "no coverage collected, $profile not written" >&2
		exit 1
	fi
	ln "$part" "$profile"
	echo "coverage written to $profile"
fi
