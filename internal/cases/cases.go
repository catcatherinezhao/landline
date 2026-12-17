package cases

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Valid Case statuses.
const (
	StatusProposed = "proposed"
	StatusQueued   = "queued"
	StatusRunning  = "running"
	StatusWaiting  = "waiting"
	StatusBlocked  = "blocked"
	StatusDone     = "done"
	StatusDropped  = "dropped"
)

// Valid Mandates.
const (
	MandateCreate   = "create"
	MandateProtect  = "protect"
	MandateCompound = "compound"
)

// Valid Priorities.
const (
	PriorityP0Now    = "p0_now"
	PriorityP1High   = "p1_high"
	PriorityP2Normal = "p2_normal"
	PriorityP3Low    = "p3_low"
)

// Valid Improvement target scopes.
const (
	ScopePrivate       = "private"
	ScopeLandlineInfra = "landline_infra"
)

// ChecklistItem is one verifiable step attached to a long-horizon Case.
type ChecklistItem struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	CheckCmd string `json:"check_cmd,omitempty"`
	Required bool   `json:"required"`
	Status   string `json:"status"` // pending | pass | fail
	Evidence string `json:"evidence,omitempty"`
}

// Case represents a tracked unit of autonomous work.
type Case struct {
	ID             string          `json:"id"`
	Mandate        string          `json:"mandate"`
	GoalID         string          `json:"goal_id"`
	ParentID       string          `json:"parent_id"`
	BlockedBy      string          `json:"blocked_by"`
	OptionGroupID  string          `json:"option_group_id"`
	DedupeKey      string          `json:"dedupe_key"`
	Title          string          `json:"title"`
	Priority       string          `json:"priority"`
	Status         string          `json:"status"`
	DueAt          string          `json:"due_at"`
	DeferUntil     string          `json:"defer_until"`
	WakeEntityKey  string          `json:"wake_entity_key"`
	WakeEventType  string          `json:"wake_event_type"`
	ExperimentJSON string          `json:"experiment_json"`
	ChecklistJSON  string          `json:"checklist_json,omitempty"`
	Checklist      []ChecklistItem `json:"checklist"`
	ValueUSD       float64         `json:"value_usd"`
	DoneCriteria   string          `json:"done_criteria"`
	PlaybookRef    string          `json:"playbook_ref"`
	OwnerHarness   string          `json:"owner_harness"`
	OwnerThreadID  string          `json:"owner_thread_id"`
	LeaseExpiresAt string          `json:"lease_expires_at"`
	NextCheckAt    string          `json:"next_check_at"`
	Attempts       int             `json:"attempts"`
	CreatedAt      string          `json:"created_at"`
	UpdatedAt      string          `json:"updated_at"`
	Human          *CaseHumanView  `json:"human,omitempty"`
}

// NotificationSummary is the human-readable projection of one notifications row.
type NotificationSummary struct {
	ID       int64  `json:"id"`
	CaseID   string `json:"case_id,omitempty"`
	Sent     bool   `json:"sent"`
	Deferred bool   `json:"deferred,omitempty"`
	Skipped  bool   `json:"skipped,omitempty"`
	At       string `json:"at"`
	Channel  string `json:"channel"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	DeepLink string `json:"deep_link"`
}

// CaseHumanView projects a Case into plain-English ownership, stage bucket, workspace location, and notification status.
type CaseHumanView struct {
	Bucket              string               `json:"bucket"` // needs_you | working_now | verifying | scheduled | done | dropped
	WhoIsWorking        string               `json:"who_is_working"`
	WhereWorking        string               `json:"where_working"`
	WhatWasDone         string               `json:"what_was_done"`
	WorkspaceRel        string               `json:"workspace_rel"`
	DeliverableFiles    []string             `json:"deliverable_files,omitempty"`
	PlainSummary        string               `json:"plain_summary"`
	ActionNeeded        string               `json:"action_needed"`
	PreApprovalVerified bool                 `json:"pre_approval_verified"`
	LastNotified        *NotificationSummary `json:"last_notified,omitempty"`
}

// WorkspaceFilePreview describes one deliverable or proof file inside a Case workspace.
type WorkspaceFilePreview struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	Preview   string `json:"preview,omitempty"`
}

// WorkspaceLogTail holds the last lines of an agent log inside a Case workspace.
type WorkspaceLogTail struct {
	Name string `json:"name"`
	Tail string `json:"tail"`
}

// CaseWorkspaceSummary is returned by GET /v1/lifeline/{id}/summary.
type CaseWorkspaceSummary struct {
	CaseID       string                 `json:"case_id"`
	WorkspaceRel string                 `json:"workspace_rel"`
	StateMD      string                 `json:"state_md"`
	Deliverables []WorkspaceFilePreview `json:"deliverables"`
	Proofs       []WorkspaceFilePreview `json:"proofs"`
	Logs         []WorkspaceLogTail     `json:"logs"`
}

// JobSummary is the UI-ready schedule and status projection for a Shepherd job or collector.
type JobSummary struct {
	JobName     string `json:"job_name"`
	Label       string `json:"label"`
	IntervalSec int    `json:"interval_sec"`
	LastStatus  string `json:"last_status"`
	LastError   string `json:"last_error,omitempty"`
	UpdatedAt   string `json:"updated_at"`
	NextRunAt   string `json:"next_run_at"`
	Running     bool   `json:"running"`
}

// RecentActivityItem is one cross-case event item returned in status.recent_activity.
type RecentActivityItem struct {
	ID        int64  `json:"id"`
	CaseID    string `json:"case_id"`
	CaseTitle string `json:"case_title"`
	Kind      string `json:"kind"`
	Actor     string `json:"actor"`
	Summary   string `json:"summary"`
	CreatedAt string `json:"created_at"`
}

// CaseEvent is an append-only WAL / feedback record for a Case.
type CaseEvent struct {
	ID         int64  `json:"id"`
	CaseID     string `json:"case_id"`
	Kind       string `json:"kind"`
	Actor      string `json:"actor"`
	Summary    string `json:"summary"`
	DetailJSON string `json:"detail_json"`
	CreatedAt  string `json:"created_at"`
}

// Expectation tracks absence checks (missing refunds/paychecks) and presence Standing Orders.
type Expectation struct {
	ID               string  `json:"id"`
	CaseID           string  `json:"case_id"`
	Mode             string  `json:"mode"` // absence | presence
	Title            string  `json:"title"`
	EntityKey        string  `json:"entity_key"`
	MatchExpr        string  `json:"match_expr"`
	ExpectedBy       string  `json:"expected_by"`
	ToleranceSec     int     `json:"tolerance_sec"`
	OnMatch          string  `json:"on_match"`
	Mandate          string  `json:"mandate"`
	SpendEnvelopeUSD float64 `json:"spend_envelope_usd"`
	Status           string  `json:"status"` // active | matched | missed | paused | closed
	LastCheckedAt    string  `json:"last_checked_at"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
}

// Fact is a provenance-tagged FTS5-indexed memory item.
type Fact struct {
	ID           int64  `json:"id"`
	Topic        string `json:"topic"`
	Kind         string `json:"kind"`
	FactText     string `json:"fact_text"`
	Source       string `json:"source"`
	ObservedAt   string `json:"observed_at"`
	EffectiveAt  string `json:"effective_at"`
	Authority    string `json:"authority"`
	TrustLevel   string `json:"trust_level"`
	SupersededBy string `json:"superseded_by"`
	ExpiresAt    string `json:"expires_at"`
}

// Run records one model/agent execution and its API + estimated subscription spend.
type Run struct {
	ID          int64   `json:"id"`
	CaseID      string  `json:"case_id"`
	Role        string  `json:"role"`
	Harness     string  `json:"harness"`
	ModelTier   string  `json:"model_tier"`
	ThreadID    string  `json:"thread_id"`
	ExitStatus  string  `json:"exit_status"`
	InputTokens int64   `json:"input_tokens"`
	APIUSD      float64 `json:"api_usd"`
	EstSubUSD   float64 `json:"est_sub_usd"`
	CreatedAt   string  `json:"created_at"`
}

// Notification is a canonical alert/digest entry subject to Attention Budget rules.
type Notification struct {
	ID               int64  `json:"id"`
	ShortID          string `json:"short_id"`
	CaseID           string `json:"case_id"`
	StoryHash        string `json:"story_hash"`
	Severity         string `json:"severity"` // p0_now | high | normal | digest
	Title            string `json:"title"`
	Body             string `json:"body"`
	DeepLink         string `json:"deep_link"`
	DeliveredChannel string `json:"delivered_channel"`
	ReadAt           string `json:"read_at"`
	CreatedAt        string `json:"created_at"`
}

