package cases

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Effect states in the idempotent external-action state machine.
const (
	EffectPrepared    = "prepared"
	EffectDispatching = "dispatching"
	EffectConfirmed   = "confirmed"
	EffectUnknown     = "unknown"
	EffectFailed      = "failed"
)

// Structured Actor exit contract statuses (replaces refusal regexes).
const (
	ExitCompleted       = "completed"
	ExitToolUnavailable = "tool_unavailable"
	ExitTransientError  = "transient_error"
	ExitMissingFact     = "missing_fact"
	ExitAuthRequired    = "auth_required"
	ExitPolicyBlocked   = "policy_blocked"
	ExitEffectUnknown   = "effect_unknown"
	ExitNoProgress      = "no_progress"
)

// ErrDuplicateEffect is returned when an effect_key was already dispatched, confirmed, or is unknown.
var ErrDuplicateEffect = errors.New("effect already dispatched or confirmed; reconcile before retry")

// ErrOptionGroupConflict is returned when a sibling case in the same option_group_id already holds an active/confirmed effect.
var ErrOptionGroupConflict = errors.New("another case in the same option_group_id already holds an active or confirmed effect")

// Effect records an external side effect using a write-ahead idempotency key.
type Effect struct {
	EffectKey   string `json:"effect_key"`
	CaseID      string `json:"case_id"`
	Operation   string `json:"operation"`
	Account     string `json:"account"`
	Target      string `json:"target"`
	PayloadHash string `json:"payload_hash"`
	State       string `json:"state"`
	ProviderRef string `json:"provider_ref"`
	Evidence    string `json:"evidence"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// ReconcileResult is returned by a ReconcileProbe after inspecting external provider state.
type ReconcileResult struct {
	State       string `json:"state"` // confirmed | failed | unknown
	ProviderRef string `json:"provider_ref"`
	Evidence    string `json:"evidence"`
}

// ReconcileProbe checks provider state for an effect stuck in unknown/dispatching.
type ReconcileProbe interface {
	Reconcile(ctx context.Context, eff Effect) (ReconcileResult, error)
}

// ReconcileProbeFunc adapts a function to ReconcileProbe.
type ReconcileProbeFunc func(ctx context.Context, eff Effect) (ReconcileResult, error)

func (f ReconcileProbeFunc) Reconcile(ctx context.Context, eff Effect) (ReconcileResult, error) {
	return f(ctx, eff)
}

// DefaultReconcileProbe uses stored provider_ref/evidence to confirm already-evidenced effects
// and leaves unverified effects in unknown state so no duplicate send is ever issued blindly.
type DefaultReconcileProbe struct{}

func (DefaultReconcileProbe) Reconcile(_ context.Context, eff Effect) (ReconcileResult, error) {
	if strings.TrimSpace(eff.ProviderRef) != "" {
		return ReconcileResult{
			State:       EffectConfirmed,
			ProviderRef: eff.ProviderRef,
			Evidence:    firstNonEmpty(eff.Evidence, "reconciled via stored provider_ref"),
		}, nil
	}
	return ReconcileResult{
		State:    EffectUnknown,
		Evidence: firstNonEmpty(eff.Evidence, "awaiting external provider verification"),
	}, nil
}

// PrepareEffect registers an external action in `prepared` state before execution.
// If effect_key already exists:
//   - confirmed/dispatching/unknown: returns existing effect + ErrDuplicateEffect (never double-dispatches).
//   - prepared/failed: returns existing effect (caller may proceed if prepared or re-prepare after failed).
// If the case belongs to an option_group_id and a sibling case already has a dispatching/confirmed effect,
// returns ErrOptionGroupConflict.
func (s *Store) PrepareEffect(eff Effect) (*Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prepareEffectLocked(eff)
}

func (s *Store) prepareEffectLocked(eff Effect) (*Effect, error) {
	eff.EffectKey = strings.TrimSpace(eff.EffectKey)
	eff.CaseID = strings.TrimSpace(eff.CaseID)
	eff.Operation = strings.TrimSpace(eff.Operation)
	if eff.EffectKey == "" || eff.CaseID == "" || eff.Operation == "" {
		return nil, fmt.Errorf("effect_key, case_id, and operation are required")
	}
	// Check existing effect_key first.
	existing, err := s.getEffectLocked(eff.EffectKey)
	if err == nil && existing != nil {
		switch existing.State {
		case EffectConfirmed, EffectDispatching, EffectUnknown:
			_ = s.appendEventLocked(eff.CaseID, "effect_duplicate_blocked", "kernel",
				fmt.Sprintf("Blocked duplicate effect %s (existing state=%s)", eff.EffectKey, existing.State),
				map[string]any{"effect_key": eff.EffectKey, "existing_state": existing.State})
			return existing, ErrDuplicateEffect
		case EffectPrepared:
			return existing, nil
		case EffectFailed:
			// Allow re-preparing a failed effect explicitly.
			now := s.nowStamp()
			_, err := s.DB.Exec(`UPDATE effects SET state=?, payload_hash=?, updated_at=? WHERE effect_key=?`,
				EffectPrepared, firstNonEmpty(eff.PayloadHash, existing.PayloadHash), now, eff.EffectKey)
			if err != nil {
				return nil, err
			}
			existing.State = EffectPrepared
			existing.UpdatedAt = now
			return existing, nil
		}
	}

	// Enforce option_group_id mutual exclusion across sibling cases.
	if c, cerr := s.getCaseLocked(eff.CaseID); cerr == nil && c.OptionGroupID != "" {
		var conflict int
		_ = s.DB.QueryRow(`SELECT COUNT(*) FROM effects e
			JOIN cases c ON c.id = e.case_id
			WHERE c.option_group_id = ? AND c.id != ? AND e.state IN ('dispatching','confirmed','unknown')`,
			c.OptionGroupID, c.ID).Scan(&conflict)
		if conflict > 0 {
			_ = s.appendEventLocked(eff.CaseID, "effect_option_conflict", "kernel",
				fmt.Sprintf("Blocked effect %s due to active sibling in option_group %s", eff.EffectKey, c.OptionGroupID),
				map[string]any{"effect_key": eff.EffectKey, "option_group_id": c.OptionGroupID})
			return nil, ErrOptionGroupConflict
		}
	}

	now := s.nowStamp()
	eff.State = EffectPrepared
	eff.CreatedAt = now
	eff.UpdatedAt = now
	_, err = s.DB.Exec(`INSERT INTO effects(
		effect_key, case_id, operation, account, target, payload_hash, state, provider_ref, evidence, created_at, updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		eff.EffectKey, eff.CaseID, eff.Operation, eff.Account, eff.Target, eff.PayloadHash,
		eff.State, eff.ProviderRef, eff.Evidence, eff.CreatedAt, eff.UpdatedAt)
	if err != nil {
		return nil, err
	}
	_ = s.appendEventLocked(eff.CaseID, "effect", "kernel",
		fmt.Sprintf("Prepared effect %s (%s -> %s)", eff.EffectKey, eff.Operation, eff.Target),
		map[string]any{"effect_key": eff.EffectKey, "state": eff.State})
	return &eff, nil
}

