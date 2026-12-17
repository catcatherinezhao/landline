package api

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/delty/landline/internal/osx"
	"github.com/delty/landline/internal/store"
)

type notifyConfig struct {
	NtfyURL string `json:"ntfy_url"`
	MacOS   bool   `json:"macos"`
}

// notifyRequest holds parameters for a user alert sent via notify_user or /v1/notify.
type notifyRequest struct {
	AgentID  string
	Title    string
	Message  string
	Priority string
	ClickURL string
	Harness  string
	ThreadID string
	CaseID   string
}

func (s *Server) loadNotifyConfig() notifyConfig {
	cfg := notifyConfig{MacOS: true}
	if !s.S.GetJSON("notify.config", &cfg) {
		cfg.MacOS = true
	}
	return cfg
}

func validNtfyURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Trim(u.Path, "/") == "" {
		return fmt.Errorf("ntfy URL must include scheme, host, and topic (for example https://ntfy.sh/my-topic)")
	}
	return nil
}

// ResolveNotifyDeepLink resolves the harness-specific thread deep link (or Landline fallback)
// for an alert. An explicit valid clickURL always takes precedence.
func ResolveNotifyDeepLink(harness, threadID, caseID, explicitClickURL, baseURL string) string {
	explicitClickURL = strings.TrimSpace(explicitClickURL)
	if explicitClickURL != "" {
		if u, err := url.Parse(explicitClickURL); err == nil && u.Scheme != "" {
			return explicitClickURL
		}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:47600"
	}
	threadID = strings.TrimSpace(threadID)
	caseID = strings.TrimSpace(caseID)
	harness = strings.ToLower(strings.TrimSpace(harness))
	if threadID != "" {
		switch harness {
		case "codex":
			return "codex://threads/" + url.PathEscape(threadID) + "?hostId=local"
		case "claude-code", "claude", "claude-desktop":
			return "claude://code/continue?session=" + url.QueryEscape(threadID)
		case "antigravity", "antigravity-app", "antigravity-cli", "agy":
			if caseID != "" {
				return base + "/#lifeline/" + url.PathEscape(caseID)
			}
			return base + "/open/thread?harness=antigravity&thread_id=" + url.QueryEscape(threadID)
		default:
			if caseID != "" {
				return base + "/#lifeline/" + url.PathEscape(caseID)
			}
			if harness != "" {
				return base + "/open/thread?harness=" + url.QueryEscape(harness) + "&thread_id=" + url.QueryEscape(threadID)
			}
		}
	}
	if caseID != "" {
		return base + "/#lifeline/" + url.PathEscape(caseID)
	}
	if harness == "antigravity" || harness == "antigravity-app" || harness == "antigravity-cli" || harness == "agy" {
		return "antigravity://open"
	}
	return ""
}

