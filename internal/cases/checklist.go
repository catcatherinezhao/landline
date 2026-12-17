package cases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ErrCompletionGateBlocked is returned when an Actor attempts exit_status="completed"
// while proof_ref is missing, effects remain unknown/dispatching, or required checklist items are not pass.
var ErrCompletionGateBlocked = errors.New("completion gate blocked")

// ChecklistReport summarizes checklist status and next unchecked required item for a Case.
type ChecklistReport struct {
	CaseID          string          `json:"case_id"`
	ReadyToComplete bool            `json:"ready_to_complete"`
	PassedRequired  int             `json:"passed_required"`
	TotalRequired   int             `json:"total_required"`
	NextItem        *ChecklistItem  `json:"next_item"`
	BlockingReasons []string        `json:"blocking_reasons"`
	Checklist       []ChecklistItem `json:"checklist"`
}

func normalizeChecklist(items []ChecklistItem, raw string) ([]ChecklistItem, string) {
	if len(items) == 0 && strings.TrimSpace(raw) != "" && strings.TrimSpace(raw) != "[]" {
		var parsed []ChecklistItem
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			items = parsed
		}
	}
	if items == nil {
		items = []ChecklistItem{}
	}
	for i := range items {
		items[i].ID = strings.TrimSpace(items[i].ID)
		if items[i].ID == "" {
			items[i].ID = fmt.Sprintf("step-%d", i+1)
		}
		items[i].Label = strings.TrimSpace(items[i].Label)
		switch strings.ToLower(strings.TrimSpace(items[i].Status)) {
		case "pass", "fail", "pending":
			items[i].Status = strings.ToLower(strings.TrimSpace(items[i].Status))
		default:
			items[i].Status = "pending"
		}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return []ChecklistItem{}, "[]"
	}
	return items, string(b)
}

// NextChecklistItem evaluates the Case's checklist, unconfirmed effects, and returns the next unchecked required item.
func (s *Store) NextChecklistItem(caseID string) (*ChecklistReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.getCaseLocked(caseID)
	if err != nil {
		return nil, err
	}
	return s.evaluateChecklistLocked(c), nil
}

func (s *Store) evaluateChecklistLocked(c *Case) *ChecklistReport {
	rep := &ChecklistReport{
		CaseID:          c.ID,
		BlockingReasons: []string{},
		Checklist:       c.Checklist,
	}
	if rep.Checklist == nil {
		rep.Checklist = []ChecklistItem{}
	}
	for i := range c.Checklist {
		it := c.Checklist[i]
		if !it.Required {
			continue
		}
		rep.TotalRequired++
		if it.Status == "pass" {
			rep.PassedRequired++
		} else {
			if rep.NextItem == nil {
				cp := it
				rep.NextItem = &cp
			}
			rep.BlockingReasons = append(rep.BlockingReasons, fmt.Sprintf("checklist item %q (%s) is %s", it.ID, it.Label, it.Status))
		}
	}
	var pendingEff int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM effects WHERE case_id=? AND state IN ('unknown','dispatching')`, c.ID).Scan(&pendingEff)
	if pendingEff > 0 {
		rep.BlockingReasons = append(rep.BlockingReasons, fmt.Sprintf("%d effect(s) remain in unknown/dispatching state", pendingEff))
	}
	rep.ReadyToComplete = len(rep.BlockingReasons) == 0
	return rep
}

// CheckCaseChecklist updates one item (when itemID + status provided) OR executes check_cmd
// for itemID (or all items with check_cmd when itemID == "") and persists checklist_json.
func (s *Store) CheckCaseChecklist(ctx context.Context, caseID, itemID, status, evidence string) (*ChecklistReport, error) {
	c, err := s.GetCase(caseID)
	if err != nil {
		return nil, err
	}
	items := make([]ChecklistItem, len(c.Checklist))
	copy(items, c.Checklist)

	itemID = strings.TrimSpace(itemID)
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && status != "pass" && status != "fail" && status != "pending" {
		return nil, fmt.Errorf("invalid checklist status %q (use pass, fail, or pending)", status)
	}

	updated := 0
	for i := range items {
		if itemID != "" && items[i].ID != itemID {
			continue
		}
		if status != "" {
			items[i].Status = status
			if evidence != "" {
				items[i].Evidence = evidence
			}
			updated++
			continue
		}
		// status omitted -> execute check_cmd if present.
		if strings.TrimSpace(items[i].CheckCmd) == "" {
			if itemID != "" {
				return nil, fmt.Errorf("checklist item %q has no check_cmd; provide --status pass|fail", itemID)
			}
			continue
		}
		tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		cmd := exec.CommandContext(tctx, "/bin/sh", "-c", items[i].CheckCmd)
		cmd.Dir = s.Dir
		cmd.Env = append(os.Environ(),
			"LANDLINE_LIFELINE_DIR="+s.Dir,
			"LANDLINE_LIFE_DIR="+s.Dir,
			"LANDLINE_CASE_ID="+c.ID,
			"LANDLINE_CHECKLIST_ITEM="+items[i].ID,
		)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		runErr := cmd.Run()
		cancel()
		evStr := strings.TrimSpace(out.String())
		if len(evStr) > 300 {
			evStr = evStr[:300]
		}
		if runErr == nil {
			items[i].Status = "pass"
			items[i].Evidence = firstNonEmpty(evStr, "check_cmd exited 0")
		} else {
			items[i].Status = "fail"
			items[i].Evidence = firstNonEmpty(evStr, runErr.Error())
		}
		updated++
	}
	if itemID != "" && updated == 0 {
		return nil, fmt.Errorf("checklist item %q not found on case %s", itemID, caseID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	norm, rawJSON := normalizeChecklist(items, "")
	nowStr := s.nowStamp()
	if _, err := s.DB.Exec(`UPDATE cases SET checklist_json=?, updated_at=? WHERE id=?`, rawJSON, nowStr, c.ID); err != nil {
		return nil, err
	}
	if updated > 0 {
		_ = s.appendEventLocked(c.ID, "checklist", "actor",
			fmt.Sprintf("Updated %d checklist item(s) (item=%s status=%s)", updated, firstNonEmpty(itemID, "*"), firstNonEmpty(status, "check_cmd")),
			map[string]any{"item_id": itemID, "status": status, "evidence": evidence})
	}
	c.Checklist = norm
	c.ChecklistJSON = rawJSON
	return s.evaluateChecklistLocked(c), nil
}
