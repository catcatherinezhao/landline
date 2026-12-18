package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/delty/landline/internal/threads"
)

// AgentCandidate is a connected Landline agent available for routing.
type AgentCandidate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	WakeChannel string `json:"wake_channel,omitempty"`
	IsInbox     bool   `json:"is_inbox,omitempty"`
}

// RouteRequest holds the transcript and live target candidates for fast routing.
type RouteRequest struct {
	Transcript      string
	Mode            string // "auto" | "new_thread" | "inbox"
	ExplicitHarness string
	ExplicitThread  string
	ExplicitAgent   string
	Threads         []threads.Candidate
	Agents          []AgentCandidate
	DefaultAgent    string
	DefaultHarness  string
	DisableLLM      bool // used in deterministic unit tests
}

// ChooseTarget selects the most relevant existing thread, new thread, or Landline agent for a voice prompt.
func ChooseTarget(ctx context.Context, req RouteRequest) (DispatchTarget, int64) {
	t0 := time.Now()
	text := strings.TrimSpace(req.Transcript)
	// 1. Explicit target from iOS thread picker wins immediately.
	if req.ExplicitHarness != "" && req.ExplicitThread != "" {
		title := req.ExplicitThread
		for _, c := range req.Threads {
			if c.ID == req.ExplicitThread {
				title = c.Title
				break
			}
		}
		return DispatchTarget{
			Kind: "thread", Harness: req.ExplicitHarness, ThreadID: req.ExplicitThread,
			Title: title, Reason: "Selected thread",
		}, time.Since(t0).Milliseconds()
	}
	if req.ExplicitAgent != "" {
		name := req.ExplicitAgent
		for _, a := range req.Agents {
			if strings.EqualFold(a.ID, req.ExplicitAgent) {
				name = a.Name
				break
			}
		}
		return DispatchTarget{
			Kind: "agent", AgentID: req.ExplicitAgent, Title: name, Reason: "Selected agent",
		}, time.Since(t0).Milliseconds()
	}
	if strings.EqualFold(req.Mode, "new_thread") {
		h := strings.TrimSpace(req.DefaultHarness)
		if h == "" {
			h = "antigravity-app"
		}
		return DispatchTarget{
			Kind: "new_thread", Harness: h, Title: shortTitle(text), Reason: "New thread requested",
		}, time.Since(t0).Milliseconds()
	}
	if strings.EqualFold(req.Mode, "inbox") || strings.TrimSpace(req.Mode) == "" {
		return fallbackInbox(req), time.Since(t0).Milliseconds()
	}

	// 2. Fast LLM semantic match when OpenAI or Gemini key is available and there are active candidates.
	if !req.DisableLLM && (len(req.Threads) > 0 || len(req.Agents) > 0) {
		if target, ok := chooseWithLLM(ctx, req); ok {
			return target, time.Since(t0).Milliseconds()
		}
	}

	// 3. Fast deterministic keyword/overlap router fallback (<1 ms).
	if target, ok := chooseDeterministic(req); ok {
		return target, time.Since(t0).Milliseconds()
	}
	return fallbackInbox(req), time.Since(t0).Milliseconds()
}

func fallbackInbox(req RouteRequest) DispatchTarget {
	if req.DefaultAgent != "" {
		name := req.DefaultAgent
		for _, a := range req.Agents {
			if strings.EqualFold(a.ID, req.DefaultAgent) {
				name = a.Name
				break
			}
		}
		return DispatchTarget{Kind: "agent", AgentID: req.DefaultAgent, Title: name, Reason: "Landline inbox (USER_PROMPT)"}
	}
	// Prefer the resolved Landline inbox agent (any harness hosting the user's inbox).
	for _, a := range req.Agents {
		if a.IsInbox {
			return DispatchTarget{Kind: "agent", AgentID: a.ID, Title: a.Name, Reason: "Landline inbox (USER_PROMPT)"}
		}
	}
	// Next prefer a primary local agent (antigravity, codex, claude-code) over cloud/other agents.
	for _, pref := range []string{"antigravity", "codex", "claude-code"} {
		for _, a := range req.Agents {
			if strings.EqualFold(a.ID, pref) || strings.EqualFold(a.Kind, pref) {
				return DispatchTarget{Kind: "agent", AgentID: a.ID, Title: a.Name, Reason: "Landline inbox (USER_PROMPT)"}
			}
		}
	}
	if len(req.Agents) > 0 {
		return DispatchTarget{Kind: "agent", AgentID: req.Agents[0].ID, Title: req.Agents[0].Name, Reason: "Landline inbox (USER_PROMPT)"}
	}
	h := strings.TrimSpace(req.DefaultHarness)
	if h == "" {
		h = "antigravity-app"
	}
	return DispatchTarget{Kind: "new_thread", Harness: h, Title: ShortTitle(req.Transcript), Reason: "New thread"}
}

