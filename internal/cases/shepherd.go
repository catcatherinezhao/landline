package cases

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Default runtime limits for the Shepherd kernel.
const (
	DefaultMaxRunningActors = 3
	DefaultLeaseTTL         = 15 * time.Minute
	DefaultLockTTL          = 15 * time.Minute
)

// ErrCapacityReached is returned when MaxRunningActors is already active.
var ErrCapacityReached = errors.New("global max running actors capacity reached")

// ErrResourceLocked is returned when a required resource lock (e.g., Chrome profile) is held by another case.
var ErrResourceLocked = errors.New("resource lock already held by another active case")

// ErrCaseBlocked is returned when a case cannot dispatch due to blocked_by, defer_until, unknown effects, or option_group conflict.
var ErrCaseBlocked = errors.New("case is not eligible for dispatch")

// Lock represents a runtime TTL lock in the locks table.
type Lock struct {
	ResourceKey   string `json:"resource_key"`
	CaseID        string `json:"case_id"`
	OwnerThreadID string `json:"owner_thread_id"`
	ExpiresAt     string `json:"expires_at"`
	CreatedAt     string `json:"created_at"`
}

// AcquireLock acquires a TTL lock for resourceKey (e.g. "chrome:Default").
// Re-acquiring by the same case_id refreshes the TTL. Expired locks are reclaimed automatically.
func (s *Store) AcquireLock(resourceKey, caseID, ownerThreadID string, ttl time.Duration) (*Lock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.acquireLockLocked(resourceKey, caseID, ownerThreadID, ttl)
}

