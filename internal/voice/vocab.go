// Package voice implements Landline's voice-first iOS inbox backend: fast speech-to-text with native
// custom vocabulary biasing, an inspectable/resettable self-learning correction loop, and fast thread routing.
package voice

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/delty/landline/internal/store"
)

const (
	vocabKVKey      = "voice.vocab"
	configKVKey     = "voice.config"
	dispatchesKVKey = "voice.dispatches"
	maxDispatches   = 100
)

// Config holds user-configurable voice & transcription settings (no secrets stored here; API keys live in Keychain/env).
type Config struct {
	Provider       string `json:"provider"`        // "auto" | "deepgram-nova3" | "openai-gpt4o-mini-transcribe" | "openai-gpt4o-transcribe" | "gemini-2.5-flash" | "gemini-2.5-flash-lite" | "apple-on-device"
	RoutingMode    string `json:"routing_mode"`    // "inbox" (default: send USER_PROMPT to Landline inbox agent) | "direct" (fast direct thread match)
	AutoRoute      bool   `json:"auto_route"`      // synced mirror of routing_mode=="direct" for backward compatibility
	AutoLearn      bool   `json:"auto_learn"`      // automatically learn vocabulary/corrections from agent feedback & edits
	DefaultAgent   string `json:"default_agent"`   // optional override for which connected agent receives Landline inbox USER_PROMPT events
	DefaultHarness string `json:"default_harness"` // default local harness when creating a new thread (antigravity-app | codex | claude-code)
}

func DefaultConfig() Config {
	return Config{
		Provider:       "auto",
		RoutingMode:    "inbox",
		AutoRoute:      false,
		AutoLearn:      true,
		DefaultAgent:   "",
		DefaultHarness: "antigravity-app",
	}
}

