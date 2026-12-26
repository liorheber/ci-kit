package schema

import (
	"encoding/json"
	"flag"
	"fmt"
	"sort"

	"github.com/liorheber/ci-kit/internal/cidoctor"
	"github.com/liorheber/ci-kit/internal/initcmd"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/prbrief"
	"github.com/liorheber/ci-kit/internal/version"
	"github.com/liorheber/ci-kit/internal/visualdiff"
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

var fieldDocs = map[string]map[string]string{
	"visual-diff": {
		"analysis":                              "optional advisory model review details when --ai is enabled",
		"analysis.llm":                          "LLM provider metadata",
		"analysis.llm.provider":                 "LLM provider name",
		"analysis.llm.model":                    "LLM model id",
		"analysis.llm.error":                    "LLM provider error when unavailable",
		"analysis.decision":                     "decision-model provider metadata",
		"analysis.decision.provider":            "decision-model provider name",
		"analysis.decision.model":               "decision-model id",
		"analysis.decision.error":               "decision-model provider error when unavailable",
		"analysis.review_score":                 "advisory review priority score in [0, 1]",
		"analysis.advice":                       "structured advisory review guidance",
		"analysis.advice.focus":                 "primary visual area recommended for inspection",
		"analysis.advice.rationale":             "reason citing observed spatial evidence",
		"analysis.advice.verification":          "concrete verification step",
		"analysis.skipped":                      "reason model review was skipped when applicable",
		"max_diff_pixels":                       "allowed differing pixel count",
		"max_diff_ratio":                        "allowed changed pixel fraction",
		"threshold":                             "color distance threshold",
		"include_aa":                            "true when anti-aliasing differences are counted",
		"omitted_targets":                       "targets omitted by the capture limit",
		"ok":                                    "true when every captured target is within threshold",
		"command":                               "command name (visual-diff)",
		"base":                                  "resolved base SHA",
		"head":                                  "resolved head SHA",
		"changed_files":                         "paths changed against base",
		"changed_ui_files":                      "changed files matching UI globs",
		"selected":                              "stories or URLs selected for capture",
		"selected[].id":                         "story or target identifier",
		"selected[].title":                      "story or target title",
		"selected[].name":                       "story variant name",
		"selected[].import_path":                "source file path for the story when known",
		"selected[].url_path":                   "relative URL path captured for the target",
		"results":                               "per-target capture and pixel-diff results",
		"results[].size_change":                 "base and head canvas dimensions when image sizes differ",
		"results[].size_change.base_width":      "base screenshot width in pixels",
		"results[].size_change.base_height":     "base screenshot height in pixels",
		"results[].size_change.head_width":      "head screenshot width in pixels",
		"results[].size_change.head_height":     "head screenshot height in pixels",
		"results[].width":                       "compared canvas width in pixels",
		"results[].height":                      "compared canvas height in pixels",
		"results[].region_count":                "total count of contiguous changed regions",
		"results[].regions":                     "largest changed regions with bounds, position, and optional shift",
		"results[].regions[].shift":             "optional dx, dy translation in pixels for matched foreground content",
		"results[].regions[].shift.dx":          "horizontal translation in pixels",
		"results[].regions[].shift.dy":          "vertical translation in pixels",
		"results[].regions[].x":                 "region left coordinate in pixels",
		"results[].regions[].y":                 "region top coordinate in pixels",
		"results[].regions[].width":             "region width in pixels",
		"results[].regions[].height":            "region height in pixels",
		"results[].regions[].diff_pixels":       "differing pixels within this region",
		"results[].regions[].position":          "coarse 3x3 canvas position label",
		"results[].ignored_aa_pixels":           "anti-aliasing pixels excluded from diff count",
		"results[].focus_png":                   "path to cropped focus comparison PNG when generated",
		"results[].id":                          "target identifier",
		"results[].title":                       "target title",
		"results[].status":                      "pass, fail, new, or error",
		"results[].diff_pixels":                 "number of differing pixels",
		"results[].total_pixels":                "total pixels compared",
		"results[].mismatch_ratio":              "fraction of differing pixels in [0, 1]",
		"results[].base_png":                    "path to base screenshot PNG",
		"results[].head_png":                    "path to head screenshot PNG",
		"results[].diff_png":                    "path to diff highlight PNG",
		"results[].message":                     "error or diagnostic message when present",
		"failures":                              "count of fail or error targets",
		"errors":                                "count of runtime capture or diff errors",
		"output_dir":                            "directory of base/head/diff PNGs",
		"comment":                               "sticky PR comment status (created, updated, or skipped)",
		"error":                                 "command-level failure detail when present",
	},
	"lint": {
		"ok":                                      "true when the configured policy passes",
		"command":                                 "command name (lint)",
		"config":                                  "loaded config path, if any",
		"base":                                    "resolved comparison base SHA",
		"head":                                    "resolved head SHA",
		"findings":                                "deterministic and decision-model findings",
		"findings[].rule_id":                      "identifier of the rule that fired",
		"findings[].severity":                     "error or warning",
		"findings[].file":                         "file path for the finding when applicable",
		"findings[].line":                         "1-based line number when applicable",
		"findings[].message":                      "human-readable finding message",
		"findings[].kind":                         "rule kind (forbidden, token, layer, limit, pair, or decision)",
		"findings[].evidence":                     "matched line or decision threshold evidence",
		"findings[].remediation":                  "suggested remediation guidance",
		"findings[].url":                          "optional documentation or reference URL",
		"errors":                                  "number of error findings",
		"warnings":                                "number of warning findings",
		"trace":                                   "per-rule evaluation trace when --explain is enabled",
		"trace[].rule_id":                         "identifier of the evaluated rule",
		"trace[].kind":                            "rule kind (forbidden, token, layer, limit, pair, or decision)",
		"trace[].status":                          "pass, matched, or skipped",
		"trace[].files":                           "number of eligible files inspected by this rule",
		"trace[].findings":                        "number of findings produced by this rule",
		"trace[].reason":                          "skip or evaluation reason when applicable",
		"trace[].witness":                         "representative matched file or witness detail",
		"trace[].warn_threshold":                  "warning threshold for decision rules",
		"trace[].fail_threshold":                  "failure threshold for decision rules",
		"comment":                                 "sticky PR comment status (created, updated, or skipped)",
		"error":                                   "command-level failure detail when present",
		"changed_files":                           "number of changed files",
		"deterministic_rules":                     "number of loaded local checks",
		"decision":                                "decision-model provider metadata, skip status, and per-rule evaluations",
		"decision.rules":                          "number of configured decision rules",
		"decision.provider":                       "typesafe, vercel, openai, anthropic, or custom",
		"decision.wire":                           "systemone, evaluate, or structured",
		"decision.model":                          "decision model id that answered",
		"decision.skipped":                        "true when decision rules were skipped",
		"decision.skip_reason":                    "reason decision rules were skipped (no_rules, offline, or missing_api_key)",
		"decision.requests":                       "number of decision requests",
		"decision.truncated":                      "true when diff input was truncated to fit the byte budget",
		"decision.results":                        "per-rule composite score and per-question breakdown",
		"decision.results[].rule_id":              "identifier of the evaluated decision rule",
		"decision.results[].score":                "weighted composite risk score in [0, 1]",
		"decision.results[].severity":             "gated severity (error, warning, or omitted)",
		"decision.results[].questions":            "sub-question probabilities and weighted values",
		"decision.results[].questions[].key":      "wire question key sent to the decision model",
		"decision.results[].questions[].question": "question text asked of the decision model",
		"decision.results[].questions[].weight":   "relative weight applied to the question",
		"decision.results[].questions[].probability": "raw model probability in [0, 1]",
		"decision.results[].questions[].invert":   "true when probability is inverted (1 - probability)",
		"decision.results[].questions[].value":    "effective risk value after optional inversion",
	},
	"jev-lint": {
		"ok":                                  "true when there are no error findings",
		"command":                             "command name (jev-lint)",
		"config":                              "rules file that was loaded",
		"base":                                "resolved base SHA",
		"head":                                "resolved head SHA",
		"findings":                            "deterministic and decision-model findings",
		"findings[].rule_id":                  "identifier of the rule that fired",
		"findings[].severity":                 "error or warning",
		"findings[].file":                     "file path for the finding when applicable",
		"findings[].line":                     "1-based line number when applicable",
		"findings[].message":                  "human-readable finding message",
		"findings[].kind":                     "rule kind when --explain is enabled",
		"findings[].evidence":                 "matched line or decision threshold evidence when --explain is enabled",
		"findings[].remediation":              "suggested remediation guidance when --explain is enabled",
		"findings[].url":                      "optional documentation or reference URL",
		"errors":                              "error finding count",
		"warnings":                            "warning finding count",
		"trace":                               "per-rule evaluation trace when --explain is enabled",
		"trace[].rule_id":                     "identifier of the evaluated rule",
		"trace[].kind":                        "rule kind (forbidden, token, layer, limit, pair, or decision)",
		"trace[].status":                      "pass, matched, or skipped",
		"trace[].files":                       "number of eligible files inspected by this rule",
		"trace[].findings":                    "number of findings produced by this rule",
		"trace[].reason":                      "skip or evaluation reason when applicable",
		"trace[].witness":                     "representative matched file or witness detail",
		"trace[].warn_threshold":              "warning threshold for decision rules",
		"trace[].fail_threshold":              "failure threshold for decision rules",
		"comment":                             "sticky PR comment status (created, updated, or skipped)",
		"error":                               "command-level failure detail when present",
		"jev_skipped":                         "true when System One rules were skipped",
		"jev_requests":                        "number of decision requests",
		"jev_provider":                        "typesafe, vercel, openai, anthropic, or custom",
		"jev_wire":                            "systemone, evaluate, or structured",
		"jev_model":                           "decision model id that answered",
		"jev_results":                         "per-rule composite score and per-question breakdown",
		"jev_results[].rule_id":               "identifier of the evaluated Jev rule",
		"jev_results[].score":                 "weighted composite risk score in [0, 1]",
		"jev_results[].severity":              "gated severity (error, warning, or omitted)",
		"jev_results[].questions":             "sub-question probabilities and weighted values",
		"jev_results[].questions[].key":       "wire question key sent to the decision model",
		"jev_results[].questions[].question":  "question text asked of the decision model",
		"jev_results[].questions[].weight":    "relative weight applied to the question",
		"jev_results[].questions[].probability": "raw model probability in [0, 1]",
		"jev_results[].questions[].invert":    "true when probability is inverted (1 - probability)",
		"jev_results[].questions[].value":     "effective risk value after optional inversion",
	},
	"pr-brief": {
		"analysis":                              "optional advisory model review details when --ai is enabled",
		"analysis.llm":                          "LLM provider metadata",
		"analysis.llm.provider":                 "LLM provider name",
		"analysis.llm.model":                    "LLM model id",
		"analysis.llm.error":                    "LLM provider error when unavailable",
		"analysis.decision":                     "decision-model provider metadata",
		"analysis.decision.provider":            "decision-model provider name",
		"analysis.decision.model":               "decision-model id",
		"analysis.decision.error":               "decision-model provider error when unavailable",
		"analysis.review_score":                 "advisory review priority score in [0, 1]",
		"analysis.advice":                       "structured advisory review guidance",
		"analysis.advice.focus":                 "primary area recommended for review",
		"analysis.advice.rationale":             "reason citing observed evidence",
		"analysis.advice.verification":          "concrete verification step",
		"analysis.skipped":                      "reason model review was skipped when applicable",
		"ok":                                    "true when the brief was produced",
		"command":                               "command name (pr-brief)",
		"base":                                  "resolved base SHA",
		"head":                                  "resolved head SHA",
		"brief":                                 "structured pull request brief payload",
		"brief.review_plan":                     "prioritized review items with affected callers and tests",
		"brief.review_plan[].path":              "changed file path",
		"brief.review_plan[].status":            "added, modified, deleted, renamed, copied, or unknown",
		"brief.review_plan[].line":              "1-based line number of the prioritized change when known",
		"brief.review_plan[].side":              "head or base diff side for the line anchor",
		"brief.review_plan[].url":               "GitHub blob link to the changed line when available",
		"brief.review_plan[].reason":            "why this file was prioritized for review",
		"brief.review_plan[].check":             "recommended review check for this file",
		"brief.review_plan[].callers":           "direct internal callers referencing this file",
		"brief.review_plan[].callers[].assertion": "optional assertion excerpt",
		"brief.review_plan[].callers[].path":    "caller file path",
		"brief.review_plan[].callers[].line":    "1-based line number in the caller file when known",
		"brief.review_plan[].callers[].url":     "GitHub blob link to the caller when available",
		"brief.review_plan[].callers[].kind":    "reference kind (import, package, or symbol)",
		"brief.review_plan[].callers[].status":  "changed or unchanged file status in this diff",
		"brief.review_plan[].tests":             "related test files for this changed file",
		"brief.review_plan[].tests[].assertion": "optional nearby test assertion excerpt",
		"brief.review_plan[].tests[].path":      "test file path",
		"brief.review_plan[].tests[].line":      "1-based line number in the test file when known",
		"brief.review_plan[].tests[].url":       "GitHub blob link to the test when available",
		"brief.review_plan[].tests[].kind":      "test reference kind",
		"brief.review_plan[].tests[].status":    "changed or unchanged file status in this diff",
		"brief.review_plan[].test_status":       "summary of related test changes",
		"brief.review_plan[].command":           "suggested local test command when known",
		"brief.test_gaps":                       "potential gaps in changed tests, not measured code coverage",
		"brief.scan_limited":                    "true if the evidence scan hit size or file limits",
		"brief.title":                           "pull request title",
		"brief.classification":                  "feature, bugfix, refactor, infra, migration, or docs",
		"brief.intent":                          "cleaned summary of why the change happened",
		"brief.issues":                          "linked issue numbers",
		"brief.author":                          "pull request author when available",
		"brief.base_ref":                        "base git ref or branch name",
		"brief.head_ref":                        "head git ref or branch name",
		"brief.labels":                          "pull request labels",
		"brief.commits":                         "commits included in the range",
		"brief.commits[].sha":                   "commit SHA",
		"brief.commits[].subject":               "first line of the commit message",
		"brief.commits[].body":                  "remaining body of the commit message",
		"brief.commits[].author":                "commit author name",
		"brief.blast_radius":                    "file counts, tags, and internal caller impact",
		"brief.blast_radius.file_count":         "total changed files",
		"brief.blast_radius.added":              "count of added files",
		"brief.blast_radius.modified":           "count of modified files",
		"brief.blast_radius.deleted":            "count of deleted files",
		"brief.blast_radius.renamed":            "count of renamed files",
		"brief.blast_radius.groups":             "count of top-level module groups touched",
		"brief.blast_radius.tags":               "file counts keyed by inferred category tag",
		"brief.blast_radius.importer_count":     "number of internal files referencing changed modules",
		"brief.blast_radius.importers":          "paths of internal files referencing changed modules",
		"brief.groups":                          "changed files grouped by module",
		"brief.groups[].name":                   "module or directory group name",
		"brief.groups[].files":                  "changed files belonging to the group",
		"brief.groups[].files[].path":           "current file path",
		"brief.groups[].files[].status":         "added, modified, deleted, renamed, copied, or unknown",
		"brief.groups[].files[].old_path":       "previous file path for renames and copies",
		"brief.risks":                           "high-risk zones",
		"brief.checklist":                       "focused review checklist",
		"brief.markdown":                        "Why / How markdown",
		"comment":                               "sticky PR comment status (created, updated, or skipped)",
		"error":                                 "command-level failure detail when present",
	},
	"ci-doctor": {
		"analysis":                              "optional model review details when --ai is enabled",
		"analysis.source":                       "optional source location inspected by the LLM",
		"analysis.rules":                        "local rule-based decision before model review",
		"analysis.jev":                          "Jev decision-model provider metadata",
		"analysis.jev.provider":                 "Jev provider name",
		"analysis.jev.model":                    "Jev decision model id",
		"analysis.jev.error":                    "Jev provider error when unavailable",
		"analysis.scores":                       "Jev probability scores for retry and fix",
		"analysis.scores.retry":                 "Jev probability score that retrying is safe in [0, 1]",
		"analysis.scores.fix":                   "Jev probability score that a code fix is needed in [0, 1]",
		"analysis.llm":                          "LLM provider metadata",
		"analysis.llm.provider":                 "LLM provider name",
		"analysis.llm.model":                    "LLM model id",
		"analysis.llm.error":                    "LLM provider error when unavailable",
		"analysis.diagnosis":                    "structured LLM diagnosis and fix recommendation",
		"analysis.diagnosis.cause":              "likely root cause of the failure",
		"analysis.diagnosis.recommendation":     "recommended action (rerun, fix, or review)",
		"analysis.diagnosis.suggested_fix":      "suggested fix description",
		"analysis.diagnosis.verification":       "how to verify the fix",
		"analysis.skipped":                      "reason model review was skipped when applicable",
		"inline":                                "true for a read-only diagnosis scoped to the running job",
		"memory":                                "CI history metadata, outcomes, and recorded incidents",
		"memory.expiring":                       "incidents that would be pruned in a retention preview",
		"memory.expiring[].run_id":              "workflow run ID",
		"memory.expiring[].attempt":             "workflow run attempt number",
		"memory.expiring[].run_number":          "workflow run number",
		"memory.expiring[].workflow_id":         "GitHub workflow ID",
		"memory.expiring[].workflow":            "workflow name",
		"memory.expiring[].event":               "triggering GitHub event",
		"memory.expiring[].branch":              "head branch",
		"memory.expiring[].sha":                 "head commit SHA",
		"memory.expiring[].date":                "RFC3339 timestamp of the incident",
		"memory.expiring[].job_id":              "GitHub job ID",
		"memory.expiring[].job":                 "job name",
		"memory.expiring[].step":                "failing step name when known",
		"memory.expiring[].category":            "failure category",
		"memory.expiring[].signal":              "recognized error code or failing test name",
		"memory.expiring[].decision":            "diagnosis decision",
		"memory.expiring[].action":              "action taken for the incident",
		"memory.expiring[].pr":                  "associated pull request number when applicable",
		"memory.expiring[].note":                "optional reviewer note recorded with the incident",
		"memory.expiring[].outcome":             "observed outcome (retry_passed, retry_failed, later_commit_passed, or unresolved)",
		"memory.expiring[].followup_run":        "follow-up workflow run ID that resolved the incident",
		"memory.expiring[].followup_attempt":    "follow-up attempt number",
		"memory.expiring[].followup_sha":        "follow-up commit SHA",
		"memory.outcomes":                       "aggregated outcomes across related run attempts",
		"memory.outcomes.retry_passed":          "attempts that passed on retry",
		"memory.outcomes.retry_failed":          "attempts that failed again on retry",
		"memory.outcomes.later_commit_passed":   "attempts resolved by a later commit",
		"memory.outcomes.unresolved":            "attempts without an observed resolution",
		"memory.outcomes.notes":                 "recent reviewer notes from related incidents",
		"memory.outcomes.notes[].outcome":       "observed outcome associated with the note",
		"memory.outcomes.notes[].note":          "reviewer note text",
		"memory.pruned":                         "count of expired incidents pruned or eligible for pruning",
		"memory.url":                            "URL to browse the CI history branch",
		"memory.recorded":                       "true when the run was recorded into CI history",
		"memory.incidents":                      "related or listed CI incidents",
		"memory.incidents[].run_id":             "workflow run ID",
		"memory.incidents[].attempt":            "workflow run attempt number",
		"memory.incidents[].run_number":         "workflow run number",
		"memory.incidents[].workflow_id":        "GitHub workflow ID",
		"memory.incidents[].workflow":           "workflow name",
		"memory.incidents[].event":              "triggering GitHub event",
		"memory.incidents[].branch":             "head branch",
		"memory.incidents[].sha":                "head commit SHA",
		"memory.incidents[].date":               "RFC3339 timestamp of the incident",
		"memory.incidents[].job_id":             "GitHub job ID",
		"memory.incidents[].job":                "job name",
		"memory.incidents[].step":               "failing step name when known",
		"memory.incidents[].category":           "failure category",
		"memory.incidents[].signal":             "recognized error code or failing test name",
		"memory.incidents[].decision":           "diagnosis decision",
		"memory.incidents[].action":             "action taken for the incident",
		"memory.incidents[].pr":                 "associated pull request number when applicable",
		"memory.incidents[].note":               "optional reviewer note recorded with the incident",
		"memory.incidents[].outcome":            "observed outcome (retry_passed, retry_failed, later_commit_passed, or unresolved)",
		"memory.incidents[].followup_run":       "follow-up workflow run ID that resolved the incident",
		"memory.incidents[].followup_attempt":   "follow-up attempt number",
		"memory.incidents[].followup_sha":       "follow-up commit SHA",
		"ok":                                    "true for a successful run or a history listing",
		"command":                               "command name (ci-doctor)",
		"repo":                                  "GitHub owner/repository when online",
		"run_id":                                "workflow run ID",
		"url":                                   "GitHub run URL",
		"workflow":                              "workflow name",
		"attempt":                               "inspected run attempt",
		"branch":                                "head branch",
		"sha":                                   "head commit",
		"conclusion":                            "workflow conclusion or active status, failure for saved logs",
		"decision":                              "rerun, fix, review, or none",
		"reason":                                "why this response was selected",
		"findings":                              "diagnosed job failure findings",
		"findings[].job_id":                     "GitHub job ID",
		"findings[].job":                        "job name",
		"findings[].step":                       "failing step name when known",
		"findings[].url":                        "GitHub job log URL",
		"findings[].category":                   "failure category",
		"findings[].decision":                   "per-finding decision (rerun, fix, or review)",
		"findings[].evidence":                   "sanitized log excerpt supporting the finding",
		"findings[].advice":                     "actionable guidance for resolving the failure",
		"findings[].files":                      "relevant file paths when detected",
		"action":                                "none, rerun_requested, or fix_pr",
		"next":                                  "optional follow-up for a human reviewer",
		"pr_url":                                "draft or existing pull request URL, when available",
	},
	"init": {
		"ok":       "true when scaffolding finished",
		"command":  "command name (init)",
		"wrote":    "files created",
		"skipped":  "files left in place",
		"presets":  "presets selected from the repository layout",
		"detected": "stack signals or workflow names selected for ci-doctor",
		"error":    "error message when scaffolding could not write files",
	},
	"version": {
		"name":    "binary name (ci-kit)",
		"version": "semver",
		"commit":  "git commit if baked in",
	},
	"schema": {
		"flags":           "CLI flags accepted by the command",
		"flags[].name":    "flag name with leading --",
		"flags[].type":    "flag value type (string, integer, number, or boolean)",
		"flags[].default": "default value of the flag",
		"flags[].doc":     "human-readable flag usage description",
		"docs":            "documentation URL for the command when available",
		"example":         "example CLI invocation for the command when available",
		"alias_for":       "canonical command name when this command is an alias",
		"command":         "command name described by this schema",
		"exit_codes":      "map of exit code string to meaning",
		"fields":          "JSON output fields emitted by the command",
		"fields[].name":   "dot/bracket path of the JSON field",
		"fields[].type":   "JSON type (string, integer, number, boolean, object, or type[])",
		"fields[].doc":    "human-readable field description",
	},
	"error": {
		"ok":      "always false on stderr error envelopes",
		"command": "command name or ci-kit when dispatch failed",
		"error":   "human-readable error message",
	},
}

func For(command string) (any, error) {
	all := All()
	if command == "" {
		return all, nil
	}
	s, ok := all[command]
	if !ok {
		return nil, fmt.Errorf("unknown command %q; use visual-diff, lint (alias jev-lint), pr-brief, ci-doctor, init, version, schema, or error", command)
	}
	return s, nil
}

func All() map[string]CommandSchema {
	exits := map[string]string{
		"0": "pass",
		"1": "findings or visual diff exceeded threshold",
		"2": "invalid config or runtime error",
	}
	schemaExits := map[string]string{
		"0": "pass",
		"2": "unknown command or invalid flag",
	}
	errorExits := map[string]string{
		"2": "invalid config or runtime error",
	}
	return map[string]CommandSchema{
		"visual-diff": {
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/docs/visual-diff.md",
			Example:   "ci-kit visual-diff --json --dry-run --base origin/main",
			Command:   "visual-diff",
			ExitCodes: exits,
			Fields:    fieldsFromStruct(visualdiff.Report{}, fieldDocs["visual-diff"]),
		},
		"lint": {
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/docs/lint.md",
			Example:   "ci-kit lint --json --offline --explain --base origin/main",
			Command:   "lint",
			ExitCodes: exits,
			Fields:    fieldsFromStruct(jevlint.LintWireReport{}, fieldDocs["lint"]),
		},
		"jev-lint": {
			AliasFor:  "lint",
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/docs/lint.md",
			Example:   "ci-kit jev-lint --json --base origin/main",
			Command:   "jev-lint",
			ExitCodes: exits,
			Fields:    fieldsFromStruct(jevlint.JevLintWireReport{}, fieldDocs["jev-lint"]),
		},
		"pr-brief": {
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/docs/pr-brief.md",
			Example:   "ci-kit pr-brief --json --base origin/main",
			Command:   "pr-brief",
			ExitCodes: exits,
			Fields:    fieldsFromStruct(prbrief.Report{}, fieldDocs["pr-brief"]),
		},
		"ci-doctor": {
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/docs/ci-doctor.md",
			Example:   "ci-kit ci-doctor --json --log failed-step.log",
			Command:   "ci-doctor",
			ExitCodes: map[string]string{"0": "workflow succeeded or history listed", "1": "failure log or non-successful run, including after a requested action", "2": "invalid arguments or runtime error"},
			Fields:    fieldsFromStruct(cidoctor.Report{}, fieldDocs["ci-doctor"]),
		},
		"init": {
			Command:   "init",
			ExitCodes: exits,
			Fields:    fieldsFromStruct(initcmd.Result{}, fieldDocs["init"]),
		},
		"version": {
			Command:   "version",
			ExitCodes: exits,
			Fields:    fieldsFromStruct(version.Info{}, fieldDocs["version"]),
		},
		"schema": {
			Command:   "schema",
			ExitCodes: schemaExits,
			Fields:    fieldsFromStruct(CommandSchema{}, fieldDocs["schema"]),
		},
		"error": {
			Command:   "error",
			ExitCodes: errorExits,
			Fields:    fieldsFromStruct(jsonout.ErrorEnvelope{}, fieldDocs["error"]),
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
