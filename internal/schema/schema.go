package schema

import (
	"encoding/json"
	"flag"
	"fmt"
	"sort"
)

type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Doc  string `json:"doc"`
}

type Flag struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Default any    `json:"default"`
	Doc     string `json:"doc"`
}

func (c *CommandSchema) DescribeFlags(fs *flag.FlagSet) {
	fs.VisitAll(func(f *flag.Flag) {
		getter, ok := f.Value.(flag.Getter)
		if !ok {
			return
		}
		v := getter.Get()
		typ := "string"
		switch v.(type) {
		case int, int64:
			typ = "integer"
		case float64:
			typ = "number"
		case bool:
			typ = "boolean"
		}
		c.Flags = append(c.Flags, Flag{Name: "--" + f.Name, Type: typ, Default: v, Doc: f.Usage})
	})
}

type CommandSchema struct {
	Flags     []Flag            `json:"flags,omitempty"`
	Docs      string            `json:"docs,omitempty"`
	Example   string            `json:"example,omitempty"`
	AliasFor  string            `json:"alias_for,omitempty"`
	Command   string            `json:"command"`
	ExitCodes map[string]string `json:"exit_codes"`
	Fields    []Field           `json:"fields"`
}

func For(command string) (any, error) {
	all := All()
	if command == "" {
		return all, nil
	}
	schema, ok := all[command]
	if !ok {
		return nil, fmt.Errorf("unknown command %q; use prove, test-check, visual-diff, license, lint (alias jev-lint), pr-brief, release, ci-doctor, init, version, or schema", command)
	}
	return schema, nil
}