func (s *Store) acquireLockLocked(resourceKey, caseID, ownerThreadID string, ttl time.Duration) (*Lock, error) {
	resourceKey = strings.TrimSpace(resourceKey)
	if resourceKey == "" || caseID == "" {
		return nil, fmt.Errorf("resource_key and case_id are required")
	}
	if ttl <= 0 {
		ttl = DefaultLockTTL
	}
	now := s.clockNow()
	nowStr := Stamp(now)
	expStr := Stamp(now.Add(ttl))

	// Purge expired lock for this resource first.
	_, _ = s.DB.Exec("DELETE FROM locks WHERE resource_key=? AND expires_at <= ?", resourceKey, nowStr)

	var cur Lock
	err := s.DB.QueryRow(`SELECT resource_key, case_id, owner_thread_id, expires_at, created_at
		FROM locks WHERE resource_key=?`, resourceKey).Scan(
		&cur.ResourceKey, &cur.CaseID, &cur.OwnerThreadID, &cur.ExpiresAt, &cur.CreatedAt)
	if err == nil {
		if cur.CaseID != caseID {
			return &cur, fmt.Errorf("%w: %s held by %s until %s", ErrResourceLocked, resourceKey, cur.CaseID, cur.ExpiresAt)
		}
		// Same case refreshes TTL.
		_, err = s.DB.Exec(`UPDATE locks SET owner_thread_id=?, expires_at=? WHERE resource_key=?`,
			ownerThreadID, expStr, resourceKey)
		if err != nil {
			return nil, err
		}
		cur.OwnerThreadID = ownerThreadID
		cur.ExpiresAt = expStr
		return &cur, nil
	}
	l := Lock{
		ResourceKey:   resourceKey,
		CaseID:        caseID,
		OwnerThreadID: ownerThreadID,
		ExpiresAt:     expStr,
		CreatedAt:     nowStr,
	}
	_, err = s.DB.Exec(`INSERT INTO locks(resource_key, case_id, owner_thread_id, expires_at, created_at)
		VALUES(?,?,?,?,?)`, l.ResourceKey, l.CaseID, l.OwnerThreadID, l.ExpiresAt, l.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// ReleaseLock releases resourceKey if owned by caseID (or unconditionally if caseID == "").
func (s *Store) ReleaseLock(resourceKey, caseID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if caseID == "" {
		_, err := s.DB.Exec("DELETE FROM locks WHERE resource_key=?", resourceKey)
		return err
	}
	_, err := s.DB.Exec("DELETE FROM locks WHERE resource_key=? AND case_id=?", resourceKey, caseID)
	return err
}

// ExpireLocks removes all locks whose expires_at <= now and returns how many were cleared.
func (s *Store) ExpireLocks() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expireLocksLocked()
}

func (s *Store) expireLocksLocked() int {
	res, err := s.DB.Exec("DELETE FROM locks WHERE expires_at <= ?", s.nowStamp())
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return int(n)
}

// ListLocks returns all active (unexpired) locks.
func (s *Store) ListLocks() ([]Lock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.DB.Query(`SELECT resource_key, case_id, owner_thread_id, expires_at, created_at
		FROM locks WHERE expires_at > ? ORDER BY resource_key ASC`, s.nowStamp())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Lock{}
	for rows.Next() {
		var l Lock
		if err := rows.Scan(&l.ResourceKey, &l.CaseID, &l.OwnerThreadID, &l.ExpiresAt, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// DispatchCase transitions a queued Case to running while enforcing:
//   - global cap (maxActors, default 3)
//   - optional Chrome profile lock (1 per profile, resource_key "chrome:<profile>")
//   - blocked_by dependency completion
//   - defer_until check
//   - zero unknown/dispatching effects on the case
//   - option_group_id mutual exclusion
func (s *Store) DispatchCase(caseID, harness, threadID, chromeProfile string, maxActors int, leaseTTL time.Duration) (*Case, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if maxActors <= 0 {
		maxActors = DefaultMaxRunningActors
	}
	if leaseTTL <= 0 {
		leaseTTL = DefaultLeaseTTL
	}
	s.expireLocksLocked()

	c, err := s.getCaseLocked(caseID)
	if err != nil {
		return nil, err
	}
	if c.Status != StatusQueued {
		return nil, fmt.Errorf("%w: case %s is in status %s", ErrCaseBlocked, c.ID, c.Status)
	}
	now := s.clockNow()
	nowStr := Stamp(now)
	if c.DeferUntil != "" && c.DeferUntil > nowStr {
		return nil, fmt.Errorf("%w: case %s is deferred until %s", ErrCaseBlocked, c.ID, c.DeferUntil)
	}
	if c.BlockedBy != "" {
		dep, derr := s.getCaseLocked(c.BlockedBy)
		if derr == nil && dep.Status != StatusDone {
			return nil, fmt.Errorf("%w: case %s is blocked by %s (%s)", ErrCaseBlocked, c.ID, dep.ID, dep.Status)
		}
	}
	// Do not dispatch while unconfirmed/unknown effects exist.
	var pendingEff int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM effects WHERE case_id=? AND state IN ('unknown','dispatching')`, c.ID).Scan(&pendingEff)
	if pendingEff > 0 {
		return nil, fmt.Errorf("%w: case %s has %d unconfirmed effect(s); reconcile first", ErrCaseBlocked, c.ID, pendingEff)
	}
	// Check option_group_id conflict with running or confirmed sibling.
	if c.OptionGroupID != "" {
		var sib int
		_ = s.DB.QueryRow(`SELECT COUNT(*) FROM cases WHERE option_group_id=? AND id!=? AND status='running'`,
			c.OptionGroupID, c.ID).Scan(&sib)
		if sib > 0 {
			return nil, fmt.Errorf("%w: sibling in option_group %s is already running", ErrOptionGroupConflict, c.OptionGroupID)
		}
	}
	// Global cap (max running actors).
	var running int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM cases WHERE status='running'`).Scan(&running)
	if running >= maxActors {
		return nil, fmt.Errorf("%w: %d/%d actors running", ErrCapacityReached, running, maxActors)
	}
	// Per-Chrome profile cap (1 per profile).
	if strings.TrimSpace(chromeProfile) != "" {
		if _, lerr := s.acquireLockLocked("chrome:"+strings.TrimSpace(chromeProfile), c.ID, threadID, leaseTTL); lerr != nil {
			return nil, lerr
		}
	}

	c.Status = StatusRunning
	c.OwnerHarness = firstNonEmpty(harness, c.OwnerHarness)
	c.OwnerThreadID = threadID
	c.LeaseExpiresAt = Stamp(now.Add(leaseTTL))
	c.UpdatedAt = nowStr
	if _, err := s.DB.Exec(`UPDATE cases SET status=?, owner_harness=?, owner_thread_id=?,
		lease_expires_at=?, updated_at=? WHERE id=?`,
		c.Status, c.OwnerHarness, c.OwnerThreadID, c.LeaseExpiresAt, c.UpdatedAt, c.ID); err != nil {
		return nil, err
	}
	_ = s.appendEventLocked(c.ID, "dispatch", firstNonEmpty(c.OwnerHarness, "shepherd"),
		fmt.Sprintf("Dispatched to %s (lease until %s)", c.OwnerHarness, c.LeaseExpiresAt),
		map[string]any{"harness": c.OwnerHarness, "thread_id": threadID, "chrome_profile": chromeProfile})
	_ = s.renderQueueMDLocked()
	return c, nil
}

// TickReport summarizes one Shepherd tick pass.
type TickReport struct {
	ExpiredLocks       int             `json:"expired_locks"`
	Reconciled         ReconcileReport `json:"reconciled"`
	LeasesNudged       int             `json:"leases_nudged"`
	LeasesFailedOver   int             `json:"leases_failed_over"`
	LeasesDiagnosed    int             `json:"leases_diagnosed"`
	DeferredWoken      int             `json:"deferred_woken"`
	ExpectationsFired  int             `json:"expectations_fired"`
	WaitingChased      int             `json:"waiting_chased"`
	Dispatched         int             `json:"dispatched"`
}

// Shepherd runs periodic lease checks, effect reconciliation, deferred wakes,
// expectation checks, and waiting chases.
type Shepherd struct {
	Store       *Store
	Probe       ReconcileProbe
	MaxActors   int
	LeaseTTL    time.Duration
	NudgeFunc   func(ctx context.Context, c Case) error
	DispatchFn  func(ctx context.Context, c Case) (harness, threadID, chromeProfile string, err error)
}

// NewShepherd constructs a Shepherd with sensible defaults.
func NewShepherd(st *Store) *Shepherd {
	return &Shepherd{
		Store:     st,
		Probe:     DefaultReconcileProbe{},
		MaxActors: DefaultMaxRunningActors,
		LeaseTTL:  DefaultLeaseTTL,
	}
}

// Tick executes one deterministic Shepherd pass.
func (sh *Shepherd) Tick(ctx context.Context) (TickReport, error) {
	rep := TickReport{}
	st := sh.Store
	if sh.MaxActors <= 0 {
		sh.MaxActors = DefaultMaxRunningActors
	}
	if sh.LeaseTTL <= 0 {
		sh.LeaseTTL = DefaultLeaseTTL
	}

	// 1. Expire stale TTL locks.
	rep.ExpiredLocks = st.ExpireLocks()

	// 2. Reconcile any unknown / stale dispatching effects before lease failover or dispatch.
	rec, err := st.ReconcileUnknownEffects(ctx, sh.Probe)
	if err != nil {
		return rep, err
	}
	rep.Reconciled = rec

	// 3. Check overdue running leases (15m default): nudge once -> failover after effects check -> attempt 3 diagnosis/blocked.
	now := st.clockNow()
	nowStr := Stamp(now)
	overdue := sh.findOverdueLeases(nowStr)
	for _, c := range overdue {
		nudges := sh.countCaseEvents(c.ID, "lease_nudge")
		if nudges == 0 && c.Attempts < 2 {
			// Nudge once and extend lease by one window.
			if sh.NudgeFunc != nil {
				_ = sh.NudgeFunc(ctx, c)
			}
			newExp := Stamp(now.Add(sh.LeaseTTL))
			st.mu.Lock()
			_, _ = st.DB.Exec(`UPDATE cases SET lease_expires_at=?, updated_at=? WHERE id=?`, newExp, nowStr, c.ID)
			_ = st.appendEventLocked(c.ID, "lease_nudge", "shepherd",
				fmt.Sprintf("Lease expired; nudged %s (%s), extended to %s", c.OwnerHarness, c.OwnerThreadID, newExp),
				map[string]any{"old_lease": c.LeaseExpiresAt, "new_lease": newExp})
			st.mu.Unlock()
			rep.LeasesNudged++
			continue
		}
		// Second expiry (or already retried): mark any dispatching effects unknown, reconcile, then fail over or diagnose.
		st.mu.Lock()
		_, _ = st.DB.Exec(`UPDATE effects SET state=?, evidence=?, updated_at=? WHERE case_id=? AND state='dispatching'`,
			EffectUnknown, "lease expired before confirmation", nowStr, c.ID)
		_, _ = st.DB.Exec("DELETE FROM locks WHERE case_id=?", c.ID)
		st.mu.Unlock()

		_, _ = st.ReconcileUnknownEffects(ctx, sh.Probe)

		st.mu.Lock()
		var stillUnknown int
		_ = st.DB.QueryRow(`SELECT COUNT(*) FROM effects WHERE case_id=? AND state='unknown'`, c.ID).Scan(&stillUnknown)
		nextAttempts := c.Attempts + 1
		if stillUnknown > 0 {
			// Cannot fail over blindly while an external effect is unknown: hold in waiting.
			_, _ = st.DB.Exec(`UPDATE cases SET status=?, lease_expires_at=?, attempts=?, updated_at=? WHERE id=?`,
				StatusWaiting, "", nextAttempts, nowStr, c.ID)
			_ = st.appendEventLocked(c.ID, "lease_hold", "shepherd",
				fmt.Sprintf("Lease expired with %d unknown effect(s); holding in waiting until reconciled", stillUnknown), nil)
			rep.LeasesFailedOver++
		} else if nextAttempts >= 3 {
			// Attempt 3 -> diagnosis / blocked.
			_, _ = st.DB.Exec(`UPDATE cases SET status=?, lease_expires_at=?, attempts=?, updated_at=? WHERE id=?`,
				StatusBlocked, "", nextAttempts, nowStr, c.ID)
			_ = st.appendEventLocked(c.ID, "lease_diagnose", "shepherd",
				fmt.Sprintf("Case reached %d attempts after lease expiry; routed to diagnosis", nextAttempts), nil)
			rep.LeasesDiagnosed++
		} else {
			// Safe failover to alternate harness.
			alt := alternateHarness(c.OwnerHarness, "")
			_, _ = st.DB.Exec(`UPDATE cases SET status=?, owner_harness=?, owner_thread_id=?,
				lease_expires_at=?, attempts=?, updated_at=? WHERE id=?`,
				StatusQueued, alt, "", "", nextAttempts, nowStr, c.ID)
			_ = st.appendEventLocked(c.ID, "lease_failover", "shepherd",
				fmt.Sprintf("Lease expired after nudge; safely failing over from %s to %s (attempt %d)", c.OwnerHarness, alt, nextAttempts),
				map[string]any{"from_harness": c.OwnerHarness, "to_harness": alt, "attempts": nextAttempts})
			rep.LeasesFailedOver++
		}
		_ = st.renderQueueMDLocked()
		st.mu.Unlock()
	}

	// 4. Wake deferred cases whose defer_until <= now.
	rep.DeferredWoken = sh.wakeDeferredByTime(nowStr)

	// 5. Evaluate active absence expectations past expected_by + tolerance_sec.
	rep.ExpectationsFired = sh.evaluateAbsenceExpectations(now)

	// 6. Chase waiting cases past next_check_at.
	rep.WaitingChased = sh.chaseWaitingCases(now)

	// 7. Optionally dispatch queued cases if DispatchFn is wired.
	if sh.DispatchFn != nil {
		queued, _ := st.ListCases(CaseFilter{Status: StatusQueued, Limit: 50})
		for _, c := range queued {
			if c.DeferUntil != "" && c.DeferUntil > nowStr {
				continue
			}
			if c.NextCheckAt != "" && c.NextCheckAt > nowStr {
				continue
			}
			harness, threadID, chromeProfile, derr := sh.DispatchFn(ctx, c)
			if derr != nil {
				continue
			}
			if _, err := st.DispatchCase(c.ID, harness, threadID, chromeProfile, sh.MaxActors, sh.LeaseTTL); err == nil {
				rep.Dispatched++
			} else if errors.Is(err, ErrCapacityReached) {
				break
			}
		}
	}

	_ = st.UpsertJob(Job{
		JobName:     "shepherd",
		IntervalSec: 60,
		NextRunAt:   Stamp(now.Add(60 * time.Second)),
		LockPID:     os.Getpid(),
		LastStatus:  "ok",
		UpdatedAt:   nowStr,
	})
	return rep, nil
}

func (sh *Shepherd) findOverdueLeases(nowStr string) []Case {
	sh.Store.mu.Lock()
	defer sh.Store.mu.Unlock()
	rows, err := sh.Store.DB.Query(`SELECT `+caseCols+` FROM cases
		WHERE status='running' AND lease_expires_at != '' AND lease_expires_at <= ?`, nowStr)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []Case{}
	for rows.Next() {
		if c, err := scanCase(rows); err == nil {
			out = append(out, *c)
		}
	}
	return out
}

func (sh *Shepherd) countCaseEvents(caseID, kind string) int {
	sh.Store.mu.Lock()
	defer sh.Store.mu.Unlock()
	var n int
	_ = sh.Store.DB.QueryRow(`SELECT COUNT(*) FROM case_events WHERE case_id=? AND kind=?`, caseID, kind).Scan(&n)
	return n
}

func (sh *Shepherd) wakeDeferredByTime(nowStr string) int {
	sh.Store.mu.Lock()
	defer sh.Store.mu.Unlock()
	rows, err := sh.Store.DB.Query(`SELECT id, defer_until FROM cases
		WHERE status IN ('queued','waiting') AND defer_until != '' AND defer_until <= ?`, nowStr)
	if err != nil {
		return 0
	}
	type pair struct{ id, until string }
	var due []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.id, &p.until) == nil {
			due = append(due, p)
		}
	}
	rows.Close()
	for _, p := range due {
		_, _ = sh.Store.DB.Exec(`UPDATE cases SET status='queued', defer_until='', updated_at=? WHERE id=?`, nowStr, p.id)
		_ = sh.Store.appendEventLocked(p.id, "wake", "shepherd",
			fmt.Sprintf("Woke deferred case (defer_until %s reached)", p.until), map[string]any{"trigger": "date"})
	}
	if len(due) > 0 {
		_ = sh.Store.renderQueueMDLocked()
	}
	return len(due)
}

func (sh *Shepherd) evaluateAbsenceExpectations(now time.Time) int {
	sh.Store.mu.Lock()
	defer sh.Store.mu.Unlock()
	active, err := sh.Store.listExpectationsLocked("active")
	if err != nil {
		return 0
	}
	nowStr := Stamp(now)
	fired := 0
	for _, ex := range active {
		if ex.Mode != "absence" || ex.ExpectedBy == "" {
			continue
		}
		expTime, perr := ParseTime(ex.ExpectedBy)
		if perr != nil {
			continue
		}
		deadline := expTime.Add(time.Duration(ex.ToleranceSec) * time.Second)
		if now.Before(deadline) {
			_, _ = sh.Store.DB.Exec(`UPDATE expectations SET last_checked_at=? WHERE id=?`, nowStr, ex.ID)
			continue
		}
		// Absence missed past tolerance: mark missed and open chase Case idempotently via dedupe_key.
		_, _ = sh.Store.DB.Exec(`UPDATE expectations SET status='missed', last_checked_at=?, updated_at=? WHERE id=?`,
			nowStr, nowStr, ex.ID)
		_, _, _ = sh.Store.openCaseLocked(Case{
			Mandate:   normalizeMandate(ex.Mandate),
			Title:     "Chase missing expectation: " + ex.Title,
			Priority:  PriorityP1High,
			Status:    StatusQueued,
			DedupeKey: "expectation:" + ex.ID,
			DueAt:     Stamp(now.Add(48 * time.Hour)),
		})
		fired++
	}
	return fired
}

func (sh *Shepherd) chaseWaitingCases(now time.Time) int {
	sh.Store.mu.Lock()
	defer sh.Store.mu.Unlock()
	nowStr := Stamp(now)
	rows, err := sh.Store.DB.Query(`SELECT id, next_check_at FROM cases
		WHERE status='waiting' AND next_check_at != '' AND next_check_at <= ?`, nowStr)
	if err != nil {
		return 0
	}
	type pair struct{ id, at string }
	var due []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.id, &p.at) == nil {
			due = append(due, p)
		}
	}
	rows.Close()
	nextCheck := Stamp(now.Add(24 * time.Hour))
	for _, p := range due {
		// Don't requeue if case still has unknown effects.
		var unk int
		_ = sh.Store.DB.QueryRow(`SELECT COUNT(*) FROM effects WHERE case_id=? AND state='unknown'`, p.id).Scan(&unk)
		if unk > 0 {
			_, _ = sh.Store.DB.Exec(`UPDATE cases SET next_check_at=?, updated_at=? WHERE id=?`, Stamp(now.Add(15*time.Minute)), nowStr, p.id)
			continue
		}
		_, _ = sh.Store.DB.Exec(`UPDATE cases SET status='queued', next_check_at=?, updated_at=? WHERE id=?`, nextCheck, nowStr, p.id)
		_ = sh.Store.appendEventLocked(p.id, "chase", "shepherd", "Waiting chase due; requeued for follow-up", nil)
	}
	if len(due) > 0 {
		_ = sh.Store.renderQueueMDLocked()
	}
	return len(due)
}