// openThreadRedirect handles GET /open/thread?harness=...&thread_id=...&case_id=...
// Redirects native-URI harnesses (codex, claude-code) directly and renders a clean minimal launcher page
// for harnesses without a direct thread URI (such as Antigravity, where antigravity://open focuses the app).
func (s *Server) openThreadRedirect(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	harness := strings.ToLower(strings.TrimSpace(q.Get("harness")))
	threadID := strings.TrimSpace(q.Get("thread_id"))
	caseID := strings.TrimSpace(q.Get("case_id"))
	switch harness {
	case "codex":
		if threadID != "" {
			http.Redirect(w, r, "codex://threads/"+url.PathEscape(threadID)+"?hostId=local", http.StatusFound)
			return
		}
	case "claude-code", "claude", "claude-desktop":
		if threadID != "" {
			http.Redirect(w, r, "claude://code/continue?session="+url.QueryEscape(threadID), http.StatusFound)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	appLink := ""
	appLabel := ""
	if harness == "antigravity" || harness == "antigravity-app" || harness == "antigravity-cli" || harness == "agy" {
		appLink = "antigravity://open"
		appLabel = "Open Antigravity"
	}
	caseLink := "/#lifeline"
	if caseID != "" {
		caseLink = "/#lifeline/" + url.PathEscape(caseID)
	}
	var btn string
	if appLink != "" {
		btn = fmt.Sprintf(`<a class="btn" href="%s">%s</a> `, html.EscapeString(appLink), html.EscapeString(appLabel))
	}
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Landline Thread</title><style>body{font-family:-apple-system,system-ui,sans-serif;max-width:520px;margin:48px auto;padding:0 20px;color:#1d1c1a;background:#f8f6f2}code{background:#ebe7df;padding:2px 6px;border-radius:4px;word-break:break-all}.btn{display:inline-block;margin-top:16px;padding:10px 16px;border-radius:6px;background:#1d1c1a;color:#fff;text-decoration:none;font-size:14px}.btn.sec{background:transparent;color:#1d1c1a;border:1px solid #c9c3b8}</style></head><body><h2>%s</h2><p>Thread: <code>%s</code></p><div>%s<a class="btn sec" href="%s">Open Lifeline</a></div></body></html>`,
		html.EscapeString(firstNonEmpty(harness, "Thread")), html.EscapeString(firstNonEmpty(threadID, "(none)")), btn, html.EscapeString(caseLink))
}

func (s *Server) notifyBaseURL() string {
	if ing := strings.TrimSpace(s.S.Get("ingress.url")); ing != "" {
		return strings.TrimRight(ing, "/")
	}
	addr := strings.TrimSpace(s.Addr)
	if addr == "" {
		addr = "127.0.0.1:47600"
	}
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/")
	}
	return "http://" + addr
}

// notifyUser sends a native macOS Notification Center alert and, when configured, an ntfy push notification.
func (s *Server) notifyUser(agentID, title, message, priority, clickURL string) (map[string]any, error) {
	return s.notifyUserReq(notifyRequest{
		AgentID:  agentID,
		Title:    title,
		Message:  message,
		Priority: priority,
		ClickURL: clickURL,
	})
}

func (s *Server) notifyUserReq(nr notifyRequest) (map[string]any, error) {
	title := strings.Join(strings.Fields(nr.Title), " ")
	message := strings.Join(strings.Fields(nr.Message), " ")
	if title == "" || message == "" {
		return nil, &apiErr{400, "invalid_request", "title and message are required", "", false}
	}
	if len(title) > 120 {
		title = store.Clip(title, 120)
	}
	if len(message) > 500 {
		message = store.Clip(message, 500)
	}
	priority := strings.ToLower(strings.TrimSpace(nr.Priority))
	switch priority {
	case "", "default", "normal":
		priority = "default"
	case "low", "high", "urgent", "max":
	default:
		priority = "default"
	}
	clickURL := ResolveNotifyDeepLink(nr.Harness, nr.ThreadID, nr.CaseID, nr.ClickURL, s.notifyBaseURL())

	cfg := s.loadNotifyConfig()
	channels := []string{}
	errs := []string{}

	if cfg.MacOS {
		// Pass title and message as argv to AppleScript so quotes/backslashes never inject code.
		script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
		if _, err := osx.Quick(5*time.Second, "", "/usr/bin/osascript", "-e", script, title, message); err != nil {
			errs = append(errs, "macos: "+err.Error())
		} else {
			channels = append(channels, "macos")
		}
	}

	if cfg.NtfyURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.NtfyURL, strings.NewReader(message))
		if err != nil {
			errs = append(errs, "ntfy: "+err.Error())
		} else {
			req.Header.Set("Title", title)
			if priority != "default" {
				req.Header.Set("Priority", priority)
			}
			if clickURL != "" {
				req.Header.Set("Click", clickURL)
				actions := "view, Open thread, " + clickURL
				lh := strings.ToLower(strings.TrimSpace(nr.Harness))
				if (lh == "antigravity" || lh == "antigravity-app" || lh == "antigravity-cli" || lh == "agy") && clickURL != "antigravity://open" {
					actions += "; view, Open Antigravity, antigravity://open"
				}
				req.Header.Set("Actions", actions)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				errs = append(errs, "ntfy: "+err.Error())
			} else {
				io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				if resp.StatusCode >= 300 {
					errs = append(errs, fmt.Sprintf("ntfy: HTTP %d", resp.StatusCode))
				} else {
					channels = append(channels, "ntfy")
				}
			}
		}
	}

	s.S.Log(map[bool]string{true: "info", false: "warn"}[len(channels) > 0], "notify", "user notified",
		map[string]any{"agent": nr.AgentID, "channels": channels, "priority": priority, "has_link": clickURL != "", "errors": len(errs)})
	if len(channels) == 0 && len(errs) > 0 {
		return nil, &apiErr{502, "notify_failed", strings.Join(errs, "; "), "check macOS notification permissions or the ntfy URL in Settings", true}
	}
	res := map[string]any{"ok": true, "channels": channels}
	if clickURL != "" {
		res["click_url"] = clickURL
	}
	if len(errs) > 0 {
		res["warnings"] = errs
	}
	return res, nil
}

// notifyAPI is GET/POST /v1/notify: read/update alert settings, or send an admin alert when title+message are provided.
func (s *Server) notifyAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, s.loadNotifyConfig())
		return
	}
	if r.Method != http.MethodPost {
		fail(w, 405, "use GET or POST", "")
		return
	}
	in := body(r)
	_, hasNtfy := in["ntfy_url"]
	_, hasMacOS := in["macos"]
	if !hasNtfy && !hasMacOS && (in["title"] != "" || in["message"] != "") {
		res, err := s.notifyUserReq(notifyRequest{
			AgentID:  "admin",
			Title:    in["title"],
			Message:  in["message"],
			Priority: in["priority"],
			ClickURL: in["click_url"],
			Harness:  in["harness"],
			ThreadID: in["thread_id"],
			CaseID:   in["case_id"],
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, res)
		return
	}
	cfg := s.loadNotifyConfig()
	if v, ok := in["ntfy_url"]; ok {
		v = strings.TrimSpace(v)
		if err := validNtfyURL(v); err != nil {
			fail(w, 400, err.Error(), "example: https://ntfy.sh/your-private-topic")
			return
		}
		cfg.NtfyURL = v
	}
	if v, ok := in["macos"]; ok {
		cfg.MacOS = v != "false" && v != "0"
	}
	s.S.SetJSON("notify.config", cfg)
	s.S.Log("info", "notify", "notification settings saved", map[string]any{"macos": cfg.MacOS, "ntfy_configured": cfg.NtfyURL != ""})
	writeJSON(w, 200, cfg)
}

// notifyTest is POST /v1/notify/test: sends one local test alert through configured channels.
func (s *Server) notifyTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	in := body(r)
	res, err := s.notifyUserReq(notifyRequest{
		AgentID:  "admin",
		Title:    firstNonEmpty(in["title"], "Landline test"),
		Message:  firstNonEmpty(in["message"], "Notifications from Landline are working."),
		Priority: firstNonEmpty(in["priority"], "default"),
		ClickURL: in["click_url"],
		Harness:  in["harness"],
		ThreadID: in["thread_id"],
		CaseID:   in["case_id"],
	})
	if err != nil {
		fail(w, 502, err.Error(), "check macOS Notifications or the ntfy URL")
		return
	}
	writeJSON(w, 200, res)
}
