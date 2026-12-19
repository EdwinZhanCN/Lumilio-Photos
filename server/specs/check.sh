#!/bin/sh
# Model-checks the TLA+ specifications with TLC and compares every verdict with
# verdicts.tsv: a `pass` configuration must check with no error, a `fail`
# configuration must report a violated invariant or property.
#
#   TLC_JAR=/path/to/tla2tools.jar sh specs/check.sh [model ...]
#
# With no model named, every row runs. Exit 0 when every verdict is the
# expected one, 1 when one is not, 2 when a run gave no verdict at all (a
# parse error, a crash). TLC_TIMEOUT bounds one run in seconds (default 1500).
# TLC's working files go to a temporary directory, never into this tree.
set -u
cd "$(dirname "$0")" || exit 2
: "${TLC_JAR:?set TLC_JAR to tla2tools.jar}"
timeout_s=${TLC_TIMEOUT:-1500}
# timeout(1) bounds a run where it exists (GNU coreutils); elsewhere a run is
# unbounded.
bound=""
command -v timeout >/dev/null 2>&1 && bound="timeout $timeout_s"
meta=$(mktemp -d) || exit 2
trap 'rm -rf "$meta"' EXIT
# TLC unpacks its standard modules into java.io.tmpdir and deletes them when
# it exits; a private one keeps concurrent runs from breaking each other.
JAVA_TOOL_OPTIONS="${JAVA_TOOL_OPTIONS:-} -Djava.io.tmpdir=$meta"
export JAVA_TOOL_OPTIONS

selected() {
	[ $# -eq 0 ] && return 0
	model=$1
	shift
	for want in "$@"; do [ "$want" = "$model" ] && return 0; done
	return 1
}

bad=0
runs=0
# The fields are tab-separated; a line starting with # is a comment.
tab=$(printf '\t')
while IFS="$tab" read -r model config module expect; do
	case $model in '#'* | '') continue ;; esac
	selected "$model" "$@" || continue
	runs=$((runs + 1))
	out="$meta/$model.$config.out"
	echo "$model/$config.cfg ($module.tla): $expect expected"
	# stdin is the table being read: TLC gets /dev/null.
	(cd "$model" && $bound java -XX:+UseParallelGC -cp "$TLC_JAR" tlc2.TLC \
		-workers auto -noGenerateSpecTE -metadir "$meta/$model.$config" \
		-config "$config.cfg" "$module.tla") </dev/null >"$out" 2>&1
	if grep -q '^Model checking completed. No error has been found.' "$out"; then
		got=pass
	elif grep -Eq '^Error: (Invariant .* is violated|Action property .* is violated|Temporal propert(y|ies) .* (was|were|is|are) violated)' "$out"; then
		got=fail
	else
		got=none
	fi
	grep -E '^Error: (Invariant|Action property|Temporal propert)|^[0-9]+ states generated' "$out" | sort -u | sed 's/^/    /'
	if [ "$got" = none ]; then
		echo "    NO VERDICT; the end of TLC's output:"
		tail -n 15 "$out" | sed 's/^/      /'
		[ "$bad" -eq 0 ] && bad=2
	elif [ "$got" != "$expect" ]; then
		echo "    UNEXPECTED: TLC's verdict is $got"
		bad=1
	fi
done <verdicts.tsv

if [ "$runs" -eq 0 ]; then
	echo "no configuration of $* in verdicts.tsv" >&2
	exit 2
fi
echo "$runs runs"
exit $bad