// WakeByEvent wakes deferred/waiting cases matching wake_entity_key (and optional wake_event_type),
// and triggers active `presence` Standing Orders matching entity_key.
func (s *Store) WakeByEvent(entityKey, eventType, summary string) (wokenCases []string, matchedExpectations []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entityKey = strings.TrimSpace(entityKey)
	if entityKey == "" {
		return nil, nil
	}
	nowStr := s.nowStamp()

	// 1. Wake matching deferred/waiting cases.
	rows, err := s.DB.Query(`SELECT id, wake_event_type FROM cases
		WHERE status IN ('queued','waiting') AND wake_entity_key=?`, entityKey)
	if err == nil {
		type item struct{ id, evType string }
		var items []item
		for rows.Next() {
			var it item
			if rows.Scan(&it.id, &it.evType) == nil {
				items = append(items, it)
			}
		}
		rows.Close()
		for _, it := range items {
			if it.evType != "" && eventType != "" && !strings.EqualFold(it.evType, eventType) {
				continue
			}
			_, _ = s.DB.Exec(`UPDATE cases SET status='queued', defer_until='', wake_entity_key='', wake_event_type='', updated_at=? WHERE id=?`,
				nowStr, it.id)
			_ = s.appendEventLocked(it.id, "wake", "event",
				fmt.Sprintf("Woke by event %s (%s): %s", entityKey, eventType, summary),
				map[string]any{"entity_key": entityKey, "event_type": eventType})
			wokenCases = append(wokenCases, it.id)
		}
	}

	// 2. Match active expectations (presence Standing Orders OR absence satisfaction).
	exList, _ := s.listExpectationsLocked("active")
	for _, ex := range exList {
		if !strings.EqualFold(ex.EntityKey, entityKey) {
			continue
		}
		if ex.Mode == "absence" {
			_, _ = s.DB.Exec(`UPDATE expectations SET status='matched', last_checked_at=?, updated_at=? WHERE id=?`,
				nowStr, nowStr, ex.ID)
			matchedExpectations = append(matchedExpectations, ex.ID)
			continue
		}
		// Presence Standing Order matched!
		_, _ = s.DB.Exec(`UPDATE expectations SET status='matched', last_checked_at=?, updated_at=? WHERE id=?`,
			nowStr, nowStr, ex.ID)
		if ex.OnMatch == "open_case" || ex.OnMatch == "execute_standing_order" {
			_, _, _ = s.openCaseLocked(Case{
				Mandate:   normalizeMandate(ex.Mandate),
				Title:     "Standing Order matched: " + ex.Title,
				Priority:  PriorityP0Now,
				Status:    StatusQueued,
				DedupeKey: "standing:" + ex.ID,
				ValueUSD:  ex.SpendEnvelopeUSD,
			})
		}
		matchedExpectations = append(matchedExpectations, ex.ID)
	}
	if len(wokenCases) > 0 || len(matchedExpectations) > 0 {
		_ = s.renderQueueMDLocked()
	}
	return wokenCases, matchedExpectations
}