// Improvement records a self-improvement in either private config or Landline infra.
type Improvement struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	TargetScope string  `json:"target_scope"` // private | landline_infra
	Title       string  `json:"title"`
	GitCommit   string  `json:"git_commit"`
	MetricQuery string  `json:"metric_query"`
	BaselineVal float64 `json:"baseline_val"`
	CheckAt     string  `json:"check_at"`
	Status      string  `json:"status"` // proposed | active | verified | reverted
	RevertCmd   string  `json:"revert_cmd"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// Job tracks scheduled collector/backfill jobs and PID locks.
type Job struct {
	JobName     string `json:"job_name"`
	IntervalSec int    `json:"interval_sec"`
	NextRunAt   string `json:"next_run_at"`
	LockPID     int    `json:"lock_pid"`
	LastStatus  string `json:"last_status"`
	LastError   string `json:"last_error"`
	UpdatedAt   string `json:"updated_at"`
}

// CaseFilter filters ListCases queries.
type CaseFilter struct {
	Status  string
	Mandate string
	GoalID  string
	Parent  string
	Limit   int
}

// ActionInput defines a user or system action on a Case.
type ActionInput struct {
	Action        string `json:"action"` // approve | skip | defer | drop | retry | feedback | complete
	DeferUntil    string `json:"defer_until,omitempty"`
	WakeEntityKey string `json:"wake_entity_key,omitempty"`
	WakeEventType string `json:"wake_event_type,omitempty"`
	Note          string `json:"note,omitempty"`
	Scope         string `json:"scope,omitempty"` // this_item | durable_rule
	Actor         string `json:"actor,omitempty"`
}

func normalizeMandate(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case MandateCreate:
		return MandateCreate
	case MandateCompound:
		return MandateCompound
	default:
		return MandateProtect
	}
}

func normalizePriority(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case PriorityP0Now, "p0":
		return PriorityP0Now
	case PriorityP1High, "p1":
		return PriorityP1High
	case PriorityP3Low, "p3":
		return PriorityP3Low
	default:
		return PriorityP2Normal
	}
}

func validStatus(st string) bool {
	switch st {
	case StatusProposed, StatusQueued, StatusRunning, StatusWaiting, StatusBlocked, StatusDone, StatusDropped:
		return true
	}
	return false
}

func normalizeScope(sc string) string {
	if strings.ToLower(strings.TrimSpace(sc)) == ScopeLandlineInfra {
		return ScopeLandlineInfra
	}
	return ScopePrivate
}

// OpenCase creates a new Case, or returns the existing open Case when dedupe_key matches.
func (s *Store) OpenCase(c Case) (*Case, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openCaseLocked(c)
}

func (s *Store) openCaseLocked(c Case) (*Case, bool, error) {
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" {
		return nil, false, fmt.Errorf("case title is required")
	}
	c.Mandate = normalizeMandate(c.Mandate)
	c.Priority = normalizePriority(c.Priority)
	if c.Status == "" {
		c.Status = StatusQueued
	}
	if !validStatus(c.Status) {
		return nil, false, fmt.Errorf("invalid case status %q", c.Status)
	}
	if c.DedupeKey != "" {
		existing, err := s.getOpenByDedupeLocked(c.DedupeKey)
		if err == nil && existing != nil {
			return existing, false, nil
		}
	}
	now := s.nowStamp()
	if c.ID == "" {
		id, err := s.nextSeq("seq.case", "L")
		if err != nil {
			return nil, false, err
		}
		c.ID = id
	}
	c.CreatedAt = now
	c.UpdatedAt = now
	c.Checklist, c.ChecklistJSON = normalizeChecklist(c.Checklist, c.ChecklistJSON)
	_, err := s.DB.Exec(`INSERT INTO cases(
		id, mandate, goal_id, parent_id, blocked_by, option_group_id, dedupe_key,
		title, priority, status, due_at, defer_until, wake_entity_key, wake_event_type,
		experiment_json, checklist_json, value_usd, done_criteria, playbook_ref, owner_harness, owner_thread_id,
		lease_expires_at, next_check_at, attempts, created_at, updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Mandate, c.GoalID, c.ParentID, c.BlockedBy, c.OptionGroupID, c.DedupeKey,
		c.Title, c.Priority, c.Status, c.DueAt, c.DeferUntil, c.WakeEntityKey, c.WakeEventType,
		c.ExperimentJSON, c.ChecklistJSON, c.ValueUSD, c.DoneCriteria, c.PlaybookRef, c.OwnerHarness, c.OwnerThreadID,
		c.LeaseExpiresAt, c.NextCheckAt, c.Attempts, c.CreatedAt, c.UpdatedAt)
	if err != nil {
		return nil, false, err
	}
	_ = s.appendEventLocked(c.ID, "created", "system", fmt.Sprintf("Opened [%s/%s]: %s", c.Mandate, c.Priority, c.Title), map[string]any{
		"status": c.Status, "dedupe_key": c.DedupeKey, "goal_id": c.GoalID,
	})
	_ = s.renderQueueMDLocked()
	return &c, true, nil
}

func (s *Store) getOpenByDedupeLocked(dedupe string) (*Case, error) {
	row := s.DB.QueryRow(`SELECT `+caseCols+` FROM cases WHERE dedupe_key=? AND status NOT IN ('done','dropped') LIMIT 1`, dedupe)
	return scanCase(row)
}

