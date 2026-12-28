#!/usr/bin/env bash
# Only aggregate counts leave the private report directory.
set -euo pipefail
umask 077
fail() { echo "ci-kit prove: $1" >&2; exit 2; }
[[ ${PROVE_BASE:-} =~ ^[a-f0-9]{40}$ && ${PROVE_HEAD:-} =~ ^[a-f0-9]{40}$ ]] || fail "supply both full commit SHAs"
[[ ${PROVE_IMAGE:-} =~ ^sha256:[a-f0-9]{64}$ ]] || fail "supply a preloaded runtime image ID"
[[ -n ${PROVE_GATE:-} ]] || fail "supply a contract path"
flags=()
case "${PROVE_DISCOVER:-}" in
    false) flags+=(--recorded-only); scope=listed_calls ;;
    true) scope=contract+discovery ;;
    *) fail "discover must be true or false" ;;
esac

work=$(mktemp -d "${RUNNER_TEMP:?}/prove.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
code=0
"${PROVE_BIN:?}" prove --base "$PROVE_BASE" --head "$PROVE_HEAD" --sandbox "$PROVE_IMAGE" \
    --gate "$PROVE_GATE" "${flags[@]}" --json >"$work/report" 2>"$work/error" || code=$?
# Never print guest output, input values, replay tokens or untrusted paths.
jq -se --arg base "$PROVE_BASE" --arg head "$PROVE_HEAD" --arg gate "$PROVE_GATE" \
    --arg image "$PROVE_IMAGE" --arg scope "$scope" --argjson code "$code" '
    def count: type=="number" and .>=0 and .==floor;
    length==1 and (.[0] |
      .command=="prove" and .base==$base and .head==$head and
      .base_image==$image and .head_image==$image and
      .gate.path==$gate and .gate.scope==$scope and
      (.gate.blob|type=="string" and test("^[0-9a-f]{40}$")) and
      (.changes|type=="array") and (.compared|count) and (.gate.required|count and .>0) and
      (.gate.verified|count) and .gate.verified<=.gate.required and
      (.gate.cases|type=="array") and (.gate.cases|length)==.gate.required and
      (if $code==0 then
         .ok==true and .status=="unchanged" and .gate.status=="passed" and
         .changes==[] and .gate.required==.gate.verified and
         .compared>=.gate.verified and .sources.contract==.gate.verified and
         all(.gate.cases[]; .status=="unchanged")
       elif $code==1 then .ok==false and .gate.status=="blocked" and (.changes|length)>0
       elif $code==2 then .ok==false and .gate.status=="incomplete" and .changes==[]
       else false end))' "$work/report" >/dev/null 2>&1 || fail "no valid gate report. Check the installed binary, commits, base contract and local image"
jq -r '"status=\(.gate.status)","verified=\(.gate.verified)","changes=\(.changes|length)"' "$work/report" >>"$GITHUB_OUTPUT"
jq -r '"Prove **\(.gate.status)** · \(.gate.verified)/\(.gate.required) required calls verified · \(.changes|length) changes · \(.compared) calls compared"' "$work/report" >>"$GITHUB_STEP_SUMMARY"
exit "$code"