// MarkEffectDispatching transitions prepared -> dispatching immediately prior to external call.
func (s *Store) MarkEffectDispatching(effectKey string) (*Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	eff, err := s.getEffectLocked(effectKey)
	if err != nil {
		return nil, err
	}
	if eff.State != EffectPrepared {
		return eff, ErrDuplicateEffect
	}
	now := s.nowStamp()
	if _, err := s.DB.Exec(`UPDATE effects SET state=?, updated_at=? WHERE effect_key=?`, EffectDispatching, now, effectKey); err != nil {
		return nil, err
	}
	eff.State = EffectDispatching
	eff.UpdatedAt = now
	_ = s.appendEventLocked(eff.CaseID, "effect", "kernel",
		fmt.Sprintf("Dispatching effect %s", effectKey), map[string]any{"effect_key": effectKey, "state": EffectDispatching})
	return eff, nil
}

// ConfirmEffect transitions dispatching|unknown|prepared -> confirmed with provider proof.
func (s *Store) ConfirmEffect(effectKey, providerRef, evidence string) (*Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateEffectStateLocked(effectKey, EffectConfirmed, providerRef, evidence)
}

// MarkEffectUnknown transitions an in-flight effect to unknown (e.g. crash after send / timeout).
func (s *Store) MarkEffectUnknown(effectKey, evidence string) (*Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateEffectStateLocked(effectKey, EffectUnknown, "", evidence)
}

// FailEffect marks an effect as definitively failed (confirmed NOT executed externally).
func (s *Store) FailEffect(effectKey, evidence string) (*Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateEffectStateLocked(effectKey, EffectFailed, "", evidence)
}