const caseCols = `id, mandate, goal_id, parent_id, blocked_by, option_group_id, dedupe_key,
	title, priority, status, due_at, defer_until, wake_entity_key, wake_event_type,
	experiment_json, checklist_json, value_usd, done_criteria, playbook_ref, owner_harness, owner_thread_id,
	lease_expires_at, next_check_at, attempts, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCase(sc rowScanner) (*Case, error) {
	var c Case
	err := sc.Scan(
		&c.ID, &c.Mandate, &c.GoalID, &c.ParentID, &c.BlockedBy, &c.OptionGroupID, &c.DedupeKey,
		&c.Title, &c.Priority, &c.Status, &c.DueAt, &c.DeferUntil, &c.WakeEntityKey, &c.WakeEventType,
		&c.ExperimentJSON, &c.ChecklistJSON, &c.ValueUSD, &c.DoneCriteria, &c.PlaybookRef, &c.OwnerHarness, &c.OwnerThreadID,
		&c.LeaseExpiresAt, &c.NextCheckAt, &c.Attempts, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	c.Checklist, c.ChecklistJSON = normalizeChecklist(nil, c.ChecklistJSON)
	return &c, nil
}

// GetCase fetches a single Case by ID.
func (s *Store) GetCase(id string) (*Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getCaseLocked(id)
}

func (s *Store) getCaseLocked(id string) (*Case, error) {
	row := s.DB.QueryRow("SELECT "+caseCols+" FROM cases WHERE id=?", id)
	c, err := scanCase(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("case %q not found", id)
	}
	return c, err
}

// ListCases returns cases matching f, ordered by priority and update time.
func (s *Store) ListCases(f CaseFilter) ([]Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listCasesLocked(f)
}

func (s *Store) listCasesLocked(f CaseFilter) ([]Case, error) {
	where := []string{"1=1"}
	args := []any{}
	now := s.nowStamp()
	switch strings.ToLower(strings.TrimSpace(f.Status)) {
	case "":
	case "open":
		where = append(where, "status NOT IN ('done','dropped')")
	case "needs_you":
		where = append(where, "status IN ('blocked','proposed')")
	case "deferred":
		where = append(where, "status NOT IN ('done','dropped') AND defer_until != '' AND defer_until > ?")
		args = append(args, now)
	default:
		where = append(where, "status=?")
		args = append(args, strings.ToLower(strings.TrimSpace(f.Status)))
	}
	if f.Mandate != "" && strings.ToLower(f.Mandate) != "all" {
		where = append(where, "mandate=?")
		args = append(args, strings.ToLower(strings.TrimSpace(f.Mandate)))
	}
	if f.GoalID != "" {
		where = append(where, "goal_id=?")
		args = append(args, f.GoalID)
	}
	if f.Parent != "" {
		where = append(where, "parent_id=?")
		args = append(args, f.Parent)
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := fmt.Sprintf(`SELECT %s FROM cases WHERE %s ORDER BY
		CASE priority WHEN 'p0_now' THEN 0 WHEN 'p1_high' THEN 1 WHEN 'p2_normal' THEN 2 ELSE 3 END,
		updated_at DESC LIMIT %d`, caseCols, strings.Join(where, " AND "), limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Case{}
	for rows.Next() {
		c, err := scanCase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// CaseCounts returns counts by status plus derived "deferred" and "needs_you".
func (s *Store) CaseCounts() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.caseCountsLocked()
}

func (s *Store) caseCountsLocked() map[string]int {
	counts := map[string]int{
		"running":   0,
		"waiting":   0,
		"blocked":   0,
		"queued":    0,
		"proposed":  0,
		"deferred":  0,
		"done":      0,
		"dropped":   0,
		"needs_you": 0,
	}
	all, err := s.listCasesLocked(CaseFilter{Limit: 1000})
	if err != nil {
		return counts
	}
	now := s.nowStamp()
	for _, c := range all {
		counts[c.Status]++
		if c.Status == StatusBlocked || c.Status == StatusProposed {
			counts["needs_you"]++
		}
		if c.Status != StatusDone && c.Status != StatusDropped && c.DeferUntil != "" && c.DeferUntil > now {
			counts["deferred"]++
		}
	}
	return counts
}

// ApplyAction applies an interactive or programmatic action to a Case and re-renders QUEUE.md.
func (s *Store) ApplyAction(id string, in ActionInput) (*Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.getCaseLocked(id)
	if err != nil {
		return nil, err
	}
	actor := strings.TrimSpace(in.Actor)
	if actor == "" {
		actor = "user"
	}
	act := strings.ToLower(strings.TrimSpace(in.Action))
	now := s.nowStamp()
	kind := "status_change"
	summary := ""
	detail := map[string]any{"action": act, "prev_status": c.Status}
	if in.Note != "" {
		detail["note"] = in.Note
	}
	switch act {
	case "approve":
		c.Status = StatusQueued
		c.DeferUntil = ""
		c.NextCheckAt = ""
		summary = "Approved and queued"
	case "skip":
		c.Status = StatusDropped
		c.LeaseExpiresAt = ""
		summary = "Skipped"
	case "drop":
		c.Status = StatusDropped
		c.LeaseExpiresAt = ""
		summary = "Dropped"
	case "defer":
		deferUntil := strings.TrimSpace(in.DeferUntil)
		if deferUntil != "" {
			if parsed, perr := ParseTime(deferUntil); perr == nil {
				deferUntil = Stamp(parsed)
			}
		} else if strings.TrimSpace(in.WakeEntityKey) == "" {
			deferUntil = Stamp(s.clockNow().Add(7 * 24 * time.Hour))
		}
		c.DeferUntil = deferUntil
		if strings.TrimSpace(in.WakeEntityKey) != "" {
			c.WakeEntityKey = strings.TrimSpace(in.WakeEntityKey)
		}
		if strings.TrimSpace(in.WakeEventType) != "" {
			c.WakeEventType = strings.TrimSpace(in.WakeEventType)
		}
		if c.Status == StatusRunning || c.Status == StatusBlocked || c.Status == StatusProposed {
			c.Status = StatusQueued
		}
		c.LeaseExpiresAt = ""
		detail["defer_until"] = c.DeferUntil
		detail["wake_entity_key"] = c.WakeEntityKey
		summary = fmt.Sprintf("Deferred (until=%s wake=%s)", c.DeferUntil, c.WakeEntityKey)
	case "retry":
		prevStatus := c.Status
		prevOwner := c.OwnerHarness
		c.DeferUntil = ""
		c.NextCheckAt = ""
		c.LeaseExpiresAt = ""
		c.OwnerHarness = ""
		c.OwnerThreadID = ""
		isPreApprovalReject := prevStatus == StatusBlocked &&
			strings.HasPrefix(strings.ToLower(strings.TrimSpace(in.Note)), "pre-approval-verifier:")
		switch {
		case prevStatus == StatusWaiting || isPreApprovalReject:
			c.Attempts++
			detail["attempts"] = c.Attempts
			if isPreApprovalReject {
				detail["source"] = "pre-approval-verifier"
			}
			if c.Attempts >= 3 {
				c.Status = StatusBlocked
				summary = fmt.Sprintf("Reached max verifier retries (%d); needs human review", c.Attempts)
			} else {
				c.Status = StatusQueued
				if isPreApprovalReject {
					c.OwnerHarness = alternateHarness(prevOwner, "")
					detail["rotated_harness"] = c.OwnerHarness
				}
				summary = fmt.Sprintf("Queued for retry (attempt %d/3)", c.Attempts)
			}
		case prevStatus == StatusBlocked || prevStatus == StatusDone || prevStatus == StatusDropped:
			c.Attempts = 0
			c.Status = StatusQueued
			summary = "Queued for retry"
		default:
			c.Status = StatusQueued
			summary = "Queued for retry"
		}
	case "complete", "done":
		c.Status = StatusDone
		c.LeaseExpiresAt = ""
		summary = "Marked done"
	case "feedback":
		kind = "feedback"
		scope := strings.TrimSpace(in.Scope)
		if scope == "" {
			scope = "this_item"
		}
		detail["scope"] = scope
		summary = firstNonEmpty(in.Note, "Feedback recorded")
	default:
		return nil, fmt.Errorf("unknown action %q (use approve, skip, defer, drop, retry, feedback, or complete)", in.Action)
	}
	if in.Note != "" && act != "feedback" {
		summary += ": " + in.Note
	}
	c.UpdatedAt = now
	if _, err := s.DB.Exec(`UPDATE cases SET status=?, defer_until=?, wake_entity_key=?, wake_event_type=?,
		owner_harness=?, owner_thread_id=?, lease_expires_at=?, next_check_at=?, attempts=?, updated_at=? WHERE id=?`,
		c.Status, c.DeferUntil, c.WakeEntityKey, c.WakeEventType,
		c.OwnerHarness, c.OwnerThreadID, c.LeaseExpiresAt, c.NextCheckAt, c.Attempts, c.UpdatedAt, c.ID); err != nil {
		return nil, err
	}
	if err := s.appendEventLocked(c.ID, kind, actor, summary, detail); err != nil {
		return nil, err
	}
	if act == "retry" && detail["source"] == "pre-approval-verifier" && c.Status == StatusBlocked {
		_ = s.appendEventLocked(c.ID, "pre_approval_verify_dispatched", "shepherd",
			"Pre-approval verifier reached max retries (3); handing off to diagnosis",
			map[string]any{"attempts": c.Attempts, "reason": in.Note})
	}
	_ = s.renderQueueMDLocked()
	return c, nil
}

// CreateEventTree expands a life event title into a parent Case and linked dependency-tree child Cases.
func (s *Store) CreateEventTree(title, mandate, goalID string, steps []string) (*Case, []Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(title) == "" {
		return nil, nil, fmt.Errorf("event title is required")
	}
	if len(steps) == 0 {
		steps = []string{
			"Gather requirements and deadlines for " + title,
			"Prepare checklist and dependencies for " + title,
			"Verify completion of " + title,
		}
	}
	parent, _, err := s.openCaseLocked(Case{
		Title:    title,
		Mandate:  normalizeMandate(mandate),
		GoalID:   goalID,
		Priority: PriorityP1High,
		Status:   StatusQueued,
	})
	if err != nil {
		return nil, nil, err
	}
	children := []Case{}
	prevID := ""
	for _, step := range steps {
		step = strings.TrimSpace(step)
		if step == "" {
			continue
		}
		ch, _, err := s.openCaseLocked(Case{
			Title:     step,
			Mandate:   parent.Mandate,
			GoalID:    goalID,
			ParentID:  parent.ID,
			BlockedBy: prevID,
			Priority:  PriorityP2Normal,
			Status:    StatusQueued,
		})
		if err != nil {
			return parent, children, err
		}
		children = append(children, *ch)
		prevID = ch.ID
	}
	return parent, children, nil
}

// AppendEvent appends an immutable event to case_events.
func (s *Store) AppendEvent(caseID, kind, actor, summary string, detail map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendEventLocked(caseID, kind, actor, summary, detail)
}

func (s *Store) appendEventLocked(caseID, kind, actor, summary string, detail map[string]any) error {
	b := []byte("{}")
	if detail != nil {
		if enc, err := json.Marshal(detail); err == nil {
			b = enc
		}
	}
	_, err := s.DB.Exec(`INSERT INTO case_events(case_id, kind, actor, summary, detail_json, created_at)
		VALUES(?,?,?,?,?,?)`, caseID, kind, actor, summary, string(b), s.nowStamp())
	return err
}

// ListEvents returns append-only events for a Case.
func (s *Store) ListEvents(caseID string, limit int) ([]CaseEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.DB.Query(`SELECT id, case_id, kind, actor, summary, detail_json, created_at
		FROM case_events WHERE case_id=? ORDER BY id ASC LIMIT ?`, caseID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CaseEvent{}
	for rows.Next() {
		var ev CaseEvent
		if err := rows.Scan(&ev.ID, &ev.CaseID, &ev.Kind, &ev.Actor, &ev.Summary, &ev.DetailJSON, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// RenderQueueMD writes <dir>/QUEUE.md atomically from current Case state.
func (s *Store) RenderQueueMD() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.renderQueueMDLocked()
}

func (s *Store) renderQueueMDLocked() error {
	all, err := s.listCasesLocked(CaseFilter{Limit: 500})
	if err != nil {
		return err
	}
	now := s.nowStamp()
	sections := map[string][]Case{
		"running":   {},
		"waiting":   {},
		"needs_you": {},
		"queued":    {},
		"deferred":  {},
		"done":      {},
	}
	for _, c := range all {
		switch {
		case c.Status == StatusRunning:
			sections["running"] = append(sections["running"], c)
		case c.Status == StatusWaiting:
			sections["waiting"] = append(sections["waiting"], c)
		case c.Status == StatusBlocked || c.Status == StatusProposed:
			sections["needs_you"] = append(sections["needs_you"], c)
		case c.Status == StatusDone:
			sections["done"] = append(sections["done"], c)
		case c.Status == StatusDropped:
			continue
		case c.DeferUntil != "" && c.DeferUntil > now:
			sections["deferred"] = append(sections["deferred"], c)
		default:
			sections["queued"] = append(sections["queued"], c)
		}
	}
	var sb strings.Builder
	sb.WriteString("# Lifeline Queue\n\n")
	sb.WriteString(fmt.Sprintf("_Auto-generated from life.db at %s._\n\n", now))
	order := []struct {
		key, heading string
	}{
		{"running", "Running"},
		{"waiting", "Waiting"},
		{"needs_you", "Needs You"},
		{"queued", "Queued"},
		{"deferred", "Deferred"},
		{"done", "Done (Recent)"},
	}
	for _, sec := range order {
		items := sections[sec.key]
		if sec.key == "done" && len(items) > 25 {
			items = items[:25]
		}
		sb.WriteString(fmt.Sprintf("## %s (%d)\n\n", sec.heading, len(items)))
		if len(items) == 0 {
			sb.WriteString("- _(none)_\n\n")
			continue
		}
		for _, c := range items {
			extra := []string{c.Mandate, c.Priority}
			if c.GoalID != "" {
				extra = append(extra, "goal:"+c.GoalID)
			}
			if c.ValueUSD > 0 {
				extra = append(extra, fmt.Sprintf("$%.0f", c.ValueUSD))
			}
			if c.DueAt != "" {
				extra = append(extra, "due:"+c.DueAt)
			}
			if c.DeferUntil != "" && c.DeferUntil > now {
				extra = append(extra, "defer:"+c.DeferUntil)
			}
			if c.OwnerHarness != "" {
				extra = append(extra, "owner:"+c.OwnerHarness)
			}
			sb.WriteString(fmt.Sprintf("- **%s** [%s] %s\n", c.ID, strings.Join(extra, " | "), c.Title))
		}
		sb.WriteString("\n")
	}
	target := filepath.Join(s.Dir, "QUEUE.md")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, []byte(sb.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// ---- Facts (SQLite FTS5) ----

// UpsertFact inserts a new provenance-tagged fact into facts (automatically indexed in facts_fts).
func (s *Store) UpsertFact(f Fact) (*Fact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.upsertFactLocked(f)
}

func (s *Store) upsertFactLocked(f Fact) (*Fact, error) {
	f.FactText = strings.TrimSpace(f.FactText)
	if f.FactText == "" {
		return nil, fmt.Errorf("fact_text is required")
	}
	if f.Kind == "" {
		f.Kind = "fact"
	}
	if f.ObservedAt == "" {
		f.ObservedAt = s.nowStamp()
	}
	if f.Authority == "" {
		f.Authority = "observed"
	}
	if f.TrustLevel == "" {
		f.TrustLevel = "medium"
	}
	res, err := s.DB.Exec(`INSERT INTO facts(
		topic, kind, fact_text, source, observed_at, effective_at, authority, trust_level, superseded_by, expires_at
	) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		f.Topic, f.Kind, f.FactText, f.Source, f.ObservedAt, f.EffectiveAt,
		f.Authority, f.TrustLevel, f.SupersededBy, f.ExpiresAt)
	if err != nil {
		return nil, err
	}
	f.ID, _ = res.LastInsertId()
	return &f, nil
}

