#!/usr/bin/env bash
# #140 measurement harness: one run against one arm.
#
#   ./run.sh <after|before> <label> [task]
#
# task: "once" (default) asks for a value the dossier states; "twice" asks for a
# value whose selection rule lives in a second file, so the dossier has to be
# consulted again after the rule is read. Arms differ only in the binary.
set -euo pipefail

ws="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
arm=${1:?usage: run.sh <after|before> <label> [once|twice]}
label=${2:-r1}
task=${3:-once}
neo="$ws/bin-$arm"
fixture="$ws/fixture"
prompt='In this directory, find the effective service port. Read the dossier that states it, then report the file, the line number, and the value. Re-open the source of your answer to confirm the line number before you finish.'
if [ "$task" = twice ]; then
  fixture="$ws/fixture-twice"
  prompt='Read key.md first and follow it. Report the service port as a three-digit number, and name the files and lines you used.'
fi

[ -x "$neo" ] || { echo "missing $neo; run ./build.sh first" >&2; exit 1; }

base="$ws/runs/$arm.$task.$label"
work="$ws/work-$arm-$task-$label"
rm -rf "$work" "$base".*
mkdir -p "$work" "$ws/runs"
cp -r "$fixture/." "$work/"

code=0
( cd "$work" && NEO_LOG="$base.log" NEO_REPEAT_READ_NOTICE="${NEO_REPEAT_READ_NOTICE:-0}" "$neo" run --json --effort "${EFFORT:-low}" --timeout "${TIMEOUT:-6m}" "$prompt" >"$base.json" 2>"$base.err" ) || code=$?
echo "$code" >"$base.exit"
"$ws/reduce.sh" "$base" "$arm" >"$base.summary.json"
jq -r --arg arm "$arm" --arg label "$label" --arg task "$task" '[ $arm, $task, $label,
  (.ok|tostring), (.requests|tostring), (.tool_result_bytes|tostring),
  (.max_tool_result_bytes|tostring), (.input_tokens|tostring),
  (.cache_read_tokens|tostring), (.output_tokens|tostring),
  (.read_calls|tostring), (.body_reads|tostring), (.notice_reads|tostring) ] | @tsv' "$base.summary.json"