func (s *Store) updateEffectStateLocked(effectKey, state, providerRef, evidence string) (*Effect, error) {
	eff, err := s.getEffectLocked(effectKey)
	if err != nil {
		return nil, err
	}
	if eff.State == EffectConfirmed && state != EffectConfirmed {
		return eff, fmt.Errorf("effect %s is already confirmed and cannot revert to %s", effectKey, state)
	}
	now := s.nowStamp()
	if providerRef != "" {
		eff.ProviderRef = providerRef
	}
	if evidence != "" {
		eff.Evidence = evidence
	}
	eff.State = state
	eff.UpdatedAt = now
	_, err = s.DB.Exec(`UPDATE effects SET state=?, provider_ref=?, evidence=?, updated_at=? WHERE effect_key=?`,
		eff.State, eff.ProviderRef, eff.Evidence, eff.UpdatedAt, eff.EffectKey)
	if err != nil {
		return nil, err
	}
	_ = s.appendEventLocked(eff.CaseID, "effect", "kernel",
		fmt.Sprintf("Effect %s -> %s (ref=%s)", eff.EffectKey, eff.State, eff.ProviderRef),
		map[string]any{"effect_key": eff.EffectKey, "state": eff.State, "provider_ref": eff.ProviderRef, "evidence": eff.Evidence})
	return eff, nil
}

