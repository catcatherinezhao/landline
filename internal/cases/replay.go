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
	"time"
)

// ReplayStepResult records the outcome of one replay step.
type ReplayStepResult struct {
	Line   int    `json:"line"`
	Op     string `json:"op"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// ReplayReport is the structured result of running a synthetic replay fixture.
type ReplayReport struct {
	Fixture    string             `json:"fixture"`
	WorkDir    string             `json:"work_dir"`
	Passed     bool               `json:"passed"`
	Steps      int                `json:"steps"`
	Assertions int                `json:"assertions"`
	Failures   []string           `json:"failures,omitempty"`
	Log        []ReplayStepResult `json:"log,omitempty"`
}

type replayOp struct {
	Op string `json:"op"`

	// Clock ops
	At      string `json:"at,omitempty"`
	Seconds int    `json:"seconds,omitempty"`

	// Case / Action / Dispatch ops
	ID              string  `json:"id,omitempty"`
	CaseID          string  `json:"case_id,omitempty"`
	Title           string  `json:"title,omitempty"`
	Mandate         string  `json:"mandate,omitempty"`
	Priority        string  `json:"priority,omitempty"`
	Status          string  `json:"status,omitempty"`
	OptionGroupID   string  `json:"option_group_id,omitempty"`
	DedupeKey       string  `json:"dedupe_key,omitempty"`
	DeferUntil      string  `json:"defer_until,omitempty"`
	WakeEntityKey   string  `json:"wake_entity_key,omitempty"`
	WakeEventType   string  `json:"wake_event_type,omitempty"`
	Action          string  `json:"action,omitempty"`
	Note            string  `json:"note,omitempty"`
	Harness         string  `json:"harness,omitempty"`
	ThreadID        string  `json:"thread_id,omitempty"`
	ChromeProfile   string  `json:"chrome_profile,omitempty"`
	MaxActors       int     `json:"max_actors,omitempty"`
	LeaseSec        int     `json:"lease_sec,omitempty"`
	FallbackHarness string  `json:"fallback_harness,omitempty"`

	// Effect / Probe ops
	EffectKey   string `json:"effect_key,omitempty"`
	Operation   string `json:"operation,omitempty"`
	Account     string `json:"account,omitempty"`
	Target      string `json:"target,omitempty"`
	PayloadHash string `json:"payload_hash,omitempty"`
	State       string `json:"state,omitempty"`
	ProviderRef string `json:"provider_ref,omitempty"`
	Evidence    string `json:"evidence,omitempty"`

	// Actor Exit / Verify ops
	ExitStatus string `json:"exit_status,omitempty"`
	ReasonCode string `json:"reason_code,omitempty"`
	Detail     string `json:"detail,omitempty"`
	ProofRef   string `json:"proof_ref,omitempty"`

	// Policy guard ops
	TrustLevel string   `json:"trust_level,omitempty"`
	AskFirst   []string `json:"ask_first,omitempty"`

	// Expectation / Wake ops
	Mode             string  `json:"mode,omitempty"`
	EntityKey        string  `json:"entity_key,omitempty"`
	EventType        string  `json:"event_type,omitempty"`
	ExpectedBy       string  `json:"expected_by,omitempty"`
	ToleranceSec     int     `json:"tolerance_sec,omitempty"`
	OnMatch          string  `json:"on_match,omitempty"`
	SpendEnvelopeUSD float64 `json:"spend_envelope_usd,omitempty"`

	// Expected error / assertion fields
	ExpectErr         string `json:"expect_err,omitempty"`
	ExpectAllowed     *bool  `json:"expect_allowed,omitempty"`
	ExpectCaseStatus  string `json:"expect_case_status,omitempty"`
	ExpectCaseHarness string `json:"expect_case_harness,omitempty"`
	ExpectCaseCount   *int   `json:"expect_case_count,omitempty"`
	ExpectEffectState string `json:"expect_effect_state,omitempty"`
	ExpectEffectCount *int   `json:"expect_effect_count,omitempty"`
	ExpectExpStatus   string `json:"expect_expectation_status,omitempty"`
	ExpectAttempts    *int   `json:"expect_attempts,omitempty"`
	ExpectDeferEmpty  *bool  `json:"expect_defer_empty,omitempty"`
}

// ReplayFile runs a JSONL synthetic fixture file inside an isolated directory.
// If workDir is empty, a fresh temp directory is created and removed after execution.
func ReplayFile(fixturePath, workDir string) (*ReplayReport, error) {
	f, err := os.Open(fixturePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rep, err := Replay(f, filepath.Base(fixturePath), workDir)
	return rep, err
}

// Replay executes a deterministic replay fixture stream.
func Replay(r io.Reader, name, workDir string) (*ReplayReport, error) {
	cleanup := false
	if strings.TrimSpace(workDir) == "" {
		tmp, err := os.MkdirTemp("", "landline-cases-replay-*")
		if err != nil {
			return nil, err
		}
		workDir = tmp
		cleanup = true
	}
	if cleanup {
		defer os.RemoveAll(workDir)
	}
	st, err := Open(workDir)
	if err != nil {
		return nil, err
	}
	defer st.Close()

	clock := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return clock })

	// Scripted probe responses keyed by effect_key.
	probeResponses := map[string]ReconcileResult{}
	probe := ReconcileProbeFunc(func(_ context.Context, eff Effect) (ReconcileResult, error) {
		if res, ok := probeResponses[eff.EffectKey]; ok {
			return res, nil
		}
		return DefaultReconcileProbe{}.Reconcile(context.Background(), eff)
	})

	sh := NewShepherd(st)
	sh.Probe = probe
	sh.IgnoreConfig = true

	rep := &ReplayReport{
		Fixture: name,
		WorkDir: workDir,
		Passed:  true,
	}
	failStep := func(line int, op, msg string) {
		rep.Passed = false
		rep.Failures = append(rep.Failures, fmt.Sprintf("line %d (%s): %s", line, op, msg))
		rep.Log = append(rep.Log, ReplayStepResult{Line: line, Op: op, OK: false, Detail: msg})
	}
	passStep := func(line int, op, msg string) {
		rep.Log = append(rep.Log, ReplayStepResult{Line: line, Op: op, OK: true, Detail: msg})
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		var step replayOp
		if err := json.Unmarshal([]byte(raw), &step); err != nil {
			failStep(lineNo, "parse", err.Error())
			continue
		}
		rep.Steps++
		ctx := context.Background()

		switch step.Op {
		case "set_time":
			t, perr := ParseTime(step.At)
			if perr != nil {
				failStep(lineNo, step.Op, perr.Error())
				continue
			}
			clock = t
			passStep(lineNo, step.Op, Stamp(clock))

		case "advance":
			clock = clock.Add(time.Duration(step.Seconds) * time.Second)
			passStep(lineNo, step.Op, Stamp(clock))

		case "open_case":
			c, _, cerr := st.OpenCase(Case{
				ID:            step.ID,
				Title:         step.Title,
				Mandate:       step.Mandate,
				Priority:      step.Priority,
				Status:        step.Status,
				OptionGroupID: step.OptionGroupID,
				DedupeKey:     step.DedupeKey,
				DeferUntil:    step.DeferUntil,
				WakeEntityKey: step.WakeEntityKey,
				WakeEventType: step.WakeEventType,
			})
			if cerr != nil {
				failStep(lineNo, step.Op, cerr.Error())
				continue
			}
			passStep(lineNo, step.Op, c.ID)

		case "action":
			_, aerr := st.ApplyAction(step.CaseID, ActionInput{
				Action:        step.Action,
				DeferUntil:    step.DeferUntil,
				WakeEntityKey: step.WakeEntityKey,
				WakeEventType: step.WakeEventType,
				Note:          step.Note,
			})
			if aerr != nil {
				failStep(lineNo, step.Op, aerr.Error())
				continue
			}
			passStep(lineNo, step.Op, step.Action)

		case "dispatch":
			lease := time.Duration(step.LeaseSec) * time.Second
			if lease <= 0 {
				lease = DefaultLeaseTTL
			}
			_, derr := st.DispatchCase(step.CaseID, step.Harness, step.ThreadID, step.ChromeProfile, step.MaxActors, lease)
			if !checkExpectedErr(derr, step.ExpectErr) {
				failStep(lineNo, step.Op, fmt.Sprintf("err=%v, expect_err=%q", derr, step.ExpectErr))
				continue
			}
			if step.ExpectErr != "" {
				rep.Assertions++
			}
			passStep(lineNo, step.Op, fmt.Sprintf("case=%s err=%v", step.CaseID, derr))

		case "prepare_effect":
			_, perr := st.PrepareEffect(Effect{
				EffectKey:   step.EffectKey,
				CaseID:      step.CaseID,
				Operation:   step.Operation,
				Account:     step.Account,
				Target:      step.Target,
				PayloadHash: step.PayloadHash,
			})
			if !checkExpectedErr(perr, step.ExpectErr) {
				failStep(lineNo, step.Op, fmt.Sprintf("err=%v, expect_err=%q", perr, step.ExpectErr))
				continue
			}
			if step.ExpectErr != "" {
				rep.Assertions++
			}
			passStep(lineNo, step.Op, fmt.Sprintf("effect=%s err=%v", step.EffectKey, perr))

		case "dispatch_effect":
			_, derr := st.MarkEffectDispatching(step.EffectKey)
			if !checkExpectedErr(derr, step.ExpectErr) {
				failStep(lineNo, step.Op, fmt.Sprintf("err=%v, expect_err=%q", derr, step.ExpectErr))
				continue
			}
			if step.ExpectErr != "" {
				rep.Assertions++
			}
			passStep(lineNo, step.Op, step.EffectKey)

		case "confirm_effect":
			_, cerr := st.ConfirmEffect(step.EffectKey, step.ProviderRef, step.Evidence)
			if cerr != nil {
				failStep(lineNo, step.Op, cerr.Error())
				continue
			}
			passStep(lineNo, step.Op, step.EffectKey)

		case "probe_script":
			probeResponses[step.EffectKey] = ReconcileResult{
				State:       step.State,
				ProviderRef: step.ProviderRef,
				Evidence:    step.Evidence,
			}
			passStep(lineNo, step.Op, fmt.Sprintf("%s -> %s", step.EffectKey, step.State))

		case "actor_exit":
			out, eerr := st.HandleActorExit(ActorExitInput{
				CaseID:          step.CaseID,
				Harness:         step.Harness,
				ThreadID:        step.ThreadID,
				ExitStatus:      step.ExitStatus,
				ReasonCode:      step.ReasonCode,
				Detail:          step.Detail,
				ProofRef:        step.ProofRef,
				FallbackHarness: step.FallbackHarness,
			})
			if eerr != nil {
				failStep(lineNo, step.Op, eerr.Error())
				continue
			}
			passStep(lineNo, step.Op, fmt.Sprintf("new_status=%s next=%s", out.NewStatus, out.NextAction))

		case "verify_close":
			_, verr := st.VerifyClose(step.CaseID, step.Harness, step.ProofRef)
			if !checkExpectedErr(verr, step.ExpectErr) {
				failStep(lineNo, step.Op, fmt.Sprintf("err=%v, expect_err=%q", verr, step.ExpectErr))
				continue
			}
			passStep(lineNo, step.Op, step.CaseID)

		case "expectation":
			_, eerr := st.UpsertExpectation(Expectation{
				ID:               step.ID,
				CaseID:           step.CaseID,
				Mode:             step.Mode,
				Title:            step.Title,
				EntityKey:        step.EntityKey,
				ExpectedBy:       step.ExpectedBy,
				ToleranceSec:     step.ToleranceSec,
				OnMatch:          step.OnMatch,
				Mandate:          step.Mandate,
				SpendEnvelopeUSD: step.SpendEnvelopeUSD,
			})
			if eerr != nil {
				failStep(lineNo, step.Op, eerr.Error())
				continue
			}
			passStep(lineNo, step.Op, step.ID)

		case "wake_event":
			w, m := st.WakeByEvent(step.EntityKey, step.EventType, step.Detail)
			passStep(lineNo, step.Op, fmt.Sprintf("woken=%d matched=%d", len(w), len(m)))

		case "tick":
			tr, terr := sh.Tick(ctx)
			if terr != nil {
				failStep(lineNo, step.Op, terr.Error())
				continue
			}
			passStep(lineNo, step.Op, fmt.Sprintf("reconciled=%d nudged=%d failover=%d woken=%d exp=%d",
				tr.Reconciled.Confirmed, tr.LeasesNudged, tr.LeasesFailedOver, tr.DeferredWoken, tr.ExpectationsFired))

		case "check_untrusted":
			res := CheckUntrustedAction(step.TrustLevel, step.Operation, step.AskFirst)
			rep.Assertions++
			if step.ExpectAllowed != nil && res.Allowed != *step.ExpectAllowed {
				failStep(lineNo, step.Op, fmt.Sprintf("op=%s allowed=%v (reason=%s), want %v",
					step.Operation, res.Allowed, res.Reason, *step.ExpectAllowed))
				continue
			}
			passStep(lineNo, step.Op, fmt.Sprintf("op=%s allowed=%v (%s)", step.Operation, res.Allowed, res.Reason))

		case "assert":
			rep.Assertions++
			if err := evalAssertion(st, step); err != nil {
				failStep(lineNo, step.Op, err.Error())
				continue
			}
			passStep(lineNo, step.Op, "ok")

		default:
			failStep(lineNo, step.Op, fmt.Sprintf("unknown replay op %q", step.Op))
		}
	}
	if err := sc.Err(); err != nil {
		return rep, err
	}
	return rep, nil
}

func checkExpectedErr(err error, expect string) bool {
	if expect == "" {
		return err == nil
	}
	if err == nil {
		return false
	}
	switch expect {
	case "duplicate_effect":
		return errors.Is(err, ErrDuplicateEffect)
	case "option_group_conflict":
		return errors.Is(err, ErrOptionGroupConflict)
	case "resource_locked":
		return errors.Is(err, ErrResourceLocked)
	case "capacity_reached":
		return errors.Is(err, ErrCapacityReached)
	case "case_blocked":
		return errors.Is(err, ErrCaseBlocked)
	default:
		return strings.Contains(strings.ToLower(err.Error()), strings.ToLower(expect))
	}
}

func evalAssertion(st *Store, step replayOp) error {
	if step.CaseID != "" {
		c, err := st.GetCase(step.CaseID)
		if err != nil {
			return err
		}
		if step.ExpectCaseStatus != "" && c.Status != step.ExpectCaseStatus {
			return fmt.Errorf("case %s status=%s, want %s", c.ID, c.Status, step.ExpectCaseStatus)
		}
		if step.ExpectCaseHarness != "" && c.OwnerHarness != step.ExpectCaseHarness {
			return fmt.Errorf("case %s harness=%s, want %s", c.ID, c.OwnerHarness, step.ExpectCaseHarness)
		}
		if step.ExpectAttempts != nil && c.Attempts != *step.ExpectAttempts {
			return fmt.Errorf("case %s attempts=%d, want %d", c.ID, c.Attempts, *step.ExpectAttempts)
		}
		if step.ExpectDeferEmpty != nil {
			isEmpty := c.DeferUntil == ""
			if isEmpty != *step.ExpectDeferEmpty {
				return fmt.Errorf("case %s defer_until=%q, want empty=%v", c.ID, c.DeferUntil, *step.ExpectDeferEmpty)
			}
		}
	}
	if step.EffectKey != "" && step.ExpectEffectState != "" {
		e, err := st.GetEffect(step.EffectKey)
		if err != nil {
			return err
		}
		if e.State != step.ExpectEffectState {
			return fmt.Errorf("effect %s state=%s, want %s", e.EffectKey, e.State, step.ExpectEffectState)
		}
	}
	if step.ExpectCaseCount != nil {
		all, err := st.ListCases(CaseFilter{Status: step.Status, Limit: 500})
		if err != nil {
			return err
		}
		if len(all) != *step.ExpectCaseCount {
			return fmt.Errorf("case count (status=%q)=%d, want %d", step.Status, len(all), *step.ExpectCaseCount)
		}
	}
	if step.ExpectEffectCount != nil {
		effs, err := st.ListEffects(step.CaseID)
		if err != nil {
			return err
		}
		if len(effs) != *step.ExpectEffectCount {
			return fmt.Errorf("effect count=%d, want %d", len(effs), *step.ExpectEffectCount)
		}
	}
	if step.ID != "" && step.ExpectExpStatus != "" {
		list, err := st.ListExpectations("")
		if err != nil {
			return err
		}
		found := false
		for _, ex := range list {
			if ex.ID == step.ID {
				found = true
				if ex.Status != step.ExpectExpStatus {
					return fmt.Errorf("expectation %s status=%s, want %s", ex.ID, ex.Status, step.ExpectExpStatus)
				}
			}
		}
		if !found {
			return fmt.Errorf("expectation %s not found", step.ID)
		}
	}
	return nil
}