// Serve runs the separate-process Shepherd daemon loop with an exclusive flock on cases-serve.lock.
func (sh *Shepherd) Serve(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	lockPath := filepath.Join(sh.Store.Dir, "cases-serve.lock")
	lf, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open shepherd lock: %w", err)
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lf.Close()
		return fmt.Errorf("another landline cases serve instance is already running for %s", sh.Store.Dir)
	}
	defer func() {
		_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
		lf.Close()
	}()
	pidPath := filepath.Join(sh.Store.Dir, "cases-serve.pid")
	_ = os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600)
	defer os.Remove(pidPath)

	// Run one immediate tick on boot.
	_, _ = sh.Tick(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_, _ = sh.Tick(ctx)
		}
	}
}

// DaemonStatus checks whether a separate `landline cases serve` process is alive for dir.
type DaemonStatus struct {
	Running  bool   `json:"running"`
	PID      int    `json:"pid"`
	LastTick string `json:"last_tick"`
}

// CheckDaemonStatus inspects cases-serve.pid and jobs["shepherd"].
func (s *Store) CheckDaemonStatus() DaemonStatus {
	ds := DaemonStatus{}
	if j := s.GetJob("shepherd"); j != nil {
		ds.LastTick = j.UpdatedAt
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, "cases-serve.pid"))
	if err != nil {
		return ds
	}
	var pid int
	if _, err := fmt.Sscan(strings.TrimSpace(string(b)), &pid); err == nil && pid > 1 {
		if syscall.Kill(pid, 0) == nil {
			ds.Running = true
			ds.PID = pid
		}
	}
	return ds
}