// VocabTerm is a domain word or phrase injected into STT biasing APIs (Deepgram keyterm, OpenAI prompt, iOS contextualStrings).
type VocabTerm struct {
	ID        string `json:"id"`
	Term      string `json:"term"`
	Category  string `json:"category,omitempty"` // "person" | "product" | "technical" | "learned" | "manual"
	Hits      int    `json:"hits"`
	Source    string `json:"source"` // "manual" | "user_edit" | "agent:<id>"
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// Correction is a learned replacement pair applied immediately after STT and fed into LLM-capable STT prompts.
type Correction struct {
	ID         string  `json:"id"`
	Heard      string  `json:"heard"`
	Intended   string  `json:"intended"`
	Hits       int     `json:"hits"`
	Confidence float64 `json:"confidence"`
	Source     string  `json:"source"` // "manual" | "user_edit" | "agent:<id>"
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
}

// AppliedCorrection records one replacement that fired on a dispatch.
type AppliedCorrection struct {
	Heard    string `json:"heard"`
	Intended string `json:"intended"`
	RuleID   string `json:"rule_id,omitempty"`
}

type VocabStats struct {
	TotalDispatches         int `json:"total_dispatches"`
	TotalCorrectionsApplied int `json:"total_corrections_applied"`
	TotalLearned            int `json:"total_learned"`
	LearnedCount            int `json:"learned_count"`
	ManualCount             int `json:"manual_count"`
}

// VocabState is the full inspectable state of the self-learning vocabulary loop.
type VocabState struct {
	Version     int          `json:"version"`
	Terms       []VocabTerm  `json:"terms"`
	Corrections []Correction `json:"corrections"`
	Stats       VocabStats   `json:"stats"`
}

// DispatchTarget describes where a voice prompt was routed.
type DispatchTarget struct {
	Kind     string `json:"kind"`               // "thread" | "new_thread" | "agent" | "none"
	Harness  string `json:"harness,omitempty"`  // codex | claude-code | antigravity-app
	ThreadID string `json:"thread_id,omitempty"`
	AgentID  string `json:"agent_id,omitempty"`
	Title    string `json:"title,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type DispatchLatency struct {
	STTMs     int64 `json:"stt_ms"`
	CorrectMs int64 `json:"correct_ms"`
	RouteMs   int64 `json:"route_ms"`
	TotalMs   int64 `json:"total_ms"`
}

// Dispatch is a recorded voice-to-thread dispatch.
type Dispatch struct {
	ID                 string              `json:"id"`
	RawTranscript      string              `json:"raw_transcript"`
	Transcript         string              `json:"transcript"`
	AppliedCorrections []AppliedCorrection `json:"applied_corrections,omitempty"`
	Provider           string              `json:"provider"`
	DurationMs         int64               `json:"duration_ms,omitempty"`
	Status             string              `json:"status"` // "routed" | "queued" | "failed" | "transcribed"
	Error              string              `json:"error,omitempty"`
	Target             DispatchTarget      `json:"target"`
	Latency            DispatchLatency     `json:"latency"`
	Source             string              `json:"source,omitempty"` // "ios" | "siri" | "web" | "api"
	CreatedAt          string              `json:"created_at"`
	CorrectedAt        string              `json:"corrected_at,omitempty"`
}

// Manager owns persistent voice config, dispatches, and the self-learning vocabulary store.
type Manager struct {
	S  *store.Store
	mu sync.Mutex
}

func NewManager(s *store.Store) *Manager {
	return &Manager{S: s}
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func (m *Manager) Config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := DefaultConfig()
	if m.S != nil {
		m.S.GetJSON(configKVKey, &cfg)
	}
	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "auto"
	}
	switch strings.ToLower(strings.TrimSpace(cfg.RoutingMode)) {
	case "direct":
		cfg.RoutingMode = "direct"
		cfg.AutoRoute = true
	default:
		cfg.RoutingMode = "inbox"
		cfg.AutoRoute = false
	}
	return cfg
}

func (m *Manager) SaveConfig(cfg Config) Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "auto"
	}
	if strings.EqualFold(strings.TrimSpace(cfg.RoutingMode), "direct") {
		cfg.RoutingMode = "direct"
		cfg.AutoRoute = true
	} else {
		cfg.RoutingMode = "inbox"
		cfg.AutoRoute = false
	}
	if m.S != nil {
		m.S.SetJSON(configKVKey, cfg)
	}
	return cfg
}

func (m *Manager) loadVocabLocked() VocabState {
	st := VocabState{Terms: []VocabTerm{}, Corrections: []Correction{}}
	if m.S != nil {
		m.S.GetJSON(vocabKVKey, &st)
	}
	if st.Terms == nil {
		st.Terms = []VocabTerm{}
	}
	if st.Corrections == nil {
		st.Corrections = []Correction{}
	}
	return st
}

func (m *Manager) saveVocabLocked(st VocabState) {
	st.Version++
	if m.S != nil {
		m.S.SetJSON(vocabKVKey, st)
	}
}

func (m *Manager) Vocab() VocabState {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	learned, manual := 0, 0
	for _, t := range st.Terms {
		if t.Source == "manual" {
			manual++
		} else {
			learned++
		}
	}
	for _, c := range st.Corrections {
		if c.Source == "manual" {
			manual++
		} else {
			learned++
		}
	}
	st.Stats.LearnedCount = learned
	st.Stats.ManualCount = manual
	return st
}

// TermStrings returns up to limit vocabulary strings prioritized by hits and recency for STT biasing.
func (m *Manager) TermStrings(limit int) []string {
	st := m.Vocab()
	terms := append([]VocabTerm(nil), st.Terms...)
	sort.SliceStable(terms, func(i, j int) bool {
		if terms[i].Hits != terms[j].Hits {
			return terms[i].Hits > terms[j].Hits
		}
		return terms[i].UpdatedAt > terms[j].UpdatedAt
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(terms))
	for _, t := range terms {
		s := strings.TrimSpace(t.Term)
		low := strings.ToLower(s)
		if s == "" || seen[low] {
			continue
		}
		seen[low] = true
		out = append(out, s)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func (m *Manager) AddTerm(term, category, source string) (VocabTerm, bool) {
	term = strings.TrimSpace(term)
	if term == "" || len(term) > 80 {
		return VocabTerm{}, false
	}
	if source == "" {
		source = "manual"
	}
	if category == "" {
		category = "custom"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	now := store.Now()
	for i := range st.Terms {
		if strings.EqualFold(st.Terms[i].Term, term) {
			st.Terms[i].Term = term // update casing to latest preference
			st.Terms[i].UpdatedAt = now
			st.Terms[i].Hits++
			if category != "" && st.Terms[i].Category == "" {
				st.Terms[i].Category = category
			}
			m.saveVocabLocked(st)
			return st.Terms[i], false
		}
	}
	item := VocabTerm{
		ID:        newID("vtm"),
		Term:      term,
		Category:  category,
		Hits:      1,
		Source:    source,
		CreatedAt: now,
		UpdatedAt: now,
	}
	st.Terms = append([]VocabTerm{item}, st.Terms...)
	if source != "manual" {
		st.Stats.TotalLearned++
	}
	m.saveVocabLocked(st)
	return item, true
}

func (m *Manager) DeleteTerm(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	next := make([]VocabTerm, 0, len(st.Terms))
	removed := false
	for _, t := range st.Terms {
		if t.ID == id {
			removed = true
			continue
		}
		next = append(next, t)
	}
	if !removed {
		return false
	}
	st.Terms = next
	m.saveVocabLocked(st)
	return true
}

func (m *Manager) AddCorrection(heard, intended, source string) (Correction, bool) {
	heard = strings.TrimSpace(heard)
	intended = strings.TrimSpace(intended)
	if heard == "" || intended == "" || strings.EqualFold(heard, intended) && heard == intended {
		return Correction{}, false
	}
	if len(heard) > 80 || len(intended) > 80 {
		return Correction{}, false
	}
	if source == "" {
		source = "manual"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	now := store.Now()

	// Ensure the intended phrase is also added to STT vocabulary terms so the STT engine hears it natively next time.
	foundTerm := false
	for i := range st.Terms {
		if strings.EqualFold(st.Terms[i].Term, intended) {
			st.Terms[i].Term = intended
			st.Terms[i].UpdatedAt = now
			foundTerm = true
			break
		}
	}
	if !foundTerm {
		st.Terms = append([]VocabTerm{{
			ID:        newID("vtm"),
			Term:      intended,
			Category:  "learned",
			Hits:      1,
			Source:    source,
			CreatedAt: now,
			UpdatedAt: now,
		}}, st.Terms...)
	}

	for i := range st.Corrections {
		if strings.EqualFold(st.Corrections[i].Heard, heard) {
			st.Corrections[i].Intended = intended
			st.Corrections[i].Hits++
			st.Corrections[i].Confidence = minFloat(1.0, st.Corrections[i].Confidence+0.1)
			st.Corrections[i].UpdatedAt = now
			st.Corrections[i].Source = source
			m.saveVocabLocked(st)
			return st.Corrections[i], false
		}
	}
	c := Correction{
		ID:         newID("vcr"),
		Heard:      heard,
		Intended:   intended,
		Hits:       1,
		Confidence: 0.9,
		Source:     source,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	st.Corrections = append([]Correction{c}, st.Corrections...)
	st.Stats.TotalLearned++
	m.saveVocabLocked(st)
	return c, true
}

func (m *Manager) DeleteCorrection(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	next := make([]Correction, 0, len(st.Corrections))
	removed := false
	for _, c := range st.Corrections {
		if c.ID == id {
			removed = true
			continue
		}
		next = append(next, c)
	}
	if !removed {
		return false
	}
	st.Corrections = next
	m.saveVocabLocked(st)
	return true
}

// Reset clears learned vocabulary and corrections. scope=="learned" keeps manual entries; scope=="all" wipes everything.
func (m *Manager) Reset(scope string) VocabState {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	if strings.EqualFold(strings.TrimSpace(scope), "learned") {
		terms := []VocabTerm{}
		for _, t := range st.Terms {
			if t.Source == "manual" {
				terms = append(terms, t)
			}
		}
		corrs := []Correction{}
		for _, c := range st.Corrections {
			if c.Source == "manual" {
				corrs = append(corrs, c)
			}
		}
		st.Terms = terms
		st.Corrections = corrs
		st.Stats.TotalLearned = 0
	} else {
		st.Terms = []VocabTerm{}
		st.Corrections = []Correction{}
		st.Stats = VocabStats{}
	}
	m.saveVocabLocked(st)
	return st
}

// ApplyCorrections runs deterministic word-boundary replacements from the learned dictionary (<1 ms)
// and increments the TotalDispatches counter.
func (m *Manager) ApplyCorrections(raw string) (string, []AppliedCorrection) {
	return m.applyCorrections(raw, true)
}

// ApplyCorrectionsOnly applies learned replacements without incrementing TotalDispatches
// (for retroactively updating an already-recorded dispatch via voice_learn).
func (m *Manager) ApplyCorrectionsOnly(raw string) (string, []AppliedCorrection) {
	return m.applyCorrections(raw, false)
}

func (m *Manager) applyCorrections(raw string, countDispatch bool) (string, []AppliedCorrection) {
	if strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.loadVocabLocked()
	if countDispatch {
		st.Stats.TotalDispatches++
	}

	// Sort longest heard phrase first so multi-word rules take precedence over single-word ones.
	indices := make([]int, len(st.Corrections))
	for i := range st.Corrections {
		indices[i] = i
	}
	sort.SliceStable(indices, func(a, b int) bool {
		return len(st.Corrections[indices[a]].Heard) > len(st.Corrections[indices[b]].Heard)
	})

	out := raw
	applied := []AppliedCorrection{}
	now := store.Now()
	changed := false
	for _, idx := range indices {
		c := st.Corrections[idx]
		if c.Heard == "" || c.Intended == "" {
			continue
		}
		re, err := regexp.Compile(`(?i)\b` + regexp.QuoteMeta(c.Heard) + `\b`)
		if err != nil {
			continue
		}
		if re.MatchString(out) {
			next := re.ReplaceAllStringFunc(out, func(match string) string {
				if match == c.Intended {
					return match
				}
				return c.Intended
			})
			if next != out {
				out = next
				st.Corrections[idx].Hits++
				st.Corrections[idx].UpdatedAt = now
				st.Stats.TotalCorrectionsApplied++
				applied = append(applied, AppliedCorrection{Heard: c.Heard, Intended: c.Intended, RuleID: c.ID})
				changed = true
			}
		}
	}
	// Also increment hit counters on vocabulary terms that appeared cleanly in the output.
	lowOut := strings.ToLower(out)
	for i := range st.Terms {
		if st.Terms[i].Term != "" && strings.Contains(lowOut, strings.ToLower(st.Terms[i].Term)) {
			st.Terms[i].Hits++
			st.Terms[i].UpdatedAt = now
			changed = true
		}
	}
	if changed || m.S != nil {
		m.saveVocabLocked(st)
	}
	return out, applied
}

var reWordToken = regexp.MustCompile(`[A-Za-z0-9]+(?:['\-][A-Za-z0-9]+)*`)

// LearnFromDiff compares raw vs user-corrected transcript, extracts concise heard->intended replacements,
// stores them in the self-learning dictionary, and returns what was learned.
func (m *Manager) LearnFromDiff(raw, corrected, source string) ([]Correction, []VocabTerm) {
	if source == "" {
		source = "user_edit"
	}
	a := reWordToken.FindAllString(raw, -1)
	b := reWordToken.FindAllString(corrected, -1)
	if len(a) == 0 || len(b) == 0 {
		return nil, nil
	}
	// Compute word-level LCS to align unchanged anchors (case-sensitive match so casing fixes like "postgres"->"Postgres" are also caught).
	n, k := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, k+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := k - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var pairs [][2]string
	i, j := 0, 0
	for i < n && j < k {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		// Collect mismatch span until next matching anchor.
		si, sj := i, j
		for i < n && j < k && a[i] != b[j] {
			if dp[i+1][j] > dp[i][j+1] {
				i++
			} else if dp[i][j+1] > dp[i+1][j] {
				j++
			} else {
				i++
				j++
			}
		}
		heardSpan := a[si:i]
		intSpan := b[sj:j]
		if len(heardSpan) > 0 && len(intSpan) > 0 && len(heardSpan) <= 4 && len(intSpan) <= 4 {
			h := strings.Join(heardSpan, " ")
			t := strings.Join(intSpan, " ")
			if h != t && !isStopwordOnly(h) {
				pairs = append(pairs, [2]string{h, t})
			}
		}
	}
	learnedCorrs := []Correction{}
	learnedTerms := []VocabTerm{}
	for _, p := range pairs {
		if c, ok := m.AddCorrection(p[0], p[1], source); ok || c.ID != "" {
			learnedCorrs = append(learnedCorrs, c)
		}
		if t, added := m.AddTerm(p[1], "learned", source); added {
			learnedTerms = append(learnedTerms, t)
		}
	}
	return learnedCorrs, learnedTerms
}

var commonStopwords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true, "to": true, "of": true,
	"in": true, "on": true, "at": true, "for": true, "is": true, "it": true, "be": true, "as": true,
	"this": true, "that": true, "with": true, "from": true, "by": true, "my": true, "me": true, "i": true,
}

func isStopwordOnly(phrase string) bool {
	words := strings.Fields(strings.ToLower(phrase))
	if len(words) == 0 {
		return true
	}
	for _, w := range words {
		if !commonStopwords[w] {
			return false
		}
	}
	return true
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// RecordDispatch persists a voice dispatch (most recent first, capped at maxDispatches).
func (m *Manager) RecordDispatch(d Dispatch) Dispatch {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.ID == "" {
		d.ID = newID("vdp")
	}
	if d.CreatedAt == "" {
		d.CreatedAt = store.Now()
	}
	list := m.loadDispatchesLocked()
	// Update in place if same ID exists
	updated := false
	for i := range list {
		if list[i].ID == d.ID {
			list[i] = d
			updated = true
			break
		}
	}
	if !updated {
		list = append([]Dispatch{d}, list...)
		if len(list) > maxDispatches {
			list = list[:maxDispatches]
		}
	}
	if m.S != nil {
		m.S.SetJSON(dispatchesKVKey, list)
	}
	return d
}

func (m *Manager) loadDispatchesLocked() []Dispatch {
	list := []Dispatch{}
	if m.S != nil {
		m.S.GetJSON(dispatchesKVKey, &list)
	}
	if list == nil {
		list = []Dispatch{}
	}
	return list
}

func (m *Manager) Dispatches(limit int) []Dispatch {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.loadDispatchesLocked()
	if limit > 0 && len(list) > limit {
		return append([]Dispatch(nil), list[:limit]...)
	}
	return append([]Dispatch(nil), list...)
}

func (m *Manager) GetDispatch(id string) (Dispatch, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.loadDispatchesLocked() {
		if d.ID == id {
			return d, true
		}
	}
	return Dispatch{}, false
}
