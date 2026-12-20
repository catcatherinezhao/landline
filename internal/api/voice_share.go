package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/delty/landline/internal/core"
	"github.com/delty/landline/internal/store"
	"github.com/delty/landline/internal/voice"
)

const (
	maxShareRequestBytes = 64 << 20 // 64 MiB total multipart upload
	maxShareFileBytes    = 48 << 20 // 48 MiB per individual file
	maxShareFiles        = 10
	maxAudioSTTBytes     = 32 << 20
)

type sharedFileRecord struct {
	Kind       string `json:"kind"` // photo | audio | video | pdf | file
	Filename   string `json:"filename"`
	Path       string `json:"path"`
	MimeType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	Transcript string `json:"transcript,omitempty"`
}

// POST /v1/voice/share — receives photos, audio, videos, links, text, and files from the iOS Share Sheet,
// saves media safely into Landline's local shared/ folder, auto-transcribes shared audio, and dispatches
// straight to the Landline inbox (or a selected thread/agent) as an authenticated USER_PROMPT.
func (s *Server) voiceShare(w http.ResponseWriter, r *http.Request, c *caller) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	tStart := time.Now()
	mgr := s.voiceMgr()
	cfg := mgr.Config()
	dispID := core.NewID("vdp")

	var (
		note            string
		sharedText      string
		sharedTitle     string
		urls            []string
		mode            string
		explicitHarness string
		explicitThread  string
		explicitAgent   string
		source          = "ios-share"
		syncDelivery    bool
		uploaded        []sharedFileRecord
		sttMsTotal      int64
		sttProvider     string
	)

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxShareRequestBytes)
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			fail(w, 400, "could not read shared upload", err.Error())
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		note = strings.TrimSpace(r.FormValue("note"))
		sharedText = strings.TrimSpace(r.FormValue("text"))
		sharedTitle = strings.TrimSpace(r.FormValue("title"))
		mode = strings.TrimSpace(r.FormValue("mode"))
		explicitHarness = strings.TrimSpace(r.FormValue("target_harness"))
		explicitThread = strings.TrimSpace(r.FormValue("target_thread_id"))
		explicitAgent = strings.TrimSpace(r.FormValue("target_agent_id"))
		if v := strings.TrimSpace(r.FormValue("source")); v != "" {
			source = v
		}
		syncDelivery = r.FormValue("sync") == "1" || strings.EqualFold(r.FormValue("sync"), "true")

		if r.MultipartForm != nil {
			for _, u := range r.MultipartForm.Value["url"] {
				if u = strings.TrimSpace(u); u != "" {
					urls = append(urls, u)
				}
			}
			for _, raw := range r.MultipartForm.Value["urls"] {
				raw = strings.TrimSpace(raw)
				if raw == "" {
					continue
				}
				var parsed []string
				if strings.HasPrefix(raw, "[") && json.Unmarshal([]byte(raw), &parsed) == nil {
					for _, u := range parsed {
						if u = strings.TrimSpace(u); u != "" {
							urls = append(urls, u)
						}
					}
				} else {
					urls = append(urls, raw)
				}
			}

			var fileHeaders []*multipart.FileHeader
			fileHeaders = append(fileHeaders, r.MultipartForm.File["files"]...)
			fileHeaders = append(fileHeaders, r.MultipartForm.File["file"]...)
			if len(fileHeaders) > maxShareFiles {
				fileHeaders = fileHeaders[:maxShareFiles]
			}

			for idx, fh := range fileHeaders {
				rec, audioData, err := saveSharedMultipartFile(dispID, idx, fh)
				if err != nil {
					fail(w, 400, "could not save shared file", err.Error())
					return
				}
				if rec.Kind == "audio" && len(audioData) > 0 && len(audioData) <= maxAudioSTTBytes {
					vocab := mgr.Vocab()
					terms := mgr.TermStrings(80)
					trCtx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
					txt, used, ms, err := voice.Transcribe(trCtx, voice.TranscribeRequest{
						Provider:    cfg.Provider,
						Audio:       audioData,
						Filename:    rec.Filename,
						MimeType:    rec.MimeType,
						Terms:       terms,
						Corrections: vocab.Corrections,
					})
					cancel()
					if err == nil && strings.TrimSpace(txt) != "" {
						cleaned, _ := mgr.ApplyCorrections(txt)
						rec.Transcript = strings.TrimSpace(cleaned)
						sttMsTotal += ms
						if sttProvider == "" {
							sttProvider = used
						}
					}
				}
				uploaded = append(uploaded, rec)
			}
		}
	} else {
		var req struct {
			Note           string   `json:"note"`
			Text           string   `json:"text"`
			Title          string   `json:"title"`
			URL            string   `json:"url"`
			URLs           []string `json:"urls"`
			Mode           string   `json:"mode"`
			TargetHarness  string   `json:"target_harness"`
			TargetThreadID string   `json:"target_thread_id"`
			TargetAgentID  string   `json:"target_agent_id"`
			Source         string   `json:"source"`
			Sync           bool     `json:"sync"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			fail(w, 400, "invalid JSON", "")
			return
		}
		note = strings.TrimSpace(req.Note)
		sharedText = strings.TrimSpace(req.Text)
		sharedTitle = strings.TrimSpace(req.Title)
		if u := strings.TrimSpace(req.URL); u != "" {
			urls = append(urls, u)
		}
		for _, u := range req.URLs {
			if u = strings.TrimSpace(u); u != "" {
				urls = append(urls, u)
			}
		}
		mode = strings.TrimSpace(req.Mode)
		explicitHarness = strings.TrimSpace(req.TargetHarness)
		explicitThread = strings.TrimSpace(req.TargetThreadID)
		explicitAgent = strings.TrimSpace(req.TargetAgentID)
		if v := strings.TrimSpace(req.Source); v != "" {
			source = v
		}
		syncDelivery = req.Sync
	}

	urls = dedupeStrings(urls)
	if note == "" && sharedText == "" && len(urls) == 0 && len(uploaded) == 0 {
		fail(w, 400, "nothing shared", "include a note, link, text, or media file")
		return
	}

	promptBody := formatSharedPrompt(note, sharedTitle, sharedText, urls, uploaded)

	// Resolve target using the exact same default Landline inbox routing as voiceDispatch.
	effectiveMode := mode
	if effectiveMode == "" {
		effectiveMode = cfg.RoutingMode
	}
	if effectiveMode == "" {
		effectiveMode = "inbox"
	}

	defaultHarness := strings.TrimSpace(cfg.DefaultHarness)
	if defaultHarness == "" {
		defaultHarness = "antigravity-app"
	}

	var target voice.DispatchTarget
	switch {
	case explicitHarness != "" && explicitThread != "":
		target = voice.DispatchTarget{Kind: "thread", Harness: explicitHarness, ThreadID: explicitThread, Title: voice.ShortTitle(promptBody), Reason: "Selected thread"}
	case explicitHarness != "" && explicitThread == "":
		target = voice.DispatchTarget{Kind: "new_thread", Harness: explicitHarness, Title: voice.ShortTitle(promptBody), Reason: "Requested new thread"}
	case explicitAgent != "":
		ag := s.resolveTargetAgent(explicitAgent)
		title := explicitAgent
		if ag != nil {
			title = firstNonEmpty(ag.Name, ag.ID)
		}
		target = voice.DispatchTarget{Kind: "agent", AgentID: explicitAgent, Title: title, Reason: "Selected agent"}
	case effectiveMode == "new_thread":
		target = voice.DispatchTarget{Kind: "new_thread", Harness: defaultHarness, Title: voice.ShortTitle(promptBody), Reason: "New thread mode"}
	default:
		inboxAg := s.resolveVoiceInboxAgent(cfg.DefaultAgent)
		if inboxAg != nil {
			target = voice.DispatchTarget{Kind: "agent", AgentID: inboxAg.ID, Title: firstNonEmpty(inboxAg.Name, inboxAg.ID), Reason: "Landline inbox"}
		} else {
			target = voice.DispatchTarget{Kind: "new_thread", Harness: defaultHarness, Title: voice.ShortTitle(promptBody), Reason: "No inbox agent connected"}
		}
	}

	provider := sttProvider
	if provider == "" {
		provider = "share"
	}
	disp := voice.Dispatch{
		ID:            dispID,
		RawTranscript: promptBody,
		Transcript:    promptBody,
		Provider:      provider,
		Status:        "routed",
		Target:        target,
		Latency: voice.DispatchLatency{
			STTMs:   sttMsTotal,
			TotalMs: time.Since(tStart).Milliseconds(),
		},
		Source:    source,
		CreatedAt: store.Now(),
	}
	disp = mgr.RecordDispatch(disp)

	if syncDelivery {
		disp = s.deliverVoiceDispatch(disp)
	} else {
		go s.deliverVoiceDispatch(disp)
	}

	s.S.Log("info", "voice", "shared items received from iOS", map[string]any{
		"dispatch_id": disp.ID,
		"files":       len(uploaded),
		"urls":        len(urls),
		"has_note":    note != "",
		"target":      target.Kind,
	})

	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"dispatch": disp,
		"files":    uploaded,
		"urls":     urls,
	})
}

func saveSharedMultipartFile(dispID string, idx int, fh *multipart.FileHeader) (sharedFileRecord, []byte, error) {
	src, err := fh.Open()
	if err != nil {
		return sharedFileRecord{}, nil, err
	}
	defer src.Close()

	data, err := io.ReadAll(io.LimitReader(src, maxShareFileBytes+1))
	if err != nil {
		return sharedFileRecord{}, nil, err
	}
	if int64(len(data)) > maxShareFileBytes {
		return sharedFileRecord{}, nil, fmt.Errorf("file %q exceeds %d MB limit", fh.Filename, maxShareFileBytes>>20)
	}

	mimeType := strings.TrimSpace(fh.Header.Get("Content-Type"))
	if mimeType == "" || mimeType == "application/octet-stream" {
		if ext := filepath.Ext(fh.Filename); ext != "" {
			if byExt := mime.TypeByExtension(strings.ToLower(ext)); byExt != "" {
				mimeType = byExt
			}
		}
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		if len(data) > 0 {
			mimeType = http.DetectContentType(data)
		} else {
			mimeType = "application/octet-stream"
		}
	}
	if semi := strings.Index(mimeType, ";"); semi > 0 {
		mimeType = strings.TrimSpace(mimeType[:semi])
	}

	safeName := sanitizeSharedFilename(fh.Filename, mimeType, idx)
	dayDir := filepath.Join(store.Home(), "shared", time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dayDir, 0o700); err != nil {
		return sharedFileRecord{}, nil, err
	}
	dstPath := filepath.Join(dayDir, fmt.Sprintf("%s_%02d_%s", dispID, idx+1, safeName))
	if err := os.WriteFile(dstPath, data, 0o600); err != nil {
		return sharedFileRecord{}, nil, err
	}

	kind := classifySharedFile(safeName, mimeType)
	rec := sharedFileRecord{
		Kind:      kind,
		Filename:  safeName,
		Path:      dstPath,
		MimeType:  mimeType,
		SizeBytes: int64(len(data)),
	}
	if kind == "audio" {
		return rec, data, nil
	}
	return rec, nil, nil
}

func sanitizeSharedFilename(raw, mimeType string, idx int) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	if base == "" || base == "." || base == ".." || base == "/" {
		base = fmt.Sprintf("shared_%d", idx+1)
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('_')
		}
	}
	clean := strings.Trim(b.String(), "._")
	if clean == "" {
		clean = fmt.Sprintf("shared_%d", idx+1)
	}
	if len(clean) > 96 {
		ext := filepath.Ext(clean)
		stem := strings.TrimSuffix(clean, ext)
		if len(stem) > 80 {
			stem = stem[:80]
		}
		clean = stem + ext
	}
	if filepath.Ext(clean) == "" {
		if exts, err := mime.ExtensionsByType(mimeType); err == nil && len(exts) > 0 {
			clean += exts[0]
		}
	}
	return clean
}

func classifySharedFile(filename, mimeType string) string {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	ext := strings.ToLower(filepath.Ext(filename))
	switch {
	case strings.HasPrefix(m, "image/") || ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".heic" || ext == ".heif" || ext == ".webp" || ext == ".gif":
		return "photo"
	case strings.HasPrefix(m, "audio/") || ext == ".m4a" || ext == ".mp3" || ext == ".wav" || ext == ".aac" || ext == ".ogg" || ext == ".opus" || ext == ".caf" || ext == ".flac":
		return "audio"
	case strings.HasPrefix(m, "video/") || ext == ".mp4" || ext == ".mov" || ext == ".m4v" || ext == ".webm":
		return "video"
	case m == "application/pdf" || ext == ".pdf":
		return "pdf"
	default:
		return "file"
	}
}

func formatSharedPrompt(note, title, sharedText string, urls []string, files []sharedFileRecord) string {
	var sb strings.Builder
	if note != "" {
		sb.WriteString(note)
		sb.WriteString("\n\n")
	}
	sb.WriteString("Shared from iPhone:")
	if title != "" && len(urls) == 0 && note == "" {
		sb.WriteString("\n- Title: ")
		sb.WriteString(title)
	}
	for i, u := range urls {
		sb.WriteString("\n- Link: ")
		sb.WriteString(u)
		if i == 0 && title != "" && title != u {
			sb.WriteString(" (")
			sb.WriteString(title)
			sb.WriteString(")")
		}
	}
	for _, f := range files {
		label := strings.ToUpper(f.Kind[:1]) + f.Kind[1:]
		sb.WriteString(fmt.Sprintf("\n- %s: %s (%s, %s)", label, f.Path, f.MimeType, formatBytesShort(f.SizeBytes)))
		if f.Transcript != "" {
			sb.WriteString("\n  Audio transcript: ")
			sb.WriteString(f.Transcript)
		}
	}
	if sharedText != "" && sharedText != note {
		// Avoid duplicating a raw URL already listed above.
		if !(len(urls) == 1 && strings.TrimSpace(sharedText) == urls[0]) {
			sb.WriteString("\n- Text: ")
			sb.WriteString(store.Clip(sharedText, 8000))
		}
	}
	return strings.TrimSpace(sb.String())
}

func formatBytesShort(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
