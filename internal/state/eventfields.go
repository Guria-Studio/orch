package state

// EventSpec is what orch writes in the extra of one event type.
type EventSpec struct {
	// Fields are every key an event of the type may carry; not all of them are
	// on every row.
	Fields []string
	// Written is false for a type the closed set keeps for old databases and no
	// Go code writes.
	Written bool
}

func written(fields ...string) EventSpec { return EventSpec{Fields: fields, Written: true} }

// outcomeFields are the optional fields of an attempt's outcome: success, fail,
// timeout, and operator_stop when it is one.
var outcomeFields = []string{
	"permission_denials", "quota", "effective_model", "effective_effort",
	"effective_service_tier", "recovered",
	"cli_model", "cost_usd", "tokens_in", "tokens_out", "cache_read_tokens",
	"cache_creation_tokens", "reasoning_tokens",
}

func withOutcome(fields ...string) EventSpec {
	return written(append(fields, outcomeFields...)...)
}

// EventFields says which fields each event type carries, one entry per type of
// the closed set. It is documentation with tests: the engine's tests hold what
// is written to it, and testdata/event-fields.json is its copy for the desktop
// page. AppendEvent does not refuse a field, because an old binary's rows must
// still load. A field added to an event is added here.
var EventFields = map[string]EventSpec{
	"dispatch": written("pid", "cli_model", "attempt", "effort", "service_tier"),
	"success":  withOutcome("attempt", "duration_s"),
	// verdict: the row that says the task is blocked, beside the outcome.
	"fail":          withOutcome("attempt", "reason", "exit_code", "failure_class", "verdict"),
	"timeout":       withOutcome("attempt", "reason", "exit_code", "failure_class", "verdict"),
	"operator_stop": withOutcome("hold", "stopped", "exit_code", "pid", "requested_by", "attempt"),

	"retry": written("attempt", "reason", "cli_model", "failure_class"),
	// The record of a hand-over. A row without cause was written before F29:
	// cause and what follows it are not on old rows, and ci_attempts and
	// pr_url only come with cause "ci".
	"escalate": written("attempt", "from_route", "to_route", "from_cli_model",
		"to_cli_model", "failure_class", "reason", "cause", "after_s", "doing",
		"ci_attempts", "pr_url"),
	"route_paused":    written("server", "routes", "reason", "since"),
	"route_resumed":   written("server", "routes", "waited_s"),
	"handover_capped": written("from_route", "route", "cause", "count", "after_s"),

	"block":             written("reason"),
	"provider_skip":     written("reason"),
	"id_spoof_detected": written("reason"),
	"budget_skip":       written("reset_at", "reason", "fix"),

	"ci_success":           written("pr_url"),
	"pr_auto_merged":       written("pr_url"),
	"ci_no_checks":         written("pr_url"),
	"ci_redispatch":        written("pr_url"),
	"queue_enqueued":       written("pr_url"),
	"queue_merged":         written("pr_url"),
	"pr_created":           written("pr_url"),
	"pr_merged":            written("pr_url", "accepted_by", "pid"),
	"queue_ejected":        written("pr_url", "reason"),
	"pr_auto_merge_failed": written("pr_url", "attempts", "error"),
	"ci_blocked":           written("pr_url", "attempts", "reason"),
	"ci_failure_retry":     written("pr_url", "attempt"),
	"ci_conflict_retry": written("agent", "attempt", "files", "reason",
		"pr_url", "local", "caused_by", "verify_failed", "queue"),

	"merged_locally":     written("base", "commit", "accepted_by", "pid"),
	"issue_closed":       written("issue_url", "commit"),
	"issue_close_failed": written("issue_url", "commit", "reason"),

	"verify_started": written("attempt", "agent_exited_at", "agent_duration_s"),
	"verify_passed": written("attempt", "commands", "reviewer", "review_model",
		"review_fallback", "not_read", "second_reviewer", "brief_left_out", "scope_unchecked",
		"findings", "base_moved", "review_unavailable", "review_duration_s", "evidence", "e2e_ran", "review_spend", "judge"),
	"verify_failed": written("attempt", "reason", "sent_back",
		"review_fallback", "not_read", "second_reviewer", "brief_left_out", "scope_unchecked",
		"findings", "base_moved", "review_unavailable", "review_duration_s", "evidence",
		"e2e_failed", "head_sha", "needs_person", "e2e_failed_tests", "suite", "review_spend", "judge"),
	"e2e_report":   written("attempt", "passed", "failed", "flaky", "skipped", "report", "suite"),
	"e2e_approved": written("head_sha", "files", "accepted_by", "pid"),

	"agent_stalled": written("attempt", "reason", "silent_s", "cut_after_s"),
	// vague, when true: the call may be different work (project.IsLoop).
	"agent_looping": written("attempt", "reason", "call", "repeats", "vague"),
	// silent_s closes a silence, reason a loop.
	"agent_resumed": written("attempt", "silent_s", "reason"),
	"agent_waiting": written("attempt", "reason", "silent_s", "activity",
		"files_bytes", "read_bytes", "cpu_s", "window_s"),

	"files_overlap":   written("with", "files", "mode", "reason"),
	"branch_conflict": written("with", "pr_url", "files", "reason"),
	"semantic_collision": written("rule", "key", "file", "with", "mode", "reason",
		"at", "blocked", "with_file", "pr_url"),

	"operator_sent_back": written("requested_by"),
	"model_mismatch":     written("attempt", "fields", "declared", "effective", "detail"),
	"spec_ref_warning":   written("spec_ref", "file", "problem"),
	"knowledge_used":     written("lessons"),
	"knowledge_edited":   written("action", "lesson", "source"),
	"task_added":         written("source"),
	"task_edited":        written("source", "fields"),
	"salvage_accepted":   written("branch", "from", "commits", "base"),
	"branch_salvaged":    written("branch", "commit", "commits"),

	"budget_alert":   written("level", "tokens_used", "cap", "pct_of_cap"),
	"budget_pause":   written("reset_at", "wait_seconds"),
	"budget_resumed": written("waited_s"),
	"reconciled":     written("pid", "reason"),
	"sprint_done": written("total", "done", "blocked", "todo", "backlog",
		"in_progress", "dispatched", "mode"),
	"run_ended":   written("reason", "detail"),
	"run_started": written("only_small", "stop_after_s"),

	// Python's; kept so an old database still loads.
	"resume_adopt":     {},
	"resume_revert":    {},
	"flock_contention": {},
}