// RecallFacts queries active facts using SQLite FTS5 (when query != "") with safe fallback.
func (s *Store) RecallFacts(query, topic, kind string, limit int) ([]Fact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query = strings.TrimSpace(query)
	now := s.nowStamp()
	var rows *sql.Rows
	var err error
	if query != "" {
		ftsQuery := sanitizeFTSQuery(query)
		sqlStr := `SELECT f.id, f.topic, f.kind, f.fact_text, f.source, f.observed_at,
				f.effective_at, f.authority, f.trust_level, f.superseded_by, f.expires_at
			FROM facts f
			JOIN facts_fts ON facts_fts.rowid = f.id
			WHERE facts_fts MATCH ? AND f.superseded_by = '' AND (f.expires_at = '' OR f.expires_at > ?)`
		args := []any{ftsQuery, now}
		if topic != "" {
			sqlStr += " AND f.topic = ?"
			args = append(args, topic)
		}
		if kind != "" {
			sqlStr += " AND f.kind = ?"
			args = append(args, kind)
		}
		sqlStr += " ORDER BY bm25(facts_fts), f.observed_at DESC LIMIT ?"
		args = append(args, limit)
		rows, err = s.DB.Query(sqlStr, args...)
		if err != nil {
			// Fallback to LIKE search if user typed unusual FTS operators.
			like := "%" + query + "%"
			sqlFallback := `SELECT id, topic, kind, fact_text, source, observed_at,
					effective_at, authority, trust_level, superseded_by, expires_at
				FROM facts
				WHERE (fact_text LIKE ? OR topic LIKE ? OR source LIKE ?)
					AND superseded_by = '' AND (expires_at = '' OR expires_at > ?)`
			fargs := []any{like, like, like, now}
			if topic != "" {
				sqlFallback += " AND topic = ?"
				fargs = append(fargs, topic)
			}
			if kind != "" {
				sqlFallback += " AND kind = ?"
				fargs = append(fargs, kind)
			}
			sqlFallback += " ORDER BY observed_at DESC LIMIT ?"
			fargs = append(fargs, limit)
			rows, err = s.DB.Query(sqlFallback, fargs...)
		}
	} else {
		sqlStr := `SELECT id, topic, kind, fact_text, source, observed_at,
				effective_at, authority, trust_level, superseded_by, expires_at
			FROM facts WHERE superseded_by = '' AND (expires_at = '' OR expires_at > ?)`
		args := []any{now}
		if topic != "" {
			sqlStr += " AND topic = ?"
			args = append(args, topic)
		}
		if kind != "" {
			sqlStr += " AND kind = ?"
			args = append(args, kind)
		}
		sqlStr += " ORDER BY observed_at DESC LIMIT ?"
		args = append(args, limit)
		rows, err = s.DB.Query(sqlStr, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Fact{}
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.Topic, &f.Kind, &f.FactText, &f.Source, &f.ObservedAt,
			&f.EffectiveAt, &f.Authority, &f.TrustLevel, &f.SupersededBy, &f.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func sanitizeFTSQuery(q string) string {
	fields := strings.Fields(q)
	if len(fields) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.ReplaceAll(f, `"`, "")
		if f != "" {
			quoted = append(quoted, `"`+f+`"`)
		}
	}
	return strings.Join(quoted, " ")
}

// ---- Expectations (absence + presence Standing Orders) ----

// UpsertExpectation saves an expectation (absence check or presence standing order).
func (s *Store) UpsertExpectation(ex Expectation) (*Expectation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.upsertExpectationLocked(ex)
}

func (s *Store) upsertExpectationLocked(ex Expectation) (*Expectation, error) {
	ex.Title = strings.TrimSpace(ex.Title)
	if ex.Title == "" {
		return nil, fmt.Errorf("expectation title is required")
	}
	if ex.Mode == "" {
		ex.Mode = "absence"
	}
	if ex.Mode != "absence" && ex.Mode != "presence" {
		return nil, fmt.Errorf("invalid expectation mode %q (use absence or presence)", ex.Mode)
	}
	if ex.OnMatch == "" {
		ex.OnMatch = "open_case"
	}
	ex.Mandate = normalizeMandate(ex.Mandate)
	if ex.Status == "" {
		ex.Status = "active"
	}
	now := s.nowStamp()
	if ex.ID == "" {
		id, err := s.nextSeq("seq.expectation", "EX")
		if err != nil {
			return nil, err
		}
		ex.ID = id
	}
	if ex.CreatedAt == "" {
		ex.CreatedAt = now
	}
	ex.UpdatedAt = now
	_, err := s.DB.Exec(`INSERT INTO expectations(
		id, case_id, mode, title, entity_key, match_expr, expected_by, tolerance_sec,
		on_match, mandate, spend_envelope_usd, status, last_checked_at, created_at, updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		case_id=excluded.case_id, mode=excluded.mode, title=excluded.title,
		entity_key=excluded.entity_key, match_expr=excluded.match_expr,
		expected_by=excluded.expected_by, tolerance_sec=excluded.tolerance_sec,
		on_match=excluded.on_match, mandate=excluded.mandate,
		spend_envelope_usd=excluded.spend_envelope_usd, status=excluded.status,
		last_checked_at=excluded.last_checked_at, updated_at=excluded.updated_at`,
		ex.ID, ex.CaseID, ex.Mode, ex.Title, ex.EntityKey, ex.MatchExpr, ex.ExpectedBy, ex.ToleranceSec,
		ex.OnMatch, ex.Mandate, ex.SpendEnvelopeUSD, ex.Status, ex.LastCheckedAt, ex.CreatedAt, ex.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &ex, nil
}

// ListExpectations returns expectations filtered by optional status.
func (s *Store) ListExpectations(status string) ([]Expectation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listExpectationsLocked(status)
}

func (s *Store) listExpectationsLocked(status string) ([]Expectation, error) {
	q := `SELECT id, case_id, mode, title, entity_key, match_expr, expected_by, tolerance_sec,
		on_match, mandate, spend_envelope_usd, status, last_checked_at, created_at, updated_at
		FROM expectations`
	args := []any{}
	if status != "" {
		q += " WHERE status=?"
		args = append(args, status)
	}
	q += " ORDER BY updated_at DESC"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Expectation{}
	for rows.Next() {
		var ex Expectation
		if err := rows.Scan(&ex.ID, &ex.CaseID, &ex.Mode, &ex.Title, &ex.EntityKey, &ex.MatchExpr,
			&ex.ExpectedBy, &ex.ToleranceSec, &ex.OnMatch, &ex.Mandate, &ex.SpendEnvelopeUSD,
			&ex.Status, &ex.LastCheckedAt, &ex.CreatedAt, &ex.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, ex)
	}
	return out, rows.Err()
}

// ---- Runs ----

// RecordRun logs an execution run and its costs.
func (s *Store) RecordRun(r Run) (*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordRunLocked(r)
}

func (s *Store) recordRunLocked(r Run) (*Run, error) {
	if r.Role == "" {
		r.Role = "actor"
	}
	if r.CreatedAt == "" {
		r.CreatedAt = s.nowStamp()
	}
	res, err := s.DB.Exec(`INSERT INTO runs(
		case_id, role, harness, model_tier, thread_id, exit_status, input_tokens, api_usd, est_sub_usd, created_at
	) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		r.CaseID, r.Role, r.Harness, r.ModelTier, r.ThreadID, r.ExitStatus,
		r.InputTokens, r.APIUSD, r.EstSubUSD, r.CreatedAt)
	if err != nil {
		return nil, err
	}
	r.ID, _ = res.LastInsertId()
	return &r, nil
}

// ListRuns returns recent runs with optional case_id and harness filters.
func (s *Store) ListRuns(caseID, harness string, limit int) ([]Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	where := []string{"1=1"}
	args := []any{}
	if caseID != "" {
		where = append(where, "case_id=?")
		args = append(args, caseID)
	}
	if harness != "" {
		where = append(where, "harness=?")
		args = append(args, harness)
	}
	args = append(args, limit)
	rows, err := s.DB.Query(`SELECT id, case_id, role, harness, model_tier, thread_id, exit_status,
		input_tokens, api_usd, est_sub_usd, created_at
		FROM runs WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.ID, &r.CaseID, &r.Role, &r.Harness, &r.ModelTier, &r.ThreadID,
			&r.ExitStatus, &r.InputTokens, &r.APIUSD, &r.EstSubUSD, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- Notifications (Attention Budget) ----

// RecordNotification writes to the canonical notifications table, enforcing story_hash dedupe,
// non-p0 daily cap (<= 3/day), and quiet hours (22:00-08:00 local). p0_now breaks through.
// Returns (notification, shouldPush, error).
func (s *Store) RecordNotification(n Notification) (*Notification, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordNotificationLocked(n)
}

func (s *Store) recordNotificationLocked(n Notification) (*Notification, bool, error) {
	if n.Severity == "" {
		n.Severity = "normal"
	}
	if n.StoryHash == "" {
		n.StoryHash = HashString(n.CaseID + "|" + n.Title)
	}
	if n.ShortID == "" && n.CaseID != "" {
		n.ShortID = "#" + n.CaseID
	}
	nowT := s.clockNow()
	now := Stamp(nowT)
	if n.CreatedAt == "" {
		n.CreatedAt = now
	}
	// Deduplicate unchanged story_hash within 24h.
	since24 := Stamp(nowT.Add(-24 * time.Hour))
	var dup int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM notifications WHERE story_hash=? AND created_at>=?`, n.StoryHash, since24).Scan(&dup)
	if dup > 0 {
		return &n, false, nil
	}
	shouldPush := true
	if n.Severity != PriorityP0Now {
		dayStart := Stamp(time.Date(nowT.Year(), nowT.Month(), nowT.Day(), 0, 0, 0, 0, time.UTC))
		var sentToday int
		_ = s.DB.QueryRow(`SELECT COUNT(*) FROM notifications WHERE severity != 'p0_now' AND delivered_channel != '' AND created_at >= ?`, dayStart).Scan(&sentToday)
		localHour := nowT.In(time.Local).Hour()
		inQuiet := localHour >= 22 || localHour < 8
		if sentToday >= 3 || inQuiet {
			shouldPush = false
		}
	}
	res, err := s.DB.Exec(`INSERT INTO notifications(
		short_id, case_id, story_hash, severity, title, body, deep_link, delivered_channel, read_at, created_at
	) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		n.ShortID, n.CaseID, n.StoryHash, n.Severity, n.Title, n.Body, n.DeepLink, n.DeliveredChannel, n.ReadAt, n.CreatedAt)
	if err != nil {
		return nil, false, err
	}
	n.ID, _ = res.LastInsertId()
	return &n, shouldPush, nil
}

// ListNotifications returns recent notifications (optionally filtered by caseID) projected into NotificationSummary.
func (s *Store) ListNotifications(caseID string, limit int) ([]NotificationSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	query := `SELECT id, case_id, severity, title, body, deep_link, delivered_channel, created_at FROM notifications`
	var args []any
	if strings.TrimSpace(caseID) != "" {
		query += ` WHERE case_id=?`
		args = append(args, strings.TrimSpace(caseID))
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationSummary{}
	for rows.Next() {
		var ns NotificationSummary
		var ch string
		if err := rows.Scan(&ns.ID, &ns.CaseID, &ns.Severity, &ns.Title, &ns.Body, &ns.DeepLink, &ch, &ns.At); err != nil {
			return nil, err
		}
		ns.Channel = ch
		ns.Skipped = strings.HasPrefix(ch, "skipped")
		ns.Sent = ch != "" && !ns.Skipped
		ns.Deferred = ch == ""
		if isRawInternalToken(ns.Body) {
			ns.Body = ns.Title
		}
		out = append(out, ns)
	}
	return out, rows.Err()
}

func isRawInternalToken(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	switch low {
	case "", "outbound_human_contact", "ask_first", "policy_blocked", "harness_refusal",
		"spend_limit", "missing_fact", "auth_required", "no_progress", "tool_unavailable",
		"transient_error", "effect_unknown", "peer_payment_request", "completed":
		return true
	}
	if strings.HasPrefix(low, "outbound_human_contact:") && len(low) <= len("outbound_human_contact:")+2 {
		return true
	}
	return false
}

func prettyHarness(h string) string {
	switch strings.ToLower(strings.TrimSpace(h)) {
	case "claude-code-headless", "claude-code", "claude", "claude-desktop":
		return "Claude"
	case "codex-headless", "codex":
		return "Codex"
	case "antigravity-headless", "antigravity", "antigravity-app", "antigravity-cli", "agy":
		return "Antigravity"
	case "":
		return "Agent"
	default:
		s := strings.TrimSpace(h)
		return strings.ToUpper(s[:1]) + s[1:]
	}
}

func formatShortDate(raw string) string {
	if t, err := ParseTime(raw); err == nil {
		return t.In(time.Local).Format("Jan 2")
	}
	if len(raw) >= 10 {
		return raw[:10]
	}
	return raw
}

func stripRawTokenPrefix(s string) string {
	s = strings.TrimSpace(s)
	for _, pref := range []string{
		"outbound_human_contact:", "ask_first:", "policy_blocked:",
		"missing_fact:", "auth_required:", "peer_payment_request:",
	} {
		if strings.HasPrefix(strings.ToLower(s), pref) {
			return strings.TrimSpace(s[len(pref):])
		}
	}
	return s
}

// BuildCaseHumanView computes the plain-English bucket, ownership, summary, action needed,
// pre-approval verification state, and latest notification summary for a Case.
func (s *Store) BuildCaseHumanView(c Case) CaseHumanView {
	cfg := LoadConfig(s.Dir)
	evs, _ := s.ListEvents(c.ID, 120)
	sort.Slice(evs, func(i, j int) bool { return evs[i].ID < evs[j].ID })

	var latestExitID, latestApprovalID, latestPreVerifyDispatchedID int64
	var latestExitStatus, latestReasonCode, latestExitDetail string
	var approvalSummary, approvalWhyNeeded string
	var latestVerifySummary string
	var latestSkipOwnedRef string
	var dispatchedVerifierHarness string

	for _, ev := range evs {
		switch ev.Kind {
		case "exit":
			var d map[string]any
			if json.Unmarshal([]byte(ev.DetailJSON), &d) == nil {
				latestExitID = ev.ID
				latestExitStatus, _ = d["exit_status"].(string)
				latestReasonCode, _ = d["reason_code"].(string)
				latestExitDetail, _ = d["detail"].(string)
			}
		case "pre_approval_verify_dispatched":
			latestPreVerifyDispatchedID = ev.ID
			var d map[string]any
			if json.Unmarshal([]byte(ev.DetailJSON), &d) == nil {
				vh, _ := d["verifier_harness"].(string)
				sh, _ := d["suggested_harness"].(string)
				if pick := firstNonEmpty(vh, sh); pick != "" {
					dispatchedVerifierHarness = pick
				}
			}
		case "approval_verified":
			var d map[string]any
			if json.Unmarshal([]byte(ev.DetailJSON), &d) == nil {
				latestApprovalID = ev.ID
				approvalSummary, _ = d["summary"].(string)
				approvalWhyNeeded, _ = d["why_needed"].(string)
			} else {
				latestApprovalID = ev.ID
				approvalSummary = ev.Summary
			}
		case "verify":
			latestVerifySummary = strings.TrimSpace(ev.Summary)
		case "dispatch_skip":
			if idx := strings.Index(ev.Summary, "owned_by_existing_thread:"); idx >= 0 {
				rest := ev.Summary[idx+len("owned_by_existing_thread:"):]
				if end := strings.IndexAny(rest, "); "); end > 0 {
					rest = rest[:end]
				}
				latestSkipOwnedRef = strings.TrimSpace(rest)
			}
		}
	}

	preApprovalVerified := latestApprovalID > 0 && latestApprovalID > latestExitID
	nowStr := s.nowStamp()

	view := CaseHumanView{
		PreApprovalVerified: preApprovalVerified,
		WorkspaceRel:        "cases/" + c.ID,
		DeliverableFiles:    listCaseDeliverableFiles(s.Dir, c.ID, 8),
	}

	switch c.Status {
	case StatusRunning:
		view.Bucket = "working_now"
		view.WhoIsWorking = fmt.Sprintf("%s — working now", prettyHarness(firstNonEmpty(c.OwnerHarness, "Agent")))
		view.WhereWorking = fmt.Sprintf("%s · cases/%s/actor.log", prettyHarnessLocation(c.OwnerHarness), c.ID)
	case StatusWaiting:
		view.Bucket = "verifying"
		vh := alternateHarness(c.OwnerHarness, "")
		view.WhoIsWorking = fmt.Sprintf("%s — verifying completion proof", prettyHarness(vh))
		view.WhereWorking = fmt.Sprintf("%s · cases/%s/verify.log", prettyHarnessLocation(vh), c.ID)
	case StatusBlocked:
		if latestExitStatus == ExitPolicyBlocked &&
			!strings.EqualFold(strings.TrimSpace(latestReasonCode), "harness_refusal") &&
			strings.TrimSpace(cfg.VerifyCmd) != "" &&
			!preApprovalVerified {
			view.Bucket = "verifying"
			vh := alternateHarness(c.OwnerHarness, "")
			if latestPreVerifyDispatchedID > latestExitID && dispatchedVerifierHarness != "" {
				vh = dispatchedVerifierHarness
			} else if strings.TrimSpace(c.OwnerHarness) == "" && dispatchedVerifierHarness != "" {
				vh = dispatchedVerifierHarness
			}
			view.WhoIsWorking = fmt.Sprintf("%s — fact-checking draft before asking you", prettyHarness(vh))
			view.WhereWorking = fmt.Sprintf("%s · cases/%s/pre_approval_verify.log", prettyHarnessLocation(vh), c.ID)
		} else {
			view.Bucket = "needs_you"
			view.WhoIsWorking = "Paused — waiting on YOU"
			view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
		}
	case StatusQueued:
		if c.DeferUntil != "" && c.DeferUntil > nowStr {
			view.Bucket = "scheduled"
			view.WhoIsWorking = fmt.Sprintf("Scheduled — wakes %s", formatShortDate(c.DeferUntil))
			view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
		} else if c.NextCheckAt != "" && c.NextCheckAt > nowStr && latestSkipOwnedRef != "" {
			view.Bucket = "scheduled"
			view.WhoIsWorking = fmt.Sprintf("Handled by existing thread (%s)", latestSkipOwnedRef)
			view.WhereWorking = fmt.Sprintf("External thread · %s", latestSkipOwnedRef)
		} else {
			view.Bucket = "working_now"
			view.WhoIsWorking = "Queued — starting on next tick"
			view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
		}
	case StatusProposed:
		view.Bucket = "needs_you"
		view.WhoIsWorking = "Proposed — waiting on YOU"
		view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
	case StatusDone:
		view.Bucket = "done"
		view.WhoIsWorking = "Completed (verified)"
		view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
	case StatusDropped:
		view.Bucket = "dropped"
		view.WhoIsWorking = "Closed / dropped"
		view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
	default:
		view.Bucket = "working_now"
		view.WhoIsWorking = prettyHarness(c.OwnerHarness)
		view.WhereWorking = fmt.Sprintf("cases/%s/", c.ID)
	}

	// Plain-English summary: approval_verified.summary -> verify summary -> exit.detail -> cleaned title.
	// Never expose raw internal tokens like outbound_human_contact.
	switch {
	case preApprovalVerified && strings.TrimSpace(approvalSummary) != "" && !isRawInternalToken(approvalSummary):
		view.PlainSummary = strings.TrimSpace(approvalSummary)
	case c.Status == StatusDone && latestVerifySummary != "" && !strings.HasPrefix(latestVerifySummary, "Independent close verifier confirmed proof:"):
		view.PlainSummary = latestVerifySummary
	case strings.TrimSpace(stripRawTokenPrefix(latestExitDetail)) != "" && !isRawInternalToken(latestExitDetail):
		view.PlainSummary = strings.TrimSpace(stripRawTokenPrefix(latestExitDetail))
	default:
		view.PlainSummary = strings.TrimSpace(c.Title)
	}

	// WhatWasDone: prefer concise plain-English summary from cases/<id>/STATE.md, falling back to PlainSummary.
	if stateSummary := extractCaseStateSummary(s.Dir, c.ID); stateSummary != "" && !isRawInternalToken(stateSummary) {
		view.WhatWasDone = stateSummary
	} else {
		view.WhatWasDone = view.PlainSummary
	}

	// Action needed (only when human action is required).
	if strings.TrimSpace(approvalWhyNeeded) != "" && !isRawInternalToken(approvalWhyNeeded) && view.Bucket == "needs_you" {
		view.ActionNeeded = strings.TrimSpace(approvalWhyNeeded)
	} else if view.Bucket == "needs_you" {
		switch {
		case c.Status == StatusProposed:
			view.ActionNeeded = "Approve to start or drop"
		case latestExitStatus == ExitMissingFact:
			view.ActionNeeded = "Provide the missing information so work can continue"
		case latestExitStatus == ExitAuthRequired:
			view.ActionNeeded = "Complete sign-in or authorization so work can continue"
		default:
			view.ActionNeeded = "Review draft and approve, defer, or drop"
		}
	}

	// Attach latest notification summary for this Case.
	if notifs, err := s.ListNotifications(c.ID, 1); err == nil && len(notifs) > 0 {
		ns := notifs[0]
		ns.Body = stripRawTokenPrefix(ns.Body)
		if isRawInternalToken(ns.Body) {
			ns.Body = view.PlainSummary
		}
		view.LastNotified = &ns
	}
	return view
}

// BuildCasesOverview loads up to limit cases with Human views attached and computes counts_by_bucket.
func (s *Store) BuildCasesOverview(limit int) ([]Case, map[string]int) {
	counts := map[string]int{
		"needs_you":   0,
		"working_now": 0,
		"verifying":   0,
		"scheduled":   0,
		"done":        0,
		"dropped":     0,
	}
	if limit <= 0 {
		limit = 200
	}
	list, err := s.ListCases(CaseFilter{Limit: limit})
	if err != nil {
		return []Case{}, counts
	}
	for i := range list {
		hv := s.BuildCaseHumanView(list[i])
		list[i].Human = &hv
		counts[hv.Bucket]++
	}
	bucketRank := map[string]int{
		"needs_you":   0,
		"working_now": 1,
		"verifying":   2,
		"scheduled":   3,
		"done":        4,
		"dropped":     5,
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri := bucketRank[list[i].Human.Bucket]
		rj := bucketRank[list[j].Human.Bucket]
		if ri != rj {
			return ri < rj
		}
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
	return list, counts
}

// IsValidCaseID strictly validates a Case ID for safe filesystem path construction (no traversal).
func IsValidCaseID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || (i > 0 && (r == '-' || r == '_'))
		if !ok {
			return false
		}
	}
	return true
}

func prettyHarnessLocation(h string) string {
	low := strings.ToLower(strings.TrimSpace(h))
	switch low {
	case "claude-code-headless":
		return "Claude Code (headless)"
	case "claude-code", "claude", "claude-desktop":
		return "Claude Code"
	case "codex-headless":
		return "Codex (headless)"
	case "codex":
		return "Codex"
	case "antigravity-headless":
		return "Antigravity (headless)"
	case "antigravity", "antigravity-app", "antigravity-cli", "agy":
		return "Antigravity"
	case "":
		return "Agent"
	default:
		return prettyHarness(h)
	}
}

func listCaseDeliverableFiles(dir, caseID string, maxFiles int) []string {
	if !IsValidCaseID(caseID) || maxFiles <= 0 {
		return nil
	}
	base := filepath.Join(ExpandDir(dir), "cases", caseID)
	var out []string
	for _, sub := range []string{"drafts", "proof"} {
		entries, err := os.ReadDir(filepath.Join(base, sub))
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, sub+"/"+n)
			if len(out) >= maxFiles {
				return out
			}
		}
	}
	return out
}

func cleanMarkdownLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "-*•> ")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func extractCaseStateSummary(dir, caseID string) string {
	if !IsValidCaseID(caseID) {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(ExpandDir(dir), "cases", caseID, "STATE.md"))
	if err != nil || len(raw) == 0 {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	inFence := false
	inFrontmatter := false
	inPrioritySec := false
	var priorityLines []string
	var fallbackLines []string

	for i, ln := range lines {
		trim := strings.TrimSpace(ln)
		if i == 0 && trim == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if trim == "---" {
				inFrontmatter = false
			}
			continue
		}
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			continue
		}
		if inFence || trim == "" || strings.HasPrefix(trim, "<!--") || strings.HasPrefix(trim, "|---") || trim == "---" {
			continue
		}
		if strings.HasPrefix(trim, "#") {
			lowH := strings.ToLower(strings.TrimSpace(strings.TrimLeft(trim, "#")))
			inPrioritySec = strings.Contains(lowH, "status") ||
				strings.Contains(lowH, "summary") ||
				strings.Contains(lowH, "outcome") ||
				strings.Contains(lowH, "finding") ||
				strings.Contains(lowH, "deliverable") ||
				strings.Contains(lowH, "result")
			continue
		}
		if strings.HasPrefix(trim, "|") {
			continue
		}
		clean := cleanMarkdownLine(trim)
		if clean == "" || isRawInternalToken(clean) {
			continue
		}
		low := strings.ToLower(clean)
		if strings.HasPrefix(low, "case:") || strings.HasPrefix(low, "updated:") || strings.HasPrefix(low, "mandate:") {
			continue
		}
		if inPrioritySec && len(priorityLines) < 2 {
			priorityLines = append(priorityLines, clean)
		} else if len(fallbackLines) < 2 {
			fallbackLines = append(fallbackLines, clean)
		}
	}

	picked := priorityLines
	if len(picked) == 0 {
		picked = fallbackLines
	}
	if len(picked) == 0 {
		return ""
	}
	joined := strings.Join(picked, " ")
	if len(joined) > 260 {
		joined = strings.TrimSpace(joined[:257]) + "..."
	}
	return joined
}