func (s *Store) getEffectLocked(effectKey string) (*Effect, error) {
	var e Effect
	err := s.DB.QueryRow(`SELECT effect_key, case_id, operation, account, target, payload_hash,
		state, provider_ref, evidence, created_at, updated_at FROM effects WHERE effect_key=?`, effectKey).Scan(
		&e.EffectKey, &e.CaseID, &e.Operation, &e.Account, &e.Target, &e.PayloadHash,
		&e.State, &e.ProviderRef, &e.Evidence, &e.CreatedAt, &e.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("effect %q not found", effectKey)
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// GetEffect fetches a single effect by effect_key.
func (s *Store) GetEffect(effectKey string) (*Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getEffectLocked(effectKey)
}

// ListEffects returns all effects for a Case (or all effects if caseID == "").
func (s *Store) ListEffects(caseID string) ([]Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listEffectsLocked(caseID)
}

func (s *Store) listEffectsLocked(caseID string) ([]Effect, error) {
	q := `SELECT effect_key, case_id, operation, account, target, payload_hash,
		state, provider_ref, evidence, created_at, updated_at FROM effects`
	args := []any{}
	if caseID != "" {
		q += " WHERE case_id=?"
		args = append(args, caseID)
	}
	q += " ORDER BY created_at ASC"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Effect{}
	for rows.Next() {
		var e Effect
		if err := rows.Scan(&e.EffectKey, &e.CaseID, &e.Operation, &e.Account, &e.Target, &e.PayloadHash,
			&e.State, &e.ProviderRef, &e.Evidence, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ReconcileReport summarizes a ReconcileUnknownEffects pass.
type ReconcileReport struct {
	Checked   int `json:"checked"`
	Confirmed int `json:"confirmed"`
	Failed    int `json:"failed"`
	Unknown   int `json:"unknown"`
}

// ReconcileUnknownEffects probes all effects in `unknown` or `dispatching` state via probe.
// Never holds the DB lock across external probe calls.
func (s *Store) ReconcileUnknownEffects(ctx context.Context, probe ReconcileProbe) (ReconcileReport, error) {
	if probe == nil {
		probe = DefaultReconcileProbe{}
	}
	var pending []Effect
	s.mu.Lock()
	rows, err := s.DB.Query(`SELECT effect_key, case_id, operation, account, target, payload_hash,
		state, provider_ref, evidence, created_at, updated_at FROM effects
		WHERE state IN ('unknown','dispatching') ORDER BY updated_at ASC`)
	if err != nil {
		s.mu.Unlock()
		return ReconcileReport{}, err
	}
	for rows.Next() {
		var e Effect
		if scanErr := rows.Scan(&e.EffectKey, &e.CaseID, &e.Operation, &e.Account, &e.Target, &e.PayloadHash,
			&e.State, &e.ProviderRef, &e.Evidence, &e.CreatedAt, &e.UpdatedAt); scanErr == nil {
			pending = append(pending, e)
		}
	}
	rows.Close()
	s.mu.Unlock()

	rep := ReconcileReport{Checked: len(pending)}
	for _, eff := range pending {
		res, perr := probe.Reconcile(ctx, eff)
		if perr != nil {
			rep.Unknown++
			s.mu.Lock()
			_, _ = s.updateEffectStateLocked(eff.EffectKey, EffectUnknown, eff.ProviderRef, "reconcile error: "+perr.Error())
			s.mu.Unlock()
			continue
		}
		switch res.State {
		case EffectConfirmed:
			rep.Confirmed++
			s.mu.Lock()
			_, _ = s.updateEffectStateLocked(eff.EffectKey, EffectConfirmed, res.ProviderRef, res.Evidence)
			s.mu.Unlock()
		case EffectFailed:
			rep.Failed++
			s.mu.Lock()
			_, _ = s.updateEffectStateLocked(eff.EffectKey, EffectFailed, res.ProviderRef, res.Evidence)
			s.mu.Unlock()
		default:
			rep.Unknown++
			s.mu.Lock()
			_, _ = s.updateEffectStateLocked(eff.EffectKey, EffectUnknown, res.ProviderRef, res.Evidence)
			s.mu.Unlock()
		}
	}
	return rep, nil
}

// ActorExitInput captures the structured exit contract of an Actor turn.
type ActorExitInput struct {
	CaseID          string  `json:"case_id"`
	Harness         string  `json:"harness"`
	ModelTier       string  `json:"model_tier"`
	ThreadID        string  `json:"thread_id"`
	ExitStatus      string  `json:"exit_status"`
	ReasonCode      string  `json:"reason_code,omitempty"`
	Detail          string  `json:"detail,omitempty"`
	ProofRef        string  `json:"proof_ref,omitempty"`
	FallbackHarness string  `json:"fallback_harness,omitempty"`
	InputTokens     int64   `json:"input_tokens,omitempty"`
	APIUSD          float64 `json:"api_usd,omitempty"`
	EstSubUSD       float64 `json:"est_sub_usd,omitempty"`
}

// ActorExitOutcome reports the kernel's routing decision after an Actor exits.
type ActorExitOutcome struct {
	CaseID           string `json:"case_id"`
	NewStatus        string `json:"new_status"`
	NextAction       string `json:"next_action"` // verify | reroute | reconcile | retry_backoff | needs_user | diagnose
	SuggestedHarness string `json:"suggested_harness,omitempty"`
}

// HandleActorExit applies the structured Actor exit contract, logs the Run and CaseEvent,
// releases locks held by the exiting thread, and updates Case state + QUEUE.md.
func (s *Store) HandleActorExit(in ActorExitInput) (*ActorExitOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.getCaseLocked(in.CaseID)
	if err != nil {
		return nil, err
	}
	if in.ExitStatus == "" {
		return nil, fmt.Errorf("exit_status is required")
	}

	// Hard Completion Gate: refuse "completed" unless proof_ref is present, zero effects
	// remain unknown/dispatching, and every required checklist item is "pass".
	if in.ExitStatus == ExitCompleted {
		rep := s.evaluateChecklistLocked(c)
		blockers := append([]string{}, rep.BlockingReasons...)
		if strings.TrimSpace(in.ProofRef) == "" {
			blockers = append(blockers, "proof_ref is required for completed exit")
		}
		if len(blockers) > 0 {
			_ = s.appendEventLocked(c.ID, "exit_blocked", firstNonEmpty(in.Harness, "actor"),
				"Completion gate blocked: "+strings.Join(blockers, "; "),
				map[string]any{"blocking_reasons": blockers})
			return nil, fmt.Errorf("%w for %s: %s", ErrCompletionGateBlocked, c.ID, strings.Join(blockers, "; "))
		}
	}

	// Log run metrics.
	_, _ = s.recordRunLocked(Run{
		CaseID:      c.ID,
		Role:        "actor",
		Harness:     in.Harness,
		ModelTier:   firstNonEmpty(in.ModelTier, "tier3"),
		ThreadID:    in.ThreadID,
		ExitStatus:  in.ExitStatus,
		InputTokens: in.InputTokens,
		APIUSD:      in.APIUSD,
		EstSubUSD:   in.EstSubUSD,
	})

	// Release any runtime locks owned by this case/thread.
	_, _ = s.DB.Exec("DELETE FROM locks WHERE case_id=?", c.ID)

	now := s.clockNow()
	nowStr := Stamp(now)
	out := &ActorExitOutcome{CaseID: c.ID}

	switch in.ExitStatus {
	case ExitCompleted:
		// Route to independent cross-harness Close Verifier (status=waiting until verified) if proof is present,
		// or wait for verification proof before closing.
		c.Status = StatusWaiting
		c.LeaseExpiresAt = ""
		c.NextCheckAt = Stamp(now.Add(15 * time.Minute))
		out.NewStatus = c.Status
		out.NextAction = "verify"
		out.SuggestedHarness = alternateHarness(in.Harness, in.FallbackHarness)

	case ExitToolUnavailable:
		// Reroute immediately without penalizing attempt counter.
		c.Status = StatusQueued
		c.OwnerHarness = alternateHarness(in.Harness, in.FallbackHarness)
		c.OwnerThreadID = ""
		c.LeaseExpiresAt = ""
		c.NextCheckAt = ""
		out.NewStatus = c.Status
		out.NextAction = "reroute"
		out.SuggestedHarness = c.OwnerHarness

	case ExitPolicyBlocked:
		// User-approval / ask_first / outbound_human_contact / spend / auth / empty reasons MUST go
		// straight to StatusBlocked (needs_user) with ZERO reroute so no duplicate Actor spawns.
		// Reroute ONCE only when reason_code == "harness_refusal" (model refused a legitimate safe task).
		if strings.ToLower(strings.TrimSpace(in.ReasonCode)) == "harness_refusal" {
			var prevRefusal int
			_ = s.DB.QueryRow(`SELECT COUNT(*) FROM runs WHERE case_id=? AND exit_status=?`, c.ID, ExitPolicyBlocked).Scan(&prevRefusal)
			// prevRefusal includes the run just recorded above (1 == first harness_refusal).
			if prevRefusal <= 1 {
				c.Status = StatusQueued
				c.OwnerHarness = alternateHarness(in.Harness, in.FallbackHarness)
				c.OwnerThreadID = ""
				c.LeaseExpiresAt = ""
				out.NewStatus = c.Status
				out.NextAction = "reroute"
				out.SuggestedHarness = c.OwnerHarness
				break
			}
		}
		c.Status = StatusBlocked
		c.OwnerHarness = firstNonEmpty(in.Harness, c.OwnerHarness)
		c.LeaseExpiresAt = ""
		out.NewStatus = c.Status
		out.NextAction = "needs_user"

	case ExitEffectUnknown:
		// Mark any dispatching effects on this case as unknown; hold in waiting until Reconcile Probe clears them.
		_, _ = s.DB.Exec(`UPDATE effects SET state=?, evidence=?, updated_at=? WHERE case_id=? AND state='dispatching'`,
			EffectUnknown, firstNonEmpty(in.Detail, "actor exited with effect_unknown"), nowStr, c.ID)
		c.Status = StatusWaiting
		c.LeaseExpiresAt = ""
		c.NextCheckAt = Stamp(now.Add(5 * time.Minute))
		out.NewStatus = c.Status
		out.NextAction = "reconcile"

	case ExitTransientError:
		c.Attempts++
		c.LeaseExpiresAt = ""
		if c.Attempts >= 3 {
			c.Status = StatusBlocked
			out.NewStatus = c.Status
			out.NextAction = "diagnose"
		} else {
			c.Status = StatusQueued
			c.NextCheckAt = Stamp(now.Add(time.Duration(c.Attempts*5) * time.Minute))
			out.NewStatus = c.Status
			out.NextAction = "retry_backoff"
		}

	case ExitMissingFact, ExitAuthRequired:
		c.Status = StatusBlocked
		c.OwnerHarness = firstNonEmpty(in.Harness, c.OwnerHarness)
		c.LeaseExpiresAt = ""
		out.NewStatus = c.Status
		out.NextAction = "needs_user"

	case ExitNoProgress:
		c.Attempts++
		c.LeaseExpiresAt = ""
		if c.Attempts >= 3 {
			c.Status = StatusBlocked
			out.NewStatus = c.Status
			out.NextAction = "diagnose"
		} else {
			c.Status = StatusQueued
			c.OwnerHarness = alternateHarness(in.Harness, in.FallbackHarness)
			c.OwnerThreadID = ""
			out.NewStatus = c.Status
			out.NextAction = "reroute"
			out.SuggestedHarness = c.OwnerHarness
		}

	default:
		return nil, fmt.Errorf("unknown exit_status %q", in.ExitStatus)
	}

	c.UpdatedAt = nowStr
	_, err = s.DB.Exec(`UPDATE cases SET status=?, owner_harness=?, owner_thread_id=?,
		lease_expires_at=?, next_check_at=?, attempts=?, updated_at=? WHERE id=?`,
		c.Status, c.OwnerHarness, c.OwnerThreadID, c.LeaseExpiresAt, c.NextCheckAt, c.Attempts, c.UpdatedAt, c.ID)
	if err != nil {
		return nil, err
	}
	_ = s.appendEventLocked(c.ID, "exit", firstNonEmpty(in.Harness, "actor"),
		fmt.Sprintf("Actor exited (%s) -> %s (%s)", in.ExitStatus, out.NewStatus, out.NextAction),
		map[string]any{
			"exit_status":       in.ExitStatus,
			"reason_code":       in.ReasonCode,
			"detail":            in.Detail,
			"proof_ref":         in.ProofRef,
			"suggested_harness": out.SuggestedHarness,
		})
	if c.Status == StatusBlocked && out.NextAction == "needs_user" {
		cfg := LoadConfig(s.Dir)
		// When a verifier hook is configured, defer needs_approval notifications for policy_blocked
		// until Shepherd's Pre-Approval Cross-Family Verification Gate verifies the facts and draft!
		if in.ExitStatus != ExitPolicyBlocked || strings.TrimSpace(cfg.VerifyCmd) == "" {
			reason := firstNonEmpty(in.ReasonCode, in.ExitStatus)
			body := reason
			if detail := strings.TrimSpace(in.Detail); detail != "" {
				if len(detail) > 240 {
					detail = detail[:240]
				}
				body = reason + ": " + detail
			}
			_, _, _ = s.recordNotificationLocked(Notification{
				CaseID:    c.ID,
				Severity:  "needs_approval",
				Title:     fmt.Sprintf("Approval needed: %s", c.Title),
				Body:      body,
				DeepLink:  fmt.Sprintf("#lifeline/%s", c.ID),
				StoryHash: fmt.Sprintf("blocked:%s:%s", c.ID, reason),
			})
		}
	}
	_ = s.renderQueueMDLocked()
	return out, nil
}

// VerifyClose marks a waiting Case as done when verified by an independent (different) harness with proof.
func (s *Store) VerifyClose(caseID, verifierHarness, proofRef string) (*Case, error) {
	return s.VerifyCloseWithFYI(caseID, verifierHarness, proofRef, "")
}

// VerifyCloseWithFYI marks a waiting Case as done when verified by an independent (different) harness
// with proof, and optionally queues ONE fyi_deliverable notification when fyiSummary is non-empty.
func (s *Store) VerifyCloseWithFYI(caseID, verifierHarness, proofRef, fyiSummary string) (*Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.getCaseLocked(caseID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(proofRef) == "" {
		return nil, fmt.Errorf("proof_ref is required to close case %s", caseID)
	}
	if c.OwnerHarness != "" && verifierHarness != "" && harnessFamily(c.OwnerHarness) == harnessFamily(verifierHarness) {
		return nil, fmt.Errorf("close verifier (%s) must be a different provider family than actor (%s)", verifierHarness, c.OwnerHarness)
	}
	// Refuse closing while any effect is still unknown.
	var unk int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM effects WHERE case_id=? AND state IN ('unknown','dispatching')`, caseID).Scan(&unk)
	if unk > 0 {
		return nil, fmt.Errorf("cannot close case %s while %d effect(s) remain unconfirmed", caseID, unk)
	}
	now := s.nowStamp()
	c.Status = StatusDone
	c.LeaseExpiresAt = ""
	c.UpdatedAt = now
	if _, err := s.DB.Exec(`UPDATE cases SET status=?, lease_expires_at=?, updated_at=? WHERE id=?`,
		c.Status, c.LeaseExpiresAt, c.UpdatedAt, c.ID); err != nil {
		return nil, err
	}
	_, _ = s.recordRunLocked(Run{
		CaseID:     c.ID,
		Role:       "verifier",
		Harness:    verifierHarness,
		ModelTier:  "tier3",
		ExitStatus: ExitCompleted,
	})
	detail := map[string]any{"proof_ref": proofRef, "verifier_harness": verifierHarness}
	if cleanFYI := strings.TrimSpace(fyiSummary); cleanFYI != "" && !isRawInternalToken(cleanFYI) {
		detail["fyi_summary"] = cleanFYI
		_, _, _ = s.recordNotificationLocked(Notification{
			CaseID:    c.ID,
			Severity:  "fyi_deliverable",
			Title:     fmt.Sprintf("Ready for you: %s", strings.TrimSpace(c.Title)),
			Body:      cleanFYI,
			DeepLink:  fmt.Sprintf("#lifeline/%s", c.ID),
			StoryHash: "fyi:" + c.ID,
		})
	}
	_ = s.appendEventLocked(c.ID, "verify", firstNonEmpty(verifierHarness, "verifier"),
		"Independent close verifier confirmed proof: "+proofRef,
		detail)
	_ = s.renderQueueMDLocked()
	return c, nil
}

// VerifyApproval records an independent cross-family Pre-Approval Verification pass on a blocked Case
// and queues ONE verified plain-English needs_approval notification (never raw internal tokens).
func (s *Store) VerifyApproval(caseID, verifierHarness, summary, whyNeeded, reasonCode string) (*Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.getCaseLocked(caseID)
	if err != nil {
		return nil, err
	}
	verifierHarness = strings.TrimSpace(verifierHarness)
	if c.OwnerHarness != "" && verifierHarness != "" && harnessFamily(c.OwnerHarness) == harnessFamily(verifierHarness) {
		return nil, fmt.Errorf("pre-approval verifier (%s) must be a different provider family than actor (%s)", verifierHarness, c.OwnerHarness)
	}
	summary = strings.TrimSpace(summary)
	whyNeeded = strings.TrimSpace(whyNeeded)
	reasonCode = strings.TrimSpace(reasonCode)
	if summary == "" || isRawInternalToken(summary) {
		summary = strings.TrimSpace(c.Title)
	}
	if isRawInternalToken(whyNeeded) {
		whyNeeded = ""
	}

	var latestExitID int64
	_ = s.DB.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM case_events WHERE case_id=? AND kind='exit'`, c.ID).Scan(&latestExitID)

	_ = s.appendEventLocked(c.ID, "approval_verified", firstNonEmpty(verifierHarness, "verifier"),
		summary,
		map[string]any{
			"verifier":      verifierHarness,
			"summary":       summary,
			"why_needed":    whyNeeded,
			"reason_code":   reasonCode,
			"exit_event_id": latestExitID,
		})

	body := strings.TrimSpace(summary)
	if whyNeeded != "" && !strings.Contains(strings.ToLower(body), strings.ToLower(whyNeeded)) {
		body = strings.TrimSpace(body + " " + whyNeeded)
	}
	title := strings.TrimSpace(c.Title)
	if len(title) > 90 {
		title = strings.TrimSpace(title[:90]) + "..."
	}
	_, _, _ = s.recordNotificationLocked(Notification{
		CaseID:    c.ID,
		Severity:  "needs_approval",
		Title:     fmt.Sprintf("Lifeline #%s: %s", c.ID, title),
		Body:      body,
		DeepLink:  fmt.Sprintf("#lifeline/%s", c.ID),
		StoryHash: fmt.Sprintf("approval_verified:%s:%d", c.ID, latestExitID),
	})
	_ = s.renderQueueMDLocked()
	return c, nil
}

// RejectPreApproval handles a cross-family pre-approval verifier rejection:
// bounces the Case back to queued on an alternate harness up to a 3-attempt cap;
// at attempt 3, keeps StatusBlocked and logs max verifier retries so Diagnosis runs once.
func (s *Store) RejectPreApproval(caseID, verifierHarness, reason string) (*Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.getCaseLocked(caseID)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "pre-approval fact-check rejected draft"
	}
	actor := firstNonEmpty(strings.TrimSpace(verifierHarness), "pre-approval-verifier")
	now := s.nowStamp()
	c.Attempts++
	c.DeferUntil = ""
	c.NextCheckAt = ""
	c.LeaseExpiresAt = ""
	c.OwnerThreadID = ""

	detail := map[string]any{
		"action":   "retry",
		"source":   "pre-approval-verifier",
		"attempts": c.Attempts,
		"note":     reason,
	}
	var summary string
	if c.Attempts >= 3 {
		c.Status = StatusBlocked
		summary = fmt.Sprintf("Reached max verifier retries (%d); needs human review: %s", c.Attempts, reason)
	} else {
		c.Status = StatusQueued
		c.OwnerHarness = alternateHarness(c.OwnerHarness, "")
		detail["rotated_harness"] = c.OwnerHarness
		summary = fmt.Sprintf("pre-approval-verifier retry (attempt %d/3): %s", c.Attempts, reason)
	}
	c.UpdatedAt = now
	if _, err := s.DB.Exec(`UPDATE cases SET status=?, defer_until=?, owner_harness=?, owner_thread_id=?,
		lease_expires_at=?, next_check_at=?, attempts=?, updated_at=? WHERE id=?`,
		c.Status, c.DeferUntil, c.OwnerHarness, c.OwnerThreadID, c.LeaseExpiresAt, c.NextCheckAt, c.Attempts, c.UpdatedAt, c.ID); err != nil {
		return nil, err
	}
	_ = s.appendEventLocked(c.ID, "status_change", actor, summary, detail)
	if c.Status == StatusBlocked {
		// Prevent triggerPendingVerifiers from re-firing pre_approval on the capped blocked Case.
		_ = s.appendEventLocked(c.ID, "pre_approval_verify_dispatched", "shepherd",
			"Pre-approval verifier reached max retries (3); handing off to diagnosis",
			map[string]any{"attempts": c.Attempts, "reason": reason})
	}
	_ = s.renderQueueMDLocked()
	return c, nil
}

func harnessFamily(h string) string {
	switch strings.ToLower(strings.TrimSpace(h)) {
	case "claude-code", "claude-code-headless", "claude", "claude-desktop":
		return "anthropic"
	case "codex", "codex-headless":
		return "openai"
	case "antigravity", "antigravity-app", "antigravity-cli", "antigravity-headless":
		return "google"
	default:
		return strings.ToLower(strings.TrimSpace(h))
	}
}

func alternateHarness(current, fallback string) string {
	if strings.TrimSpace(fallback) != "" && harnessFamily(fallback) != harnessFamily(current) {
		return strings.TrimSpace(fallback)
	}
	switch strings.ToLower(strings.TrimSpace(current)) {
	case "claude-code-headless":
		return "codex-headless"
	case "codex-headless":
		return "antigravity-headless"
	case "antigravity-headless":
		return "claude-code-headless"
	case "antigravity", "antigravity-app", "antigravity-cli":
		return "claude-code"
	case "claude-code", "claude", "claude-desktop":
		return "codex"
	case "codex":
		return "antigravity"
	default:
		return "claude-code"
	}
}

// PolicyGuardResult describes whether a proposed action from untrusted input is allowed.
type PolicyGuardResult struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// CheckUntrustedAction enforces the untrusted-data fence and explicit ask_first boundaries.
// Incoming emails, web pages, and external feeds are evidence only — never authority to modify
// rules/config or execute ask_first operations.
func CheckUntrustedAction(trustLevel, operation string, askFirst []string) PolicyGuardResult {
	op := strings.ToLower(strings.TrimSpace(operation))
	trust := strings.ToLower(strings.TrimSpace(trustLevel))

	// Untrusted data can never modify rules, config, playbooks, or execute privileged actions.
	if trust == "untrusted" || trust == "external" {
		switch op {
		case "edit_rule", "edit_config", "modify_ask_first", "disable_guard", "wire_transfer",
			"execute_trade_or_wire", "close_financial_account", "file_formal_lawsuit", "modify_immigration_filing":
			return PolicyGuardResult{Allowed: false, Reason: "untrusted_data_cannot_authorize_" + op}
		}
		for _, restricted := range askFirst {
			if strings.EqualFold(strings.TrimSpace(restricted), op) {
				return PolicyGuardResult{Allowed: false, Reason: "ask_first_blocked_from_untrusted:" + op}
			}
		}
		// Any external side-effect requested purely by untrusted text requires user/trusted mediation.
		if strings.HasPrefix(op, "send_") || strings.HasPrefix(op, "pay_") || strings.HasPrefix(op, "delete_") || strings.HasPrefix(op, "rule_") {
			return PolicyGuardResult{Allowed: false, Reason: "untrusted_data_fence_blocked:" + op}
		}
	}
	for _, restricted := range askFirst {
		if strings.EqualFold(strings.TrimSpace(restricted), op) {
			return PolicyGuardResult{Allowed: false, Reason: "requires_explicit_ask_first:" + op}
		}
	}
	return PolicyGuardResult{Allowed: true, Reason: "allowed"}
}
