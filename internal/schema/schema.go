package schema

import (
	"encoding/json"
	"fmt"
	"sort"
)

type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Doc  string `json:"doc"`
}

type CommandSchema struct {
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
		return nil, fmt.Errorf("unknown command %q; use visual-diff, jev-lint, pr-brief, ci-doctor, init, version, or schema", command)
	}
	return schema, nil
}

func All() map[string]CommandSchema {
	exits := map[string]string{
		"0": "pass",
		"1": "findings or visual diff exceeded threshold",
		"2": "invalid config or runtime error",
	}
	return map[string]CommandSchema{
		"visual-diff": {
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
				{Name: "results", Type: "object[]", Doc: "per-target status, diff_pixels, mismatch_ratio, artifact paths"},
				{Name: "failures", Type: "integer", Doc: "count of fail or error targets"},
				{Name: "errors", Type: "integer", Doc: "count of runtime capture or diff errors"},
				{Name: "output_dir", Type: "string", Doc: "directory of base/head/diff PNGs"},
			},
		},
		"jev-lint": {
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
				{Name: "jev_requests", Type: "integer", Doc: "number of POST /v1/systemone or POST /v1/evaluate calls"},
				{Name: "jev_provider", Type: "string", Doc: "typesafe, vercel, or custom"},
				{Name: "jev_wire", Type: "string", Doc: "systemone or evaluate"},
				{Name: "jev_model", Type: "string", Doc: "decision model id that answered"},
				{Name: "jev_results", Type: "object[]", Doc: "per-rule composite score plus question, weight, probability, invert, and value"},
			},
		},
		"pr-brief": {
			Command:   "pr-brief",
			ExitCodes: exits,
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true when the brief was produced"},
				{Name: "command", Type: "string", Doc: "pr-brief"},
				{Name: "brief.classification", Type: "string", Doc: "feature, bugfix, refactor, infra, migration, or docs"},
				{Name: "brief.issues", Type: "integer[]", Doc: "linked issue numbers"},
				{Name: "brief.blast_radius", Type: "object", Doc: "file counts, tags, importer_count, importers"},
				{Name: "brief.groups", Type: "object[]", Doc: "changed files grouped by module"},
				{Name: "brief.risks", Type: "string[]", Doc: "high-risk zones"},
				{Name: "brief.checklist", Type: "string[]", Doc: "focused review checklist"},
				{Name: "brief.markdown", Type: "string", Doc: "Why / How markdown"},
			},
		},
		"ci-doctor": {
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
			ExitCodes: exits,
			Fields: []Field{
				{Name: "ok", Type: "boolean", Doc: "true when scaffolding finished"},
				{Name: "wrote", Type: "string[]", Doc: "files created"},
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