func readTailBytes(path string, maxChars int) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return ""
	}
	s := strings.TrimSpace(string(data))
	if len(s) > maxChars {
		s = s[len(s)-maxChars:]
		if nl := strings.IndexByte(s, '\n'); nl >= 0 && nl < 200 {
			s = s[nl+1:]
		}
	}
	return strings.TrimSpace(s)
}

func isPreviewableTextExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".txt", ".json", ".yaml", ".yml", ".csv", ".log":
		return true
	default:
		return false
	}
}

// ReadCaseSummary safely reads STATE.md, drafts/* previews, proof/* metadata, and recent agent log tails
// for a single validated Case workspace under <dir>/cases/<caseID>/.
func (s *Store) ReadCaseSummary(caseID string) (*CaseWorkspaceSummary, error) {
	if !IsValidCaseID(caseID) {
		return nil, fmt.Errorf("invalid case id %q", caseID)
	}
	casesRoot := filepath.Clean(filepath.Join(ExpandDir(s.Dir), "cases"))
	wsDir := filepath.Clean(filepath.Join(casesRoot, caseID))
	relCheck, err := filepath.Rel(casesRoot, wsDir)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return nil, fmt.Errorf("invalid workspace path for %q", caseID)
	}

	out := &CaseWorkspaceSummary{
		CaseID:       caseID,
		WorkspaceRel: "cases/" + caseID,
		Deliverables: []WorkspaceFilePreview{},
		Proofs:       []WorkspaceFilePreview{},
		Logs:         []WorkspaceLogTail{},
	}

	if b, err := os.ReadFile(filepath.Join(wsDir, "STATE.md")); err == nil {
		txt := string(b)
		if len(txt) > 4000 {
			txt = txt[:4000] + "\n...[truncated]"
		}
		out.StateMD = txt
	}

	if entries, err := os.ReadDir(filepath.Join(wsDir, "drafts")); err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			full := filepath.Join(wsDir, "drafts", name)
			info, serr := os.Stat(full)
			if serr != nil {
				continue
			}
			item := WorkspaceFilePreview{
				Path:      "drafts/" + name,
				SizeBytes: info.Size(),
			}
			if isPreviewableTextExt(name) {
				if b, rerr := os.ReadFile(full); rerr == nil {
					pv := string(b)
					if len(pv) > 3000 {
						pv = pv[:3000] + "\n...[truncated]"
					}
					item.Preview = pv
				}
			}
			out.Deliverables = append(out.Deliverables, item)
		}
	}

	if entries, err := os.ReadDir(filepath.Join(wsDir, "proof")); err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			full := filepath.Join(wsDir, "proof", name)
			info, serr := os.Stat(full)
			if serr != nil {
				continue
			}
			out.Proofs = append(out.Proofs, WorkspaceFilePreview{
				Path:      "proof/" + name,
				SizeBytes: info.Size(),
			})
		}
	}

	for _, logName := range []string{"actor.log", "verify.log", "pre_approval_verify.log", "diagnose.log"} {
		if tail := readTailBytes(filepath.Join(wsDir, logName), 2500); tail != "" {
			out.Logs = append(out.Logs, WorkspaceLogTail{Name: logName, Tail: tail})
		}
	}
	return out, nil
}

