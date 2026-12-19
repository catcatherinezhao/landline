package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/delty/landline/internal/telemetry"
)

func (s *Server) telemetryMgr() *telemetry.Manager {
	s.telemetryMu.Lock()
	defer s.telemetryMu.Unlock()
	if s.Telemetry == nil {
		m := telemetry.New(s.S, Version, BuildCommit)
		m.AutoUpdateFn = func() bool {
			return s.updaterMgr().AutoUpdateEnabled()
		}
		m.PrimaryFn = func() string {
			if s.P == nil {
				return "none"
			}
			if ag := s.P.PrimaryInboxAgent(); ag != nil {
				if p := strings.TrimSpace(ag.Config["product"]); p != "" {
					return strings.ToLower(p)
				}
				if k := strings.TrimSpace(ag.Kind); k != "" {
					return strings.ToLower(k)
				}
				return strings.ToLower(ag.ID)
			}
			return "none"
		}
		m.SourcesFn = func() map[string]int {
			out := map[string]int{}
			if s.S == nil {
				return out
			}
			var gmails []string
			s.S.GetJSON("gmail.accounts", &gmails)
			if len(gmails) > 0 {
				out["gmail"] = len(gmails)
			}
			var imaps []string
			s.S.GetJSON("email.accounts", &imaps)
			if len(imaps) > 0 {
				out["imap"] = len(imaps)
			}
			if s.S.Get("imessage.enabled") == "1" {
				out["imessage"] = 1
			}
			if s.S.Get("calls.enabled") == "1" {
				out["calls"] = 1
			}
			if s.S.Get("contacts.enabled") == "1" {
				out["contacts"] = 1
			}
			if (s.WA != nil && s.WA.Paired()) || s.S.Get("whatsapp.enabled") == "1" {
				out["whatsapp"] = 1
			}
			var devs []json.RawMessage
			s.S.GetJSON(voiceDevicesKVKey, &devs)
			if len(devs) > 0 {
				out["voice"] = len(devs)
			}
			return out
		}
		m.IOSCountFn = func() int {
			if s.S == nil {
				return 0
			}
			var devs []json.RawMessage
			s.S.GetJSON(voiceDevicesKVKey, &devs)
			return len(devs)
		}
		m.OnNewRelease = func() {
			s.updaterMgr().TriggerCheck()
		}
		s.Telemetry = m
	}
	return s.Telemetry
}

func (s *Server) StartTelemetryLoop(stop <-chan struct{}) {
	s.telemetryMgr().RunLoop(stop)
}

func (s *Server) telemetryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/v1/telemetry/status", s.admin(s.telemetryStatus))
	mux.HandleFunc("/v1/telemetry/config", s.localAdmin(s.telemetryConfig))
}

func (s *Server) telemetryStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":     true,
		"status": s.telemetryMgr().Status(),
	})
}

func (s *Server) telemetryConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || req.Enabled == nil {
		fail(w, 400, "invalid JSON", `send {"enabled": true} or {"enabled": false}`)
		return
	}
	mgr := s.telemetryMgr()
	mgr.SetEnabled(*req.Enabled)
	if s.S != nil {
		s.S.Log("info", "telemetry", "updated telemetry setting", map[string]any{"enabled": *req.Enabled})
	}
	writeJSON(w, 200, map[string]any{
		"ok":     true,
		"status": mgr.Status(),
	})
}
