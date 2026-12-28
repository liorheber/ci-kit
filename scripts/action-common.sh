#!/usr/bin/env bash
# Shared bash helpers for ci-kit composite GitHub Actions.
# Uses only standard bash builtins for Linux, macOS, and Windows Git Bash compatibility.

ci_kit_require_bool() {
  local name="$1"
  local value="$2"
  case "$value" in
    true|false) return 0 ;;
    *)
      printf '%s must be true or false, got %q\n' "$name" "$value" >&2
      exit 2
      ;;
  esac
}

ci_kit_supports_summary() {
  local bin="$1"
  local subcommand="$2"
  local help_out
  local pattern='(^|[[:space:]])--?summary($|[[:space:]=,])'

  if [[ -z "$bin" || -z "$subcommand" ]]; then
    return 1
  fi
  help_out=$("$bin" "$subcommand" --help 2>&1) || true
  [[ "$help_out" =~ $pattern ]]
}

ci_kit_append_summary() {
  local bin="$1"
  local subcommand="$2"
  if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]] && ci_kit_supports_summary "$bin" "$subcommand"; then
    args+=(--summary)
  fi
}

ci_kit_append_head() {
  local input_head="$1"
  local pr_head_sha="${2:-}"
  if [[ -n "$input_head" ]]; then
    args+=(--head "$input_head")
  elif [[ -n "$pr_head_sha" ]]; then
    args+=(--head "$pr_head_sha")
  fi
}