func humanizeJobLabel(jobName string) string {
	raw := strings.TrimSpace(jobName)
	switch strings.ToLower(raw) {
	case "shepherd":
		return "Shepherd Loop"
	case "backup":
		return "Daily Backup"
	case "backfill":
		return "Historical Backfill"
	}
	raw = strings.TrimPrefix(raw, "collector:")
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '_' || r == '-' || r == ':' })
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	if len(parts) == 0 {
		return jobName
	}
	return strings.Join(parts, " ")
}

// BuildJobsSummary returns a clean sorted schedule and status summary of Shepherd & collector jobs.
func (s *Store) BuildJobsSummary() []JobSummary {
	jobs, err := s.ListJobs()
	if err != nil {
		return []JobSummary{}
	}
	out := make([]JobSummary, 0, len(jobs))
	for _, j := range jobs {
		running := j.LastStatus == "running" && j.LockPID > 1 && syscall.Kill(j.LockPID, 0) == nil
		out = append(out, JobSummary{
			JobName:     j.JobName,
			Label:       humanizeJobLabel(j.JobName),
			IntervalSec: j.IntervalSec,
			LastStatus:  j.LastStatus,
			LastError:   j.LastError,
			UpdatedAt:   j.UpdatedAt,
			NextRunAt:   j.NextRunAt,
			Running:     running,
		})
	}
	jobRank := func(name string) int {
		switch {
		case name == "shepherd":
			return 0
		case strings.HasPrefix(name, "collector:"):
			return 1
		case name == "backup":
			return 2
		default:
			return 3
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := jobRank(out[i].JobName), jobRank(out[j].JobName)
		if ri != rj {
			return ri < rj
		}
		return out[i].Label < out[j].Label
	})
	return out
}

