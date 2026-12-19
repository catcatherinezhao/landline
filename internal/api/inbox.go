package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/delty/landline/internal/core"
)

func (s *Server) inboxAgentID() string {
	if s.P == nil {
		return ""
	}
	if ag := s.P.PrimaryInboxAgent(); ag != nil {
		return ag.ID
	}
	return ""
}

// GET /v1/inbox — returns the single Primary Inbox agent that receives automatic incoming event wakes.
// POST or PUT /v1/inbox {"agent_id":"<id>"} — sets the Primary Inbox agent (pass "" or "auto" to use recommended auto-selection).
func (s *Server) inboxAPI(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.writeInboxState(w)
	case http.MethodPost, http.MethodPut:
		var req struct {
			AgentID string `json:"agent_id"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
			fail(w, 400, "invalid JSON", "")
			return
		}
		want := strings.TrimSpace(req.AgentID)
		if want == "" || strings.EqualFold(want, "auto") {
			s.S.Set(core.InboxAgentKVKey, "")
			s.S.Log("info", "setup", "primary inbox reset to automatic selection", nil)
			s.writeInboxState(w)
			return
		}
		ag := s.S.Agent(want)
		if ag == nil {
			fail(w, 404, "unknown agent "+want, "connect the agent first, or list agents with: landline agents")
			return
		}
		if !core.IsInboxEligible(*ag) {
			fail(w, 400, want+" cannot be set as the Primary Inbox", "choose a connected AI agent such as antigravity, claude-code, or codex")
			return
		}
		s.S.Set(core.InboxAgentKVKey, ag.ID)
		s.S.Log("info", "setup", "primary inbox agent updated", map[string]any{"agent": ag.ID, "kind": ag.Kind})
		s.writeInboxState(w)
	default:
		fail(w, 405, "use GET, POST, or PUT", "")
	}
}

func (s *Server) writeInboxState(w http.ResponseWriter) {
	var agView map[string]any
	inboxID := ""
	if s.P != nil {
		if ag := s.P.PrimaryInboxAgent(); ag != nil {
			inboxID = ag.ID
			agView = s.agentView(*ag)
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok":                    true,
		"inbox_agent":           inboxID,
		"explicit":              strings.TrimSpace(s.S.Get(core.InboxAgentKVKey)) != "",
		"recommended_kinds":     core.RecommendedInboxKinds,
		"agent":                 agView,
	})
}