var reNewThreadIntent = regexp.MustCompile(`(?i)\b(start|open|create)\s+a?\s*new\s+(thread|chat|task)\b`)

func chooseDeterministic(req RouteRequest) (DispatchTarget, bool) {
	low := strings.ToLower(req.Transcript)
	if reNewThreadIntent.MatchString(low) {
		h := req.DefaultHarness
		if strings.Contains(low, "codex") {
			h = "codex"
		} else if strings.Contains(low, "claude") {
			h = "claude-code"
		} else if strings.Contains(low, "antigravity") {
			h = "antigravity-app"
		}
		if h == "" {
			h = "antigravity-app"
		}
		return DispatchTarget{Kind: "new_thread", Harness: h, Title: shortTitle(req.Transcript), Reason: "Requested a new thread"}, true
	}

	// Score active threads by distinctive token overlap against title + workspace + snippet.
	qTokens := distinctiveTokens(req.Transcript)
	bestScore := 0
	var best *threads.Candidate
	for i := range req.Threads {
		c := &req.Threads[i]
		hayTitle := strings.ToLower(c.Title + " " + c.Workspace)
		haySnip := strings.ToLower(c.Preview + " " + c.LastTurnSnippet)
		score := 0
		for _, tok := range qTokens {
			if strings.Contains(hayTitle, tok) {
				score += 4
			} else if strings.Contains(haySnip, tok) {
				score += 1
			}
		}
		if score > bestScore {
			bestScore = score
			best = c
		}
	}
	if best != nil && bestScore >= 4 {
		return DispatchTarget{
			Kind: "thread", Harness: best.Harness, ThreadID: best.ID,
			Title: best.Title, Reason: "Matched active thread",
		}, true
	}

	// Check explicit mention of a connected agent (e.g. "tell Muse", "ask Codex", "send to Claude").
	for _, a := range req.Agents {
		idLow := strings.ToLower(a.ID)
		nameLow := strings.ToLower(a.Name)
		if (len(idLow) >= 3 && strings.Contains(low, idLow)) || (len(nameLow) >= 3 && strings.Contains(low, nameLow)) {
			return DispatchTarget{Kind: "agent", AgentID: a.ID, Title: a.Name, Reason: "Matched agent name"}, true
		}
	}
	return DispatchTarget{}, false
}