// ListRecentActivity returns the last limit meaningful cross-case events (most recent first).
func (s *Store) ListRecentActivity(limit int) []RecentActivityItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 15
	}
	rows, err := s.DB.Query(`SELECT e.id, e.case_id, COALESCE(c.title, ''), e.kind, e.actor, e.summary, e.created_at
		FROM case_events e
		LEFT JOIN cases c ON c.id = e.case_id
		ORDER BY e.id DESC LIMIT ?`, limit*4)
	if err != nil {
		return []RecentActivityItem{}
	}
	defer rows.Close()
	out := make([]RecentActivityItem, 0, limit)
	lastKey := ""
	for rows.Next() {
		var it RecentActivityItem
		if err := rows.Scan(&it.ID, &it.CaseID, &it.CaseTitle, &it.Kind, &it.Actor, &it.Summary, &it.CreatedAt); err != nil {
			continue
		}
		if it.Kind == "lease_nudge" {
			continue
		}
		key := it.CaseID + "|" + it.Kind + "|" + it.Summary
		if it.Kind == "dispatch_skip" && key == lastKey {
			continue
		}
		lastKey = key
		it.Summary = stripRawTokenPrefix(it.Summary)
		if isRawInternalToken(it.Summary) {
			it.Summary = it.CaseTitle
		}
		out = append(out, it)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// ---- Improvements (Dual-Track: private | landline_infra) ----

// RecordImprovement inserts or updates an improvement entry.
func (s *Store) RecordImprovement(imp Improvement) (*Improvement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordImprovementLocked(imp)
}

func (s *Store) recordImprovementLocked(imp Improvement) (*Improvement, error) {
	imp.Title = strings.TrimSpace(imp.Title)
	if imp.Title == "" {
		return nil, fmt.Errorf("improvement title is required")
	}
	if imp.Kind == "" {
		imp.Kind = "playbook"
	}
	imp.TargetScope = normalizeScope(imp.TargetScope)
	if imp.Status == "" {
		imp.Status = "active"
	}
	now := s.nowStamp()
	if imp.ID == "" {
		id, err := s.nextSeq("seq.improvement", "I")
		if err != nil {
			return nil, err
		}
		imp.ID = id
	}
	if imp.CreatedAt == "" {
		imp.CreatedAt = now
	}
	imp.UpdatedAt = now
	_, err := s.DB.Exec(`INSERT INTO improvements(
		id, kind, target_scope, title, git_commit, metric_query, baseline_val, check_at, status, revert_cmd, created_at, updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		kind=excluded.kind, target_scope=excluded.target_scope, title=excluded.title,
		git_commit=excluded.git_commit, metric_query=excluded.metric_query,
		baseline_val=excluded.baseline_val, check_at=excluded.check_at,
		status=excluded.status, revert_cmd=excluded.revert_cmd, updated_at=excluded.updated_at`,
		imp.ID, imp.Kind, imp.TargetScope, imp.Title, imp.GitCommit, imp.MetricQuery,
		imp.BaselineVal, imp.CheckAt, imp.Status, imp.RevertCmd, imp.CreatedAt, imp.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &imp, nil
}

// ListImprovements lists improvements filtered by optional scope ("private"|"landline_infra") and status.
func (s *Store) ListImprovements(scope, status string, limit int) ([]Improvement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where := []string{"1=1"}
	args := []any{}
	if scope != "" && strings.ToLower(scope) != "all" {
		where = append(where, "target_scope=?")
		args = append(args, normalizeScope(scope))
	}
	if status != "" {
		where = append(where, "status=?")
		args = append(args, status)
	}
	args = append(args, limit)
	rows, err := s.DB.Query(`SELECT id, kind, target_scope, title, git_commit, metric_query, baseline_val,
		check_at, status, revert_cmd, created_at, updated_at
		FROM improvements WHERE `+strings.Join(where, " AND ")+` ORDER BY created_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Improvement{}
	for rows.Next() {
		var imp Improvement
		if err := rows.Scan(&imp.ID, &imp.Kind, &imp.TargetScope, &imp.Title, &imp.GitCommit,
			&imp.MetricQuery, &imp.BaselineVal, &imp.CheckAt, &imp.Status, &imp.RevertCmd,
			&imp.CreatedAt, &imp.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, imp)
	}
	return out, rows.Err()
}

// ---- Scorecard, Health, Goals, Quota, Resources ----

// Scorecard holds the 4 auditable weekly KPIs.
type Scorecard struct {
	WindowDays        int            `json:"window_days"`
	CreatedThisWeek   int            `json:"created_this_week"`
	VerifiedDollars   float64        `json:"verified_dollars"`
	AsksPerWeek       int            `json:"asks_per_week"`
	MissedCriticalDue int            `json:"missed_critical_due"`
	DuplicateEffects  int            `json:"duplicate_effects"`
	ZeroDefect        bool           `json:"zero_defect"`
	ByMandate         map[string]int `json:"by_mandate"`
}

// Scorecard computes the 4 auditable KPIs over the last `days` days (default 7).
func (s *Store) Scorecard(days int) Scorecard {
	s.mu.Lock()
	defer s.mu.Unlock()
	if days <= 0 {
		days = 7
	}
	now := s.clockNow()
	since := Stamp(now.Add(-time.Duration(days) * 24 * time.Hour))
	nowStr := Stamp(now)
	sc := Scorecard{
		WindowDays: days,
		ByMandate:  map[string]int{MandateCreate: 0, MandateProtect: 0, MandateCompound: 0},
	}
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM cases WHERE mandate='create' AND status='done' AND updated_at>=?`, since).Scan(&sc.CreatedThisWeek)
	_ = s.DB.QueryRow(`SELECT COALESCE(SUM(value_usd),0) FROM cases WHERE status='done' AND updated_at>=?`, since).Scan(&sc.VerifiedDollars)
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM cases WHERE status IN ('blocked','proposed') AND updated_at>=?`, since).Scan(&sc.AsksPerWeek)
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM cases WHERE priority='p0_now' AND status NOT IN ('done','dropped') AND due_at != '' AND due_at < ?`, nowStr).Scan(&sc.MissedCriticalDue)
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM case_events WHERE kind='effect_duplicate_blocked' AND created_at>=?`, since).Scan(&sc.DuplicateEffects)
	sc.ZeroDefect = sc.MissedCriticalDue == 0 && sc.DuplicateEffects == 0

	rows, err := s.DB.Query(`SELECT mandate, COUNT(*) FROM cases WHERE status NOT IN ('done','dropped') GROUP BY mandate`)
	if err == nil {
		for rows.Next() {
			var m string
			var cnt int
			if rows.Scan(&m, &cnt) == nil {
				sc.ByMandate[m] = cnt
			}
		}
		rows.Close()
	}
	return sc
}

// HealthReport summarizes database, lease, effect, and lock health.
type HealthReport struct {
	OK                  bool     `json:"ok"`
	SchemaVersion       int      `json:"schema_version"`
	SQLiteIntegrity     string   `json:"sqlite_integrity"`
	OpenCases           int      `json:"open_cases"`
	RunningCases        int      `json:"running_cases"`
	WaitingCases        int      `json:"waiting_cases"`
	BlockedCases        int      `json:"blocked_cases"`
	UnknownEffects      int      `json:"unknown_effects"`
	ActiveLocks         int      `json:"active_locks"`
	OverdueLeases       int      `json:"overdue_leases"`
	UnreadNotifications int      `json:"unread_notifications"`
	LastBackupAt        string   `json:"last_backup_at"`
	Issues              []string `json:"issues"`
}

// Health inspects life.db health and returns actionable issues.
func (s *Store) Health() HealthReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := HealthReport{
		OK:            true,
		SchemaVersion: SchemaVersion,
		Issues:        []string{},
	}
	_ = s.DB.QueryRow("PRAGMA quick_check").Scan(&h.SQLiteIntegrity)
	if h.SQLiteIntegrity != "ok" {
		h.OK = false
		h.Issues = append(h.Issues, "sqlite integrity check failed: "+h.SQLiteIntegrity)
	}
	now := s.nowStamp()
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM cases WHERE status NOT IN ('done','dropped')").Scan(&h.OpenCases)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM cases WHERE status='running'").Scan(&h.RunningCases)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM cases WHERE status='waiting'").Scan(&h.WaitingCases)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM cases WHERE status='blocked'").Scan(&h.BlockedCases)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM effects WHERE state='unknown'").Scan(&h.UnknownEffects)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM locks WHERE expires_at > ?", now).Scan(&h.ActiveLocks)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM cases WHERE status='running' AND lease_expires_at != '' AND lease_expires_at <= ?", now).Scan(&h.OverdueLeases)
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM notifications WHERE read_at = ''").Scan(&h.UnreadNotifications)
	h.LastBackupAt = s.GetKV("last_backup_at")

	if h.UnknownEffects > 0 {
		h.OK = false
		h.Issues = append(h.Issues, fmt.Sprintf("%d effect(s) in unknown state require reconciliation", h.UnknownEffects))
	}
	if h.OverdueLeases > 0 {
		h.Issues = append(h.Issues, fmt.Sprintf("%d running case(s) have overdue leases", h.OverdueLeases))
	}
	return h
}

// GoalView merges goals defined in <dir>/profile/goals.yaml with live Case stats from life.db.
type GoalView struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Mandate     string  `json:"mandate"`
	Target      string  `json:"target"`
	Metric      string  `json:"metric"`
	Status      string  `json:"status"`
	OpenCases   int     `json:"open_cases"`
	DoneCases   int     `json:"done_cases"`
	VerifiedUSD float64 `json:"verified_usd"`
}

// Goals reads <dir>/profile/goals.yaml (if present) and aggregates case stats per goal_id.
func (s *Store) Goals() []GoalView {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := parseSimpleGoalsYAML(filepath.Join(s.Dir, "profile", "goals.yaml"))
	byID := map[string]*GoalView{}
	order := []string{}
	for i := range goals {
		g := goals[i]
		byID[g.ID] = &g
		order = append(order, g.ID)
	}
	rows, err := s.DB.Query(`SELECT goal_id,
		SUM(CASE WHEN status NOT IN ('done','dropped') THEN 1 ELSE 0 END),
		SUM(CASE WHEN status = 'done' THEN 1 ELSE 0 END),
		COALESCE(SUM(CASE WHEN status = 'done' THEN value_usd ELSE 0 END), 0)
		FROM cases WHERE goal_id != '' GROUP BY goal_id`)
	if err == nil {
		for rows.Next() {
			var gid string
			var openC, doneC int
			var usd float64
			if rows.Scan(&gid, &openC, &doneC, &usd) == nil {
				g, ok := byID[gid]
				if !ok {
					g = &GoalView{ID: gid, Title: gid, Mandate: MandateCreate, Status: "active"}
					byID[gid] = g
					order = append(order, gid)
				}
				g.OpenCases = openC
				g.DoneCases = doneC
				g.VerifiedUSD = usd
			}
		}
		rows.Close()
	}
	out := make([]GoalView, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out
}

// parseSimpleGoalsYAML reads a simple YAML list of goals (id, title, mandate, target, metric, status)
// without requiring any third-party YAML dependency.
func parseSimpleGoalsYAML(path string) []GoalView {
	f, err := os.Open(path)
	if err != nil {
		return []GoalView{}
	}
	defer f.Close()
	out := []GoalView{}
	var cur *GoalView
	flush := func() {
		if cur != nil && cur.ID != "" {
			if cur.Title == "" {
				cur.Title = cur.ID
			}
			if cur.Mandate == "" {
				cur.Mandate = MandateCreate
			}
			if cur.Status == "" {
				cur.Status = "active"
			}
			out = append(out, *cur)
		}
		cur = nil
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || line == "goals:" {
			continue
		}
		if strings.HasPrefix(line, "- ") {
			flush()
			cur = &GoalView{}
			line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
		}
		if cur == nil {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		switch k {
		case "id":
			cur.ID = v
		case "title", "name":
			cur.Title = v
		case "mandate":
			cur.Mandate = normalizeMandate(v)
		case "target":
			cur.Target = v
		case "metric":
			cur.Metric = v
		case "status":
			cur.Status = v
		}
	}
	flush()
	return out
}

// QuotaSummary combines recorded runs spend with optional external telemetry (<dir>/telemetry/quota.json).
type QuotaSummary struct {
	APITodayUSD   float64           `json:"api_today_usd"`
	APIMonthUSD   float64           `json:"api_month_usd"`
	EstSubWeekUSD float64           `json:"est_sub_week_usd"`
	DailyCapUSD   float64           `json:"daily_cap_usd"`
	PacingBand    string            `json:"pacing_band"`
	Harnesses     []HarnessQuota    `json:"harnesses"`
	TopBurners    []QuotaBurnerItem `json:"top_burners"`
}

type HarnessQuota struct {
	Harness      string   `json:"harness"`
	RemainingPct *float64 `json:"remaining_pct"`
	EstSubUSD    float64  `json:"est_sub_usd"`
	Runs         int      `json:"runs"`
}

type QuotaBurnerItem struct {
	Label       string  `json:"label"`
	Harness     string  `json:"harness"`
	EstSubUSD   float64 `json:"est_sub_usd"`
	APIUSD      float64 `json:"api_usd"`
	Runs        int     `json:"runs"`
	Turns       int     `json:"turns,omitempty"`
	Tokens7dEst int64   `json:"tokens_7d_est,omitempty"`
}

// QuotaSummary aggregates runs table spend and overlays optional <dir>/telemetry/quota.json.
func (s *Store) QuotaSummary() QuotaSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := QuotaSummary{
		DailyCapUSD: 5.0,
		PacingBand:  "normal",
		Harnesses:   []HarnessQuota{},
		TopBurners:  []QuotaBurnerItem{},
	}
	now := s.clockNow()
	dayStart := Stamp(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC))
	monthStart := Stamp(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC))
	weekStart := Stamp(now.Add(-7 * 24 * time.Hour))

	_ = s.DB.QueryRow(`SELECT COALESCE(SUM(api_usd),0) FROM runs WHERE created_at>=?`, dayStart).Scan(&q.APITodayUSD)
	_ = s.DB.QueryRow(`SELECT COALESCE(SUM(api_usd),0) FROM runs WHERE created_at>=?`, monthStart).Scan(&q.APIMonthUSD)
	_ = s.DB.QueryRow(`SELECT COALESCE(SUM(est_sub_usd),0) FROM runs WHERE created_at>=?`, weekStart).Scan(&q.EstSubWeekUSD)

	rows, err := s.DB.Query(`SELECT harness, COUNT(*), COALESCE(SUM(est_sub_usd),0)
		FROM runs WHERE created_at>=? AND harness != '' GROUP BY harness ORDER BY SUM(est_sub_usd) DESC`, weekStart)
	if err == nil {
		for rows.Next() {
			var h HarnessQuota
			if rows.Scan(&h.Harness, &h.Runs, &h.EstSubUSD) == nil {
				q.Harnesses = append(q.Harnesses, h)
			}
		}
		rows.Close()
	}

	brows, err := s.DB.Query(`SELECT role, harness, COUNT(*), COALESCE(SUM(est_sub_usd),0), COALESCE(SUM(api_usd),0)
		FROM runs WHERE created_at>=? GROUP BY role, harness ORDER BY SUM(est_sub_usd)+SUM(api_usd) DESC LIMIT 8`, weekStart)
	if err == nil {
		for brows.Next() {
			var b QuotaBurnerItem
			if brows.Scan(&b.Label, &b.Harness, &b.Runs, &b.EstSubUSD, &b.APIUSD) == nil {
				q.TopBurners = append(q.TopBurners, b)
			}
		}
		brows.Close()
	}

	// Overlay external telemetry snapshot if produced by private scripts/quota.py via ingest.
	if raw, err := os.ReadFile(filepath.Join(s.Dir, "telemetry", "quota.json")); err == nil {
		var ext QuotaSummary
		if json.Unmarshal(raw, &ext) == nil {
			if ext.DailyCapUSD > 0 {
				q.DailyCapUSD = ext.DailyCapUSD
			}
			if ext.PacingBand != "" {
				q.PacingBand = ext.PacingBand
			}
			if ext.EstSubWeekUSD > q.EstSubWeekUSD {
				q.EstSubWeekUSD = ext.EstSubWeekUSD
			}
			if len(ext.Harnesses) > 0 {
				q.Harnesses = ext.Harnesses
			}
			if len(ext.TopBurners) > 0 {
				for i := range ext.TopBurners {
					if ext.TopBurners[i].Runs == 0 && ext.TopBurners[i].Turns > 0 {
						ext.TopBurners[i].Runs = ext.TopBurners[i].Turns
					}
				}
				q.TopBurners = ext.TopBurners
			}
		}
	}
	sort.Slice(q.Harnesses, func(i, j int) bool { return q.Harnesses[i].Harness < q.Harnesses[j].Harness })
	return q
}

// ResourcesSummary holds thin resource health telemetry written by external collectors.
type ResourcesSummary struct {
	UpdatedAt         string         `json:"updated_at"`
	RAMStatus         string         `json:"ram_status"`
	RAMUsedPct        float64        `json:"ram_used_pct"`
	DiskFreeGB        float64        `json:"disk_free_gb"`
	DiskUsedPct       float64        `json:"disk_used_pct"`
	CalendarBusyToday *int           `json:"calendar_busy_today"`
	CashSummary       string         `json:"cash_summary"`
	Raw               map[string]any `json:"raw"`
}

// ResourcesSummary reads <dir>/telemetry/resources.json if present, returning a clean default otherwise.
func (s *Store) ResourcesSummary() ResourcesSummary {
	res := ResourcesSummary{
		RAMStatus: "unknown",
		Raw:       map[string]any{},
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, "telemetry", "resources.json"))
	if err != nil {
		return res
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return res
	}
	if v, ok := m["updated_at"].(string); ok {
		res.UpdatedAt = v
	}
	if v, ok := m["ram_status"].(string); ok && v != "" {
		res.RAMStatus = v
	}
	if v, ok := m["ram_used_pct"].(float64); ok {
		res.RAMUsedPct = v
	}
	if v, ok := m["disk_free_gb"].(float64); ok {
		res.DiskFreeGB = v
	}
	if v, ok := m["disk_used_pct"].(float64); ok {
		res.DiskUsedPct = v
	}
	if v, ok := m["calendar_busy_today"].(float64); ok {
		n := int(v)
		res.CalendarBusyToday = &n
	}
	if v, ok := m["cash_summary"].(string); ok {
		res.CashSummary = v
	}
	if r, ok := m["raw"].(map[string]any); ok && r != nil {
		res.Raw = r
	}
	return res
}

// ListJobs returns all tracked jobs ordered by job_name.
func (s *Store) ListJobs() ([]Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.DB.Query(`SELECT job_name, interval_sec, next_run_at, lock_pid, last_status, last_error, updated_at
		FROM jobs ORDER BY job_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.JobName, &j.IntervalSec, &j.NextRunAt, &j.LockPID, &j.LastStatus, &j.LastError, &j.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// UpsertJob records job state in the jobs table.
func (s *Store) UpsertJob(j Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.UpdatedAt == "" {
		j.UpdatedAt = s.nowStamp()
	}
	_, err := s.DB.Exec(`INSERT INTO jobs(job_name, interval_sec, next_run_at, lock_pid, last_status, last_error, updated_at)
		VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(job_name) DO UPDATE SET
			interval_sec=excluded.interval_sec, next_run_at=excluded.next_run_at,
			lock_pid=excluded.lock_pid, last_status=excluded.last_status,
			last_error=excluded.last_error, updated_at=excluded.updated_at`,
		j.JobName, j.IntervalSec, j.NextRunAt, j.LockPID, j.LastStatus, j.LastError, j.UpdatedAt)
	return err
}

// GetJob returns a job record by name (nil if absent).
func (s *Store) GetJob(name string) *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	var j Job
	err := s.DB.QueryRow(`SELECT job_name, interval_sec, next_run_at, lock_pid, last_status, last_error, updated_at
		FROM jobs WHERE job_name=?`, name).Scan(
		&j.JobName, &j.IntervalSec, &j.NextRunAt, &j.LockPID, &j.LastStatus, &j.LastError, &j.UpdatedAt)
	if err != nil {
		return nil
	}
	return &j
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
