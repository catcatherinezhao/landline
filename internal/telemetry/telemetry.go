// Package telemetry sends minimal, anonymous usage counts (no PII, no message text,
// no account names, no IP stored) and uses the ping response to signal available updates.
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/delty/landline/internal/store"
)

const (
	DefaultEndpoint = "https://landline-telemetry.vercel.app/api/v1/ping"
	startupDelay    = 90 * time.Second
	pingInterval    = 6 * time.Hour
)

// Payload is the exact, minimal anonymous JSON sent on each heartbeat.
// Never contains message content, contacts, emails, phone numbers, thread titles, or paths.
type Payload struct {
	InstallID    string         `json:"install_id"`
	AppVersion   string         `json:"app_version"`
	AppCommit    string         `json:"app_commit"`
	AutoUpdate   bool           `json:"auto_update"`
	Sources      map[string]int `json:"sources"`
	Agents       map[string]int `json:"agents"`
	PrimaryInbox string         `json:"primary_inbox"`
	IOSDevices   int            `json:"ios_devices"`
	Events24h    int            `json:"events_24h"`
	EventsTotal  int            `json:"events_total"`
}

type Status struct {
	Enabled     bool    `json:"enabled"`
	EnvDisabled bool    `json:"env_disabled"`
	Endpoint    string  `json:"endpoint"`
	InstallID   string  `json:"install_id"`
	LastPing    string  `json:"last_ping,omitempty"`
	Preview     Payload `json:"preview"`
}

type pingResponse struct {
	OK     bool `json:"ok"`
	Latest *struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
	} `json:"latest"`
}

type Manager struct {
	S            *store.Store
	Version      string
	Commit       string
	AutoUpdateFn func() bool
	PrimaryFn    func() string
	SourcesFn    func() map[string]int
	IOSCountFn   func() int
	OnNewRelease func()
	HTTPClient   *http.Client

	mu       sync.Mutex
	lastPing string
}

func New(s *store.Store, version, commit string) *Manager {
	m := &Manager{
		S:          s,
		Version:    strings.TrimSpace(version),
		Commit:     shortSHA(commit),
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}
	if s != nil {
		m.lastPing = s.Get("telemetry.last_ping")
	}
	return m
}

func Endpoint() string {
	if u := strings.TrimSpace(os.Getenv("LANDLINE_TELEMETRY_URL")); u != "" {
		return u
	}
	return DefaultEndpoint
}

func EnvDisabled() bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("LANDLINE_TELEMETRY"))); v == "0" || v == "false" || v == "off" {
		return true
	}
	if v := strings.TrimSpace(os.Getenv("DO_NOT_TRACK")); v == "1" || strings.EqualFold(v, "true") {
		return true
	}
	return false
}

func (m *Manager) Enabled() bool {
	if EnvDisabled() {
		return false
	}
	if m.S != nil {
		switch m.S.Get("telemetry.enabled") {
		case "0", "false":
			return false
		case "1", "true":
			return true
		}
		switch m.S.Get("telemetry") {
		case "off", "0", "false":
			return false
		case "on", "1", "true":
			return true
		}
	}
	return true
}

func (m *Manager) SetEnabled(on bool) {
	if m.S == nil {
		return
	}
	if on {
		m.S.Set("telemetry.enabled", "1")
		m.S.Set("telemetry", "on")
	} else {
		m.S.Set("telemetry.enabled", "0")
		m.S.Set("telemetry", "off")
	}
}

func (m *Manager) InstallID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.S != nil {
		if id := strings.TrimSpace(m.S.Get("telemetry.install_id")); id != "" {
			return id
		}
	}
	id := newUUIDv4()
	if m.S != nil {
		m.S.Set("telemetry.install_id", id)
	}
	return id
}

func (m *Manager) Snapshot() Payload {
	p := Payload{
		InstallID:    m.InstallID(),
		AppVersion:   m.Version,
		AppCommit:    m.Commit,
		Sources:      map[string]int{},
		Agents:       map[string]int{},
		PrimaryInbox: "none",
	}
	if m.AutoUpdateFn != nil {
		p.AutoUpdate = m.AutoUpdateFn()
	}
	if m.SourcesFn != nil {
		if src := m.SourcesFn(); src != nil {
			p.Sources = src
		}
	}
	if m.S != nil {
		for _, ag := range m.S.Agents() {
			k := normalizeAgentKind(ag)
			p.Agents[k]++
		}
		p.EventsTotal, p.Events24h = eventCounts(m.S)
	}
	if m.PrimaryFn != nil {
		if pi := strings.TrimSpace(m.PrimaryFn()); pi != "" {
			p.PrimaryInbox = pi
		}
	}
	if m.IOSCountFn != nil {
		p.IOSDevices = m.IOSCountFn()
	}
	return p
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	lp := m.lastPing
	m.mu.Unlock()
	snap := m.Snapshot()
	return Status{
		Enabled:     m.Enabled(),
		EnvDisabled: EnvDisabled(),
		Endpoint:    Endpoint(),
		InstallID:   snap.InstallID,
		LastPing:    lp,
		Preview:     snap,
	}
}

// Ping sends one anonymous heartbeat. Returns nil when telemetry is disabled.
func (m *Manager) Ping(ctx context.Context) error {
	if !m.Enabled() {
		return nil
	}
	payload := m.Snapshot()
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, Endpoint(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Landline/"+m.Version)
	client := m.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telemetry returned HTTP %d", resp.StatusCode)
	}
	now := store.Now()
	m.mu.Lock()
	m.lastPing = now
	m.mu.Unlock()
	if m.S != nil {
		m.S.Set("telemetry.last_ping", now)
	}
	var pr pingResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&pr); err == nil && pr.Latest != nil {
		remote := shortSHA(pr.Latest.Commit)
		if remote != "" && m.Commit != "" && m.Commit != "dev" && !strings.EqualFold(remote, m.Commit) {
			if m.OnNewRelease != nil {
				m.OnNewRelease()
			}
		}
	}
	return nil
}

// RunLoop sends a heartbeat shortly after startup and every 6 hours while running.
func (m *Manager) RunLoop(stop <-chan struct{}) {
	if EnvDisabled() {
		return
	}
	runOnce := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = m.Ping(ctx)
	}
	timer := time.NewTimer(startupDelay)
	defer timer.Stop()
	select {
	case <-stop:
		return
	case <-timer.C:
		runOnce()
	}
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			runOnce()
		}
	}
}

func eventCounts(s *store.Store) (total int, last24h int) {
	if s == nil || s.DB == nil {
		return 0, 0
	}
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM events").Scan(&total)
	cutoff := store.Stamp(time.Now().UTC().Add(-24 * time.Hour))
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM events WHERE at >= ?", cutoff).Scan(&last24h)
	return total, last24h
}

func normalizeAgentKind(ag store.Agent) string {
	if prod := strings.ToLower(strings.TrimSpace(ag.Config["product"])); prod != "" {
		return sanitizeKey(prod)
	}
	if k := strings.ToLower(strings.TrimSpace(ag.Kind)); k != "" {
		return sanitizeKey(k)
	}
	return "custom"
}

func sanitizeKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "custom"
	}
	if len(out) > 32 {
		return out[:32]
	}
	return out
}

func shortSHA(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