func chooseWithLLM(ctx context.Context, req RouteRequest) (DispatchTarget, bool) {
	oaKey := ResolveAPIKey("openai")
	gmKey := ResolveAPIKey("gemini")
	if oaKey == "" && gmKey == "" {
		return DispatchTarget{}, false
	}

	// Build a compact list of up to 16 active threads + connected agents.
	var sb strings.Builder
	sb.WriteString("You route a user's spoken voice prompt to the single best target.\n")
	sb.WriteString("Return STRICT JSON only: {\"kind\":\"thread\"|\"new_thread\"|\"agent\",\"harness\":\"...\",\"thread_id\":\"...\",\"agent_id\":\"...\",\"title\":\"short title if new_thread\",\"reason\":\"max 8 words\"}.\n")
	sb.WriteString("Rules:\n- Choose an existing thread ONLY when the voice prompt clearly belongs to that topic/project.\n- If the user asks to start a new thread or it is a brand new standalone coding/research task, choose new_thread.\n- If the user names a connected agent (like Muse, Codex, Claude, Antigravity) or it is general inbox triage/status, choose agent.\n\n")
	sb.WriteString("Active threads:\n")
	lim := len(req.Threads)
	if lim > 16 {
		lim = 16
	}
	for _, c := range req.Threads[:lim] {
		fmt.Fprintf(&sb, "- harness=%s id=%s title=%q workspace=%q\n", c.Harness, c.ID, c.Title, c.Workspace)
	}
	sb.WriteString("\nConnected agents:\n")
	for _, a := range req.Agents {
		fmt.Fprintf(&sb, "- id=%s name=%q kind=%s\n", a.ID, a.Name, a.Kind)
	}
	sb.WriteString("\nVoice prompt:\n" + req.Transcript)

	rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var rawJSON string
	if oaKey != "" {
		payload := map[string]any{
			"model":           "gpt-4o-mini",
			"temperature":     0.0,
			"response_format": map[string]any{"type": "json_object"},
			"messages":        []map[string]any{{"role": "user", "content": sb.String()}},
		}
		b, _ := json.Marshal(payload)
		hreq, err := http.NewRequestWithContext(rctx, http.MethodPost, strings.TrimRight(OpenAIBaseURL, "/")+"/chat/completions", bytes.NewReader(b))
		if err == nil {
			hreq.Header.Set("Authorization", "Bearer "+oaKey)
			hreq.Header.Set("Content-Type", "application/json")
			if resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(hreq); err == nil {
				rb, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
				resp.Body.Close()
				if resp.StatusCode < 300 {
					var out struct {
						Choices []struct {
							Message struct{ Content string } `json:"message"`
						} `json:"choices"`
					}
					if json.Unmarshal(rb, &out) == nil && len(out.Choices) > 0 {
						rawJSON = out.Choices[0].Message.Content
					}
				}
			}
		}
	} else if gmKey != "" {
		payload := map[string]any{
			"contents": []map[string]any{{"parts": []map[string]any{{"text": sb.String()}}}},
			"generationConfig": map[string]any{
				"temperature":      0.0,
				"responseMimeType": "application/json",
			},
		}
		b, _ := json.Marshal(payload)
		hreq, err := http.NewRequestWithContext(rctx, http.MethodPost, strings.TrimRight(GeminiBaseURL, "/")+"/gemini-2.5-flash-lite:generateContent?key="+gmKey, bytes.NewReader(b))
		if err == nil {
			hreq.Header.Set("Content-Type", "application/json")
			if resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(hreq); err == nil {
				rb, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
				resp.Body.Close()
				if resp.StatusCode < 300 {
					var out struct {
						Candidates []struct {
							Content struct {
								Parts []struct{ Text string } `json:"parts"`
							} `json:"content"`
						} `json:"candidates"`
					}
					if json.Unmarshal(rb, &out) == nil && len(out.Candidates) > 0 && len(out.Candidates[0].Content.Parts) > 0 {
						rawJSON = out.Candidates[0].Content.Parts[0].Text
					}
				}
			}
		}
	}
	if strings.TrimSpace(rawJSON) == "" {
		return DispatchTarget{}, false
	}
	var parsed DispatchTarget
	if json.Unmarshal([]byte(rawJSON), &parsed) != nil {
		return DispatchTarget{}, false
	}
	switch parsed.Kind {
	case "thread":
		for _, c := range req.Threads {
			if c.ID == parsed.ThreadID {
				parsed.Harness = c.Harness
				parsed.Title = c.Title
				return parsed, true
			}
		}
	case "agent":
		for _, a := range req.Agents {
			if strings.EqualFold(a.ID, parsed.AgentID) {
				parsed.AgentID = a.ID
				parsed.Title = a.Name
				return parsed, true
			}
		}
	case "new_thread":
		if parsed.Harness == "" {
			parsed.Harness = req.DefaultHarness
			if parsed.Harness == "" {
				parsed.Harness = "antigravity-app"
			}
		}
		if parsed.Title == "" {
			parsed.Title = shortTitle(req.Transcript)
		}
		return parsed, true
	}
	return DispatchTarget{}, false
}

func distinctiveTokens(s string) []string {
	words := reWordToken.FindAllString(strings.ToLower(s), -1)
	seen := map[string]bool{}
	out := []string{}
	for _, w := range words {
		if len(w) < 3 || commonStopwords[w] || seen[w] {
			continue
		}
		switch w {
		case "route", "send", "tell", "ask", "check", "update", "thread", "please", "hey", "can", "you", "the", "for", "about", "into":
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// ShortTitle returns a compact 7-word subject from a voice transcript.
func ShortTitle(s string) string { return shortTitle(s) }

func shortTitle(s string) string {
	words := strings.Fields(strings.TrimSpace(s))
	if len(words) == 0 {
		return "Voice task"
	}
	if len(words) > 7 {
		words = words[:7]
	}
	t := strings.Join(words, " ")
	if len(t) > 56 {
		t = t[:56]
	}
	return t
}