// IngestSummary summarizes records ingested via the collector JSONL protocol.
type IngestSummary struct {
	Cases         int      `json:"cases"`
	Facts         int      `json:"facts"`
	Expectations  int      `json:"expectations"`
	Runs          int      `json:"runs"`
	Notifications int      `json:"notifications"`
	Improvements  int      `json:"improvements"`
	Telemetry     int      `json:"telemetry"`
	Cursors       int      `json:"cursors"`
	Wakes         int      `json:"wakes"`
	Errors        []string `json:"errors,omitempty"`
}

// IngestJSONL parses newline-delimited collector JSON records and writes them into life.db / telemetry/.
// Supported record "type" values: case, fact, expectation, run, notification, improvement, quota, resources, cursor, wake_event.
func (s *Store) IngestJSONL(r io.Reader) (*IngestSummary, error) {
	sum := &IngestSummary{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var env struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: invalid JSON: %v", lineNo, err))
			continue
		}
		switch strings.ToLower(strings.TrimSpace(env.Type)) {
		case "case":
			var c Case
			if err := json.Unmarshal([]byte(line), &c); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
				continue
			}
			if _, _, err := s.OpenCase(c); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Cases++
			}
		case "fact":
			var f Fact
			if err := json.Unmarshal([]byte(line), &f); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
				continue
			}
			if _, err := s.UpsertFact(f); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Facts++
			}
		case "expectation":
			var ex Expectation
			if err := json.Unmarshal([]byte(line), &ex); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
				continue
			}
			if _, err := s.UpsertExpectation(ex); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Expectations++
			}
		case "run":
			var run Run
			if err := json.Unmarshal([]byte(line), &run); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
				continue
			}
			if _, err := s.RecordRun(run); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Runs++
			}
		case "notification":
			var n Notification
			if err := json.Unmarshal([]byte(line), &n); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
				continue
			}
			if _, _, err := s.RecordNotification(n); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Notifications++
			}
		case "improvement":
			var imp Improvement
			if err := json.Unmarshal([]byte(line), &imp); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
				continue
			}
			if _, err := s.RecordImprovement(imp); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Improvements++
			}
		case "quota":
			if err := writeTelemetryFile(s.Dir, "quota.json", []byte(line)); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Telemetry++
			}
		case "resources":
			if err := writeTelemetryFile(s.Dir, "resources.json", []byte(line)); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Telemetry++
			}
		case "cursor":
			var cur struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			}
			if err := json.Unmarshal([]byte(line), &cur); err != nil || cur.Key == "" {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: cursor requires key and value", lineNo))
				continue
			}
			if err := s.SetKV("cursor."+cur.Key, cur.Value); err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: %v", lineNo, err))
			} else {
				sum.Cursors++
			}
		case "wake_event":
			var ev struct {
				EntityKey string `json:"entity_key"`
				EventType string `json:"event_type"`
				Summary   string `json:"summary"`
			}
			if err := json.Unmarshal([]byte(line), &ev); err != nil || ev.EntityKey == "" {
				sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: wake_event requires entity_key", lineNo))
				continue
			}
			w, m := s.WakeByEvent(ev.EntityKey, ev.EventType, ev.Summary)
			sum.Wakes += len(w) + len(m)
		default:
			sum.Errors = append(sum.Errors, fmt.Sprintf("line %d: unknown record type %q", lineNo, env.Type))
		}
	}
	if err := sc.Err(); err != nil {
		return sum, err
	}
	return sum, nil
}

func writeTelemetryFile(dir, name string, data []byte) error {
	tdir := filepath.Join(dir, "telemetry")
	if err := os.MkdirAll(tdir, 0o700); err != nil {
		return err
	}
	target := filepath.Join(tdir, name)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
