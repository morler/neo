#!/usr/bin/env bash
# Reduce one recorded run to the figures #140 asks for. No network, no model.
# Inputs: a run base path with .json, .exit, .log alongside it.
set -euo pipefail

base=${1:?usage: reduce.sh <base>}
arm=${2:-}

run_json='{}'
[ -f "$base.json" ] && run_json="$(jq -c . "$base.json" 2>/dev/null || echo '{}')"
exit_code=0
[ -f "$base.exit" ] && exit_code="$(cat "$base.exit")"

# Each script call is one tool result, and the log records that result's byte
# count. A whole read of the 13 KB dossier produces a result above 8 KB; the
# notice and the small decoy reads stay below 1 KB. Classification is by the
# result the model actually received, never by the text of its answer.
log_json='{"tool_result_bytes":0,"max_tool_result_bytes":0,"requests_logged":0,"read_calls":0,"body_reads":0,"notice_reads":0,"results":[]}'
if [ -f "$base.log" ] && [ -s "$base.log" ]; then
  log_json="$(jq -s '
    ([ .[] | select(.msg=="script sub-call" and .name=="read_file" and .done==true) ] | length) as $reads |
    ([ .[] | select(.msg=="tool result") | (.output.bytes // 0) ]) as $bytes |
    {
      tool_result_bytes: ($bytes | add // 0),
      max_tool_result_bytes: ($bytes | max // 0),
      requests_logged: ([ .[] | select(.msg=="provider request") ] | length),
      read_calls: $reads,
      body_reads: ([ $bytes[] | select(. > 8000) ] | length),
      notice_reads: ([ $bytes[] | select(. > 150 and . < 420) ] | length),
      results: $bytes
    }' "$base.log" 2>/dev/null || echo '{}')"
fi

jq -n --argjson run "$run_json" --argjson log "$log_json" \
  --arg arm "$arm" --argjson exit "$exit_code" \
  '$run as $r | $log as $l | {
    arm: $arm, exit: $exit, ok: ($exit == 0),
    requests: ($r.requests // $l.requests_logged),
    tool_result_bytes: $l.tool_result_bytes,
    max_tool_result_bytes: $l.max_tool_result_bytes,
    final_bytes: (($r.output // "") | length),
    input_tokens: ($r.usage.input_tokens // 0),
    cache_read_tokens: ($r.usage.cache_read_tokens // 0),
    output_tokens: ($r.usage.output_tokens // 0),
    read_calls: $l.read_calls,
    body_reads: $l.body_reads,
    notice_reads: $l.notice_reads,
    results: $l.results
  }'
