#!/bin/sh
# Mutation testing with gremlins (https://github.com/go-gremlins/gremlins) over packages
# that carry the product's pure logic. gremlins mutates a copy, never the working tree.
#
#   scripts/mutation.sh                              the packages in DEFAULT_PKGS below
#   scripts/mutation.sh ./internal/dict/normalize    one or more packages
#
# Writes one JSON per package and a Markdown report (a score row per package, then every
# surviving mutant as file:line) into $MUTATION_DIR (default mutation/, gitignored), and
# prints the report. Needs gremlins and jq on PATH. The exit status is non-zero only when a
# package could not be analysed: a low score is a finding, not a failure.
set -eu

# Unit tests only, no Docker, about a minute each. gremlins runs a package's tests once per
# mutant, so keep a package here only while its tests stay fast.
DEFAULT_PKGS="./internal/candidate/cvmatch ./internal/dict/normalize ./internal/search/searchintent ./internal/job/jobhash"

out=${MUTATION_DIR:-mutation}
# shellcheck disable=SC2086 # DEFAULT_PKGS is a list of paths without spaces
[ "$#" -gt 0 ] || set -- $DEFAULT_PKGS
mkdir -p "$out"
report="$out/report.md"
survivors="$out/survivors.md"

{
  echo "## Mutation testing"
  echo
  echo "| Package | Efficacy | Killed | Lived | Timed out | Not covered | Seconds |"
  echo "|---|---|---|---|---|---|---|"
} > "$report"
: > "$survivors"
failed=0

for pkg in "$@"; do
  pkg=${pkg#./}
  json="$out/$(echo "$pkg" | tr / -).json"
  rm -f "$json"
  # Through heavy.sh so a local run queues behind other checkouts; CI runs it directly.
  # No threshold is set, so a non-zero exit is an analysis failure (for example exit 19, no
  # mutant got a verdict: all timed out or errored), not a low score. Keep the report it
  # wrote, but fail the run.
  if ! sh scripts/heavy.sh gremlins unleash "./$pkg" -o "$json"; then
    echo "gremlins failed on $pkg" >&2
    failed=1
  fi
  if [ ! -s "$json" ]; then
    echo "| \`$pkg\` | no result | | | | | |" >> "$report"
    failed=1
    continue
  fi
  jq -r --arg pkg "$pkg" '
    [.files[].mutations[].status] as $s
    | def n(x): [$s[] | select(. == x)] | length;
      "| `\($pkg)` | \(.test_efficacy * 100 | round / 100)% | \(n("KILLED")) | \(n("LIVED")) | \(n("TIMED OUT")) | \(n("NOT COVERED")) | \(.elapsed_time | round) |"
  ' "$json" >> "$report"
  jq -r --arg pkg "$pkg" '
    [.files[] | .file_name as $f | .mutations[]
      | select(.status == "LIVED" or .status == "NOT COVERED")
      | {f: $f, line, type, status}]
    | if length == 0 then empty else
        "\n<details><summary><code>\($pkg)</code>: \(length) surviving</summary>\n\n```",
        (sort_by(.f, .line)[] | "\($pkg)/\(.f):\(.line)  \(.type)  \(.status)"),
        "```\n\n</details>"
      end
  ' "$json" >> "$survivors"
done

{
  echo
  echo "Efficacy = killed / (killed + lived): the share of code changes a test noticed."
  echo "A surviving mutant is a change no test caught; NOT COVERED means no test runs the line."
  cat "$survivors"
} >> "$report"
rm -f "$survivors"

cat "$report"
exit "$failed"