func All() map[string]CommandSchema {
	exits := map[string]string{
		"0": "pass",
		"1": "findings or visual diff exceeded threshold",
		"2": "invalid config or runtime error",
	}
	review := Field{Name: "analysis", Type: "object", Doc: "optional advisory review, llm and decision providers, review_score (0–1), advice (focus, rationale, verification), skipped reason or provider errors"}
	return map[string]CommandSchema{
		"license": {
			Command: "license", Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/license.md", Example: "ci-kit license --json --offline",
			ExitCodes: map[string]string{"0": "no blocking findings, review status may still need attention", "1": "blocked dependency or strict review", "2": "invalid arguments, policy, inventory or output error"},
			Fields: []Field{
				{"command", "string", "license"},
				{"ok", "boolean", "whether the CI gate passed, not legal clearance"},
				{"status", "string", "passed, blocked or review"},
				{"config", "string", "policy path when present"},
				{"policy_configured", "boolean", "at least one approval, denial, requirement or obligation is configured"},
				{"strict", "boolean", "true for --strict or license.unknown set to fail"},
				{"base", "string", "optional resolved base commit compared with working tree"},
				{"manifests", "string[]", "Go and npm input paths"},
				{"gaps", "string[]", "inventory coverage limitations requiring review"},
				{"summary", "object", "total before base filtering, checked, allowed, blocked, review and warnings"},
				{"dependencies", "object[]", "name, version, ecosystem, manifest, installation path, direct, optional via, license, source and issue"},
				{"dependencies[].change", "object", "with --base, kind (added, replaced, version, metadata or evidence) and optional previous_version and previous_license from the base manifest"},
				{"dependencies[].status", "string", "allowed, blocked or review. See reasons, obligations and warnings"},
				{"dependencies[].checks", "object[]", "Jev requirement and result (satisfied, violated, uncertain or required, not_required for obligations), optional confidence, evidence excerpt and source line"},
				{"decision", "object", "planned distinct requests before limits (including offline), provider, model, requests, reused evaluations, errors and optional skip_reason"},
				{"notices", "object", "optional draft path and included and missing counts"},
			},
		},
		"test-check": {
			Command: "test-check", Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/test-check.md", Example: "ci-kit test-check --json --base origin/main",
			ExitCodes: map[string]string{"0": "checked, or nothing to check. Findings stay advisory without --strict", "1": "strict finding", "2": "invalid arguments, setup failure, or no selected test ran on the new code"},
			Fields: []Field{
				{"command", "string", "test-check"},
				{"ok", "boolean", "false for error status and for strict findings"},
				{"status", "string", "confirmed (every test fails before and passes after), review (passed before, flaky or failing), inconclusive (some tests could not be compared), no_tests, preview or error"},
				{"config", "string", "policy path when present"},
				{"base", "string", "old code, the commit where the change branched off"},
				{"head", "string", "commit with the new tests and code"},
				{"strict", "boolean", "true for --strict or test_check.strict"},
				{"repeat", "integer", "planned runs on the new code"},
				{"summary", "object", "tests, fails_before, passes_before, accepted, flaky, fails_after, not_comparable, skipped and not_run"},
				{"tests", "object[]", "id, path, name, line, change (added, edited or unchanged with --test), runner, optional reason, and allowed for a test-check: allow comment"},
				{"tests[].verdict", "string", "fails_before, passes_before, accepted, flaky, fails_after, not_comparable, skipped or not_run. Absent in a preview"},
				{"tests[].before", "object", "old code result (pass, fail, error, skip or none), runs, passed, failed and optional message"},
				{"tests[].after", "object", "new code result (pass, fail, mixed, partial, skip or none), runs, passed, failed and optional message"},
				{"tests[].replay", "string", "command that repeats this test alone"},
				{"skipped_files", "object[]", "changed test files with no supported runner, path and reason"},
				{"support_files", "string[]", "changed helpers, fixtures and snapshots copied onto the old code"},
				{"runs", "object[]", "side (new, old or planned), runner, dir, command, tests, seconds, exit_code and optional problem"},
				{"notes", "string[]", "limits of this run, such as changed dependencies or uncommitted tests"},
			},
		},
		"prove": {
			Command: "prove", Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/prove.md", Example: "ci-kit prove --dry-run --json --base origin/main",
			ExitCodes: map[string]string{"0": "preview, no applicable files or no observed changes", "1": "confirmed differences (check skips and timeout)", "2": "invalid arguments, incomplete comparison or runtime failure"},
			Fields: []Field{
				{"command", "string", "prove"}, {"ok", "boolean", "true for successful preview, no applicable files or unchanged results"},
				{"base", "string", "old commit SHA"}, {"head", "string", "new commit SHA"},
				{"status", "string", "preview, no_targets, unchanged, changed, inconclusive, partial or timeout"},
				{"edits", "object[]", "edit hunk path, base_start, base_count, head_start, head_count using Git line numbering"},
				{"files", "string[]", "candidate changed files"}, {"targets", "integer", "function count"},
				{"exercised", "integer", "targets with at least one usable comparison"},
				{"gate", "object", "optional base contract path, blob, scope (listed_calls or contract+discovery), status (preview, passed, blocked, incomplete), required, verified and cases"},
				{"gate.cases", "object[]", "base JSONL line, path, function, status (pending, unchanged, changed or incomplete) and optional reason, replay, expected and actual base outcome"},
				{"coverage[].rejections", "object", "counts by base rejection category for skipped speculative calls, excluding error text"},
				{"coverage[].obstacles", "object", "counts of base rejections, timeouts, invalid fixtures and unsupported outcomes, including Go receiver, argument, snapshot and result failures"},
				{"coverage", "object[]", "per-target path, function, unique inputs, compared pairs, optional ai_compared, confirmed changes and optional Go entered_via caller evidence"},
				{"base_image", "string", "pinned local image ID for the base and recorder, if sandboxed"},
				{"head_image", "string", "pinned local image ID for the head, if sandboxed"},
				{"base_project", "object", "preview of committed base manifests, lockfiles, source roots and possible recording workloads"},
				{"head_project", "object", "preview of committed head project layout and workload paths"},
				{"input_checks", "object[]", "advisory dry-run checks of supplied paths and identifier spellings on both commits"},
				{"reductions", "object[]", "optional shorter inputs with zero-based change_index and replay for the same two outcomes"},
				{"exploration", "object", "optional attempts, compared and changes from offline input exploration"},
				{"decisions", "object", "optional advisory reviews, zero-based change_index and separate reachability, observability, contract risk and description scores"},
				{"ai", "object", "optional input selection provider, model, eligible_targets and exercised_targets"},
				{"ai.status", "string", "complete, no_eligible_targets, no_new_comparisons, context_excluded, budget, selection_timeout, provider_failed, agent_failed, invalid_action or invalid_input"},
				{"ai.agent", "string", "fx when requested with --ai --agent fx"},
				{"ai.stop_reason", "string", "optional end of investigation reason (round_limit, input_limit, agent_stopped or changes_confirmed)"},
				{"ai.rounds", "object[]", "per-round proposed, rejected, duplicates, limited, accepted, compared and changes counts, selection_ms and duration_ms"},
				{"ai.rounds[].configured", "integer", "additional calls using locally inferred setup, when any"},
				{"ai.rounds[].issue", "string", "fx planner issue (invalid_action, invalid_input or no_comparison), eligible for correction within remaining rounds"},
				{"ai.rounds[].strategy", "string", "fx action when selected (boundary, guard, caller, sequence, fixture, combination, inspect or stop)"},
				{"ai.rounds[].inspected_files", "integer", "edited files with additional static context collected for fx, when any"},
				{"ai.rounds[].feedback", "object[]", "fx outcomes in accepted proposal order, excluding additional configured calls"},
				{"ai.rounds[].feedback[].setup_step", "integer", "first failed setup or prior_args call, one-based, when known"},
				{"ai.rounds[].feedback[].rejection", "string", "base or setup rejection hint, one of type, domain, bounds, missing_key, attribute, missing_file, division, nil_pointer, returned_error, panic or other"},
				{"ai.rounds[].feedback[].status", "string", "same, changed, unconfirmed, base_rejected, base_prior_call_failed, head_prior_call_failed, js_timeout, invalid_fixture, unsupported, asymmetric_unsupported, go_argument, go_receiver, go_snapshot, go_result or go_stream"},
				{"ai.rounds[].feedback[].base", "integer[]", "edited lines observed on the base for this proposal, when available"},
				{"ai.rounds[].feedback[].head", "integer[]", "edited lines observed on the head for this proposal, when available"},
				{"line_coverage", "object[]", "edited lines reached in Python or, with --explore, JavaScript, with optional verified_caller path and function"},
				{"changes[].input", "object", "args, source and optional kwargs, prior_args, setup calls, typed fixtures, Python receiver, prepare and observe steps, or Python and JS/TS then operations"},
				{"compared", "integer", "usable input pairs"}, {"sources", "object", "comparisons by source (contract, recorded, chosen, proposed, test, generated, ai, replay)"},
				{"changes", "object[]", "path, function, input, before, after, replay, mentioned and optional evidence"},
				{"changes[].mentioned", "boolean|null", "possible literal match in PR text, null when unavailable"},
				{"skipped", "object[]", "path, function, count and reason for untested or unconfirmed calls and files"},
				{"proposals_loaded", "integer", "valid lines read from --proposals before deduplication, limits or baseline rejection"},
				{"saved_contract", "integer", "confirmed calls with base expectations written by --save-contract, when any"},
				{"saved_inputs", "integer", "calls written with --save-inputs, when any"},
				{"duration_ms", "integer", "wall time in milliseconds"},
			},
		},
		"release": {
			Command: "release", Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/release.md", Example: "ci-kit release --json --check",
			ExitCodes: map[string]string{"0": "preview or requested checks passed", "1": "--check or --draft blocked or empty", "2": "invalid configuration, Git or GitHub error"},
			Fields: []Field{
				{"command", "string", "release"}, {"ok", "boolean", "exit status success, see quality.ready for release readiness"},
				{"scope", "object", "base and head commit IDs, since ref, optional repo and PR"},
				{"audience", "string", "developers, customers or internal"}, {"tag", "string", "optional proposed version"},
				{"changes", "object[]", "one per first-parent commit or PR, including excluded changes, labels, note, source and migration"},
				{"changes[].evidence", "object[]", "path, line, sha and detail. Removed options point to the parent"},
				{"entries", "object[]", "section, text and all contributing commit IDs in sources"},
				{"review", "object[]", "advisory tasks with kind, impact, check and optional sha, source, url, declaration, named_in_note and suggested_copy. Never changes notes or readiness"},
				{"quality", "object", "ready, included, breaking, reverted, documented, with_evidence and blockers"},
				{"quality.blockers", "object[]", "sha, reason and fix. No notes also sets ready=false"},
				{"notes", "string", "release copy in Markdown. Inspect quality.ready before using"},
				{"analysis", "object", "optional model status and results by SHA, including proposed notes, scores and rejections"},
				{"memory", "object", "optional retained history and audience-specific corrections"},
				{"comment", "string", "optional PR preview comment status"},
				{"actions", "string[]", "completed GitHub operations"}, {"draft_url", "string", "optional GitHub draft URL"},
			},
		},
		"visual-diff": {
			Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/visual-diff.md", Example: "ci-kit visual-diff --json --dry-run --base origin/main",
			Command:   "visual-diff",
			ExitCodes: exits,
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true when every captured target is within threshold"},
				{Name: "command", Type: "string", Doc: "visual-diff"},
				{Name: "base", Type: "string", Doc: "resolved base SHA"},
				{Name: "head", Type: "string", Doc: "resolved head SHA"},
				{Name: "changed_files", Type: "string[]", Doc: "paths changed against base"},
				{Name: "changed_ui_files", Type: "string[]", Doc: "changed files matching UI globs"},
				{Name: "selected", Type: "object[]", Doc: "stories or URLs selected for capture"},
				{Name: "results", Type: "object[]", Doc: "per-target status, diff_pixels, mismatch_ratio, total_pixels, width, height, size_change, ignored_aa_pixels, region_count, regions, base_png, head_png, diff_png, focus_png"},
				{Name: "results[].regions", Type: "object[]", Doc: "largest changed regions with x, y, width, height, diff_pixels, position and optional shift (dx, dy)"},
				{Name: "results[].regions[].shift", Type: "object", Doc: "optional dx, dy translation in pixels for matched foreground content"},
				{Name: "threshold", Type: "number", Doc: "color distance threshold"},
				{Name: "max_diff_pixels", Type: "integer", Doc: "allowed pixel count"},
				{Name: "max_diff_ratio", Type: "number", Doc: "allowed changed fraction"},
				{Name: "include_aa", Type: "boolean", Doc: "count anti-aliasing differences"},
				{Name: "omitted_targets", Type: "integer", Doc: "targets omitted by the capture limit"},
				review,
				{Name: "failures", Type: "integer", Doc: "count of fail or error targets"},
				{Name: "errors", Type: "integer", Doc: "count of runtime capture or diff errors"},
				{Name: "output_dir", Type: "string", Doc: "directory of base/head/diff PNGs"},
			},
		},
		"lint": {
			Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/lint.md", Example: "ci-kit lint --json --offline --explain --base origin/main",
			Command: "lint", ExitCodes: exits, Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true when the configured policy passes"},
				{Name: "command", Type: "string", Doc: "lint"},
				{Name: "base", Type: "string", Doc: "resolved comparison base SHA"},
				{Name: "head", Type: "string", Doc: "resolved head SHA"},
				{Name: "config", Type: "string", Doc: "loaded config path, if any"},
				{Name: "valid", Type: "boolean", Doc: "with --validate-config, returns only ok, command, config and valid. Export the YAML schema with ci-kit schema config"},
				{Name: "changed_files", Type: "integer", Doc: "number of changed files before lint filters"},
				{Name: "ignored_files", Type: "integer", Doc: "changed files skipped by top-level ignore or file_types"},
				{Name: "deterministic_rules", Type: "integer", Doc: "number of loaded local checks"},
				{Name: "findings", Type: "object[]", Doc: "rule_id, severity, kind, file, line, message, evidence, remediation and optional url"},
				{Name: "errors", Type: "integer", Doc: "number of error findings"},
				{Name: "warnings", Type: "integer", Doc: "number of warning findings"},
				{Name: "decision", Type: "object", Doc: "provider, model, wire, rules (eligible count), requests, skipped, skip_reason (no_rules, out_of_scope, partial_diff, offline or missing_api_key), truncated and results with scores and weighted questions"},
				{Name: "trace", Type: "object[]", Doc: "with --explain, rule_id, kind, status, files, findings, selected_files (eligible model evidence count even offline), optional reason, witness and thresholds"},
				{Name: "comment", Type: "string", Doc: "GitHub comment status when requested"},
			},
		},
		"jev-lint": {
			AliasFor: "lint",
			Docs:     "https://github.com/liorheber/ci-kit/blob/main/docs/lint.md", Example: "ci-kit jev-lint --json --base origin/main",
			Command:   "jev-lint",
			ExitCodes: exits,
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true when there are no error findings"},
				{Name: "command", Type: "string", Doc: "jev-lint"},
				{Name: "config", Type: "string", Doc: "rules file that was loaded"},
				{Name: "findings", Type: "object[]", Doc: "rule_id, severity, file, line, message"},
				{Name: "errors", Type: "integer", Doc: "error finding count"},
				{Name: "warnings", Type: "integer", Doc: "warning finding count"},
				{Name: "jev_skipped", Type: "boolean", Doc: "true when System One rules were skipped"},
				{Name: "jev_skip_reason", Type: "string", Doc: "reason System One rules were skipped, when jev_skipped is true"},
				{Name: "jev_truncated", Type: "boolean", Doc: "true when the diff payload was truncated before Jev evaluation"},
				{Name: "jev_requests", Type: "integer", Doc: "number of decision requests"},
				{Name: "jev_provider", Type: "string", Doc: "typesafe, vercel, openai, anthropic or custom"},
				{Name: "jev_wire", Type: "string", Doc: "systemone, evaluate or structured"},
				{Name: "jev_model", Type: "string", Doc: "decision model id that answered"},
				{Name: "jev_results", Type: "object[]", Doc: "per-rule composite score plus question, weight, probability, invert, and value"},
			},
		},
		"pr-brief": {
			Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/pr-brief.md", Example: "ci-kit pr-brief --json --base origin/main",
			Command:   "pr-brief",
			ExitCodes: exits,
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true when the brief was produced"},
				{Name: "command", Type: "string", Doc: "pr-brief"},
				{Name: "base", Type: "string", Doc: "resolved comparison base SHA"},
				{Name: "head", Type: "string", Doc: "resolved head SHA"},
				{Name: "comment", Type: "string", Doc: "comment status when requested"},
				{Name: "brief.classification", Type: "string", Doc: "feature, bugfix, refactor, infra, migration, or docs"},
				{Name: "brief.issues", Type: "integer[]", Doc: "linked issue numbers"},
				{Name: "brief.blast_radius", Type: "object", Doc: "file counts, tags, importer_count, importers"},
				{Name: "brief.groups", Type: "object[]", Doc: "changed files grouped by module"},
				{Name: "brief.risks", Type: "string[]", Doc: "legacy path-based risk prompts"},
				{Name: "brief.checklist", Type: "string[]", Doc: "legacy checklist, use brief.review_plan for file evidence"},
				{Name: "brief.changes", Type: "object[]", Doc: "declarations with kind, change, name, path, sha, line, check and optional url, before, after, purpose"},
				{Name: "brief.dependencies", Type: "object[]", Doc: "package.json and go.mod declaration changes with the same fields as brief.changes"},
				{Name: "brief.changes_limited", Type: "boolean", Doc: "true when declaration or manifest limits were reached or a manifest could not be read"},
				{Name: "brief.review_plan", Type: "object[]", Doc: "ordered path, status, side, reason, check, lines_added, lines_removed, callers, tests and optional line, url, command, test_command, functions, test_status and nearby_test"},
				{Name: "brief.review_plan[].tests", Type: "object[]", Doc: "path, kind, status and optional line, url and assertion for a related test"},
				{Name: "brief.review_plan[].callers", Type: "object[]", Doc: "path, kind, status and optional line, url and matched Go selector symbol for each reference"},
				{Name: "brief.test_gaps", Type: "integer", Doc: "potential gaps in changed tests, not measured code coverage"},
				{Name: "brief.scan_limited", Type: "boolean", Doc: "true if the evidence scan was limited"},
				review,
				{Name: "analysis.advice.target", Type: "integer", Doc: "one-based index in brief.review_plan selected for optional advice"},
				{Name: "brief.markdown", Type: "string", Doc: "Why / How markdown"},
			},
		},
		"ci-doctor": {
			Docs: "https://github.com/liorheber/ci-kit/blob/main/docs/ci-doctor.md", Example: "ci-kit ci-doctor --json --log failed-step.log",
			Command:   "ci-doctor",
			ExitCodes: map[string]string{"0": "workflow succeeded or history listed", "1": "failure log or non-successful run, including after a requested action", "2": "invalid arguments or runtime error"},
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true for a successful run or a history listing"},
				{Name: "command", Type: "string", Doc: "ci-doctor"},
				{Name: "repo", Type: "string", Doc: "GitHub owner/repository when online"},
				{Name: "run_id", Type: "integer", Doc: "workflow run ID"},
				{Name: "url", Type: "string", Doc: "GitHub run URL"},
				{Name: "workflow", Type: "string", Doc: "workflow name"},
				{Name: "attempt", Type: "integer", Doc: "inspected run attempt"},
				{Name: "branch", Type: "string", Doc: "head branch"},
				{Name: "sha", Type: "string", Doc: "head commit"},
				{Name: "conclusion", Type: "string", Doc: "workflow conclusion or active status, failure for saved logs"},
				{Name: "decision", Type: "string", Doc: "rerun, fix, review, or none"},
				{Name: "reason", Type: "string", Doc: "why this response was selected"},
				{Name: "findings", Type: "object[]", Doc: "job_id, job, step, url, category, decision, evidence, advice and optional files"},
				{Name: "action", Type: "string", Doc: "none, rerun_requested, or fix_pr"},
				{Name: "next", Type: "string", Doc: "optional follow-up for a human reviewer"},
				{Name: "inline", Type: "boolean", Doc: "true for a read-only diagnosis scoped to the running job"},
				{Name: "analysis", Type: "object", Doc: "with --ai, rules decision, optional llm and jev providers with model and error, scores (retry and fix), optional source location, diagnosis (cause, recommendation, suggested_fix, verification) or skipped reason"},
				{Name: "memory", Type: "object", Doc: "history URL, recorded flag, pruned count, expiring records in previews, outcomes per attempt, recent notes and incidents with run, job, action and observed outcome"},
				{Name: "pr_url", Type: "string", Doc: "draft or existing pull request URL, when available"},
			},
		},
		"init": {
			Command:   "init",
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/AGENTS.md",
			Example:   "ci-kit init --dry-run --json",
			ExitCodes: exits,
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true for a successful preview, write or unchanged setup"},
				{Name: "dry_run", Type: "boolean", Doc: "true when previewing without writes"},
				{Name: "files", Type: "object[]", Doc: "path, action (create, replace, keep), and in a dry run the proposed preview when available. Never the existing file contents"},
				{Name: "wrote", Type: "string[]", Doc: "files created or replaced, empty for previews"},
				{Name: "suggestions", Type: "object[]", Doc: "repository-specific tool, reason and optional preview command. Check refs before running"},
				{Name: "local_providers", Type: "object", Doc: "with --ai, local auto selections for advice, scoring and (PR setup only) lint. Empty means no local key. GitHub resolves secrets independently"},
				{Name: "skipped", Type: "string[]", Doc: "files left in place"},
				{Name: "presets", Type: "string[]", Doc: "presets selected from the repository layout"},
				{Name: "detected", Type: "string[]", Doc: "stack signals or workflow names selected for ci-doctor"},
			},
		},
		"version": {
			Command:   "version",
			ExitCodes: exits,
			Fields: []Field{
				{Name: "name", Type: "string", Doc: "ci-kit"},
				{Name: "version", Type: "string", Doc: "semver"},
				{Name: "commit", Type: "string", Doc: "git commit if baked in"},
			},
		},
	}
}

func Commands() []string {
	all := All()
	names := make([]string, 0, len(all))
	for name := range all {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func MustJSON(v any) string {
	raw, _ := json.MarshalIndent(v, "", "  ")
	return string(raw) + "\n"
}
