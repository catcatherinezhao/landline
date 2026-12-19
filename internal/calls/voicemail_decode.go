package calls

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// VoicemailSyncInfo describes the state of macOS's FaceTimeMessageStore voicemail database,
// including CloudKit sync diagnostics from ANSCKEVENT.
type VoicemailSyncInfo struct {
	Present       bool   `json:"present"`
	Count         int    `json:"count"`
	SyncState     string `json:"sync_state"` // ok | icloud_disabled | sync_error | unavailable
	ErrorDomain   string `json:"error_domain,omitempty"`
	ErrorCode     int    `json:"error_code,omitempty"`
	FailureCount  int    `json:"failure_count,omitempty"`
	LastSyncAt    string `json:"last_sync_at,omitempty"`
	Fix           string `json:"fix,omitempty"`
}

// formatUUID16 converts a 16-byte raw CoreData UUID blob (or hex string) into canonical uppercase UUID form.
func formatUUID16(raw []byte) string {
	if len(raw) == 16 {
		h := strings.ToUpper(hex.EncodeToString(raw))
		return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
	}
	s := strings.TrimSpace(string(raw))
	if len(s) == 32 && isHex(s) {
		h := strings.ToUpper(s)
		return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
	}
	if len(s) == 36 && strings.Count(s, "-") == 4 {
		return strings.ToUpper(s)
	}
	return ""
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

type cachedAssets struct {
	transcriptPath string
	assetPath      string
}

// loadAssetFileCache parses FaceTimeMessageStore's Data Store/assetFile.cache (if present)
// into a UUID -> {transcriptPath, assetPath} lookup map.
func loadAssetFileCache(storeDir string) map[string]cachedAssets {
	out := map[string]cachedAssets{}
	raw, err := os.ReadFile(filepath.Join(storeDir, "assetFile.cache"))
	if err != nil || len(raw) == 0 {
		return out
	}
	var doc struct {
		ValueMap []json.RawMessage `json:"valueMap"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.ValueMap) < 2 {
		return out
	}
	for i := 0; i+1 < len(doc.ValueMap); i += 2 {
		var key string
		if json.Unmarshal(doc.ValueMap[i], &key) != nil || key == "" {
			continue
		}
		var entry struct {
			TranscriptURL string `json:"transcriptURL"`
			AssetURL      string `json:"assetURL"`
		}
		if json.Unmarshal(doc.ValueMap[i+1], &entry) != nil {
			continue
		}
		ca := cachedAssets{
			transcriptPath: fileURLToPath(entry.TranscriptURL),
			assetPath:      fileURLToPath(entry.AssetURL),
		}
		if ca.transcriptPath != "" || ca.assetPath != "" {
			out[strings.ToUpper(key)] = ca
		}
	}
	return out
}

func fileURLToPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "file://") {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return u.Path
	}
	return raw
}

// resolveCoreDataBlob resolves inline CoreData blobs (0x01 prefix or raw) as well as
// external-storage references (0x02 + NUL-terminated UUID in .<name>_SUPPORT/_EXTERNAL_DATA/<UUID>).
func resolveCoreDataBlob(raw []byte, storePath string) []byte {
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == 0x02 && len(raw) >= 16 && len(raw) <= 128 {
		name := strings.TrimRight(string(raw[1:]), "\x00\r\n ")
		if name != "" && !strings.ContainsAny(name, `/\`) {
			base := strings.TrimSuffix(filepath.Base(storePath), filepath.Ext(storePath))
			extPath := filepath.Join(filepath.Dir(storePath), "."+base+"_SUPPORT", "_EXTERNAL_DATA", name)
			if data, err := os.ReadFile(extPath); err == nil && len(data) > 0 {
				return data
			}
		}
	}
	if raw[0] == 0x01 && len(raw) > 1 {
		// CoreData inline external-storage wrapper prefixes a single 0x01 byte.
		inner := raw[1:]
		if bytes.HasPrefix(inner, []byte("bplist00")) || inner[0] == '{' || inner[0] == '[' || unicode.IsLetter(rune(inner[0])) {
			return inner
		}
	}
	return raw
}

// findVoicemailFiles locates the local transcript and audio/video asset files on disk for a voicemail UUID.
func findVoicemailFiles(storeDir, uuid, fileType, transcriptType string, cache map[string]cachedAssets) (transcriptFile, audioFile string) {
	if uuid == "" {
		return "", ""
	}
	upper := strings.ToUpper(uuid)
	if ca, ok := cache[upper]; ok {
		if ca.transcriptPath != "" && fileExists(ca.transcriptPath) {
			transcriptFile = ca.transcriptPath
		}
		if ca.assetPath != "" && fileExists(ca.assetPath) {
			audioFile = ca.assetPath
		}
	}
	if len(upper) >= 2 {
		bucketDir := filepath.Join(storeDir, "Assets", upper[:2])
		if transcriptFile == "" {
			trExts := []string{".transcript", ".plist", ".json", ".txt"}
			if ext := extFromType(transcriptType); ext != "" {
				trExts = append([]string{ext}, trExts...)
			}
			for _, ext := range trExts {
				cand := filepath.Join(bucketDir, upper+ext)
				if fileExists(cand) {
					transcriptFile = cand
					break
				}
			}
		}
		if audioFile == "" {
			mediaExts := []string{".amr", ".m4a", ".caf", ".MOV", ".mov", ".mp4", ".wav"}
			if ext := extFromType(fileType); ext != "" {
				mediaExts = append([]string{ext}, mediaExts...)
			}
			for _, ext := range mediaExts {
				cand := filepath.Join(bucketDir, upper+ext)
				if fileExists(cand) {
					audioFile = cand
					break
				}
			}
		}
	}
	return transcriptFile, audioFile
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() > 0
}

func extFromType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	switch {
	case t == "":
		return ""
	case strings.Contains(t, "amr"):
		return ".amr"
	case strings.Contains(t, "mpeg-4-audio"), strings.Contains(t, "m4a"):
		return ".m4a"
	case strings.Contains(t, "quicktime"), strings.Contains(t, "mov"):
		return ".MOV"
	case strings.Contains(t, "mpeg-4"), strings.Contains(t, "mp4"):
		return ".mp4"
	case strings.Contains(t, "caf"):
		return ".caf"
	case strings.Contains(t, "plist"):
		return ".plist"
	case strings.Contains(t, "transcript"):
		return ".transcript"
	case strings.HasPrefix(t, "."):
		return t
	}
	return ""
}

// decodeTranscriptBytes extracts clean human-readable transcript text from any format Apple uses:
// plain UTF-8 text, JSON (including SFTranscription segments), binary/XML plists (NSKeyedArchiver),
// or fallback printable text.
func decodeTranscriptBytes(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	// 1. JSON payload (e.g. {"transcript": "..."}, {"formattedString": "..."}, {"segments": [...]})
	if raw[0] == '{' || raw[0] == '[' {
		if s := extractTextFromJSON(raw); s != "" {
			return s
		}
	}
	// 2. Apple binary plist or XML plist (NSKeyedArchiver SFTranscription / FTTranscript / NSAttributedString)
	if bytes.HasPrefix(raw, []byte("bplist00")) || bytes.HasPrefix(raw, []byte("<?xml")) {
		if s := extractTextFromPlist(raw); s != "" {
			return s
		}
	}
	// 3. Plain UTF-8 text without control characters
	if isCleanUTF8Text(raw) {
		s := strings.TrimSpace(string(raw))
		if len(s) >= 2 && !isArchiveNoise(s) {
			return s
		}
	}
	// 4. Fallback printable scan (filtering out archive boilerplate)
	return printable(raw)
}

func isCleanUTF8Text(b []byte) bool {
	for _, r := range string(b) {
		if r == unicode.ReplacementChar {
			return false
		}
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func extractTextFromPlist(raw []byte) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", "-")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return ""
	}
	return extractTextFromJSON(out)
}

func extractTextFromJSON(raw []byte) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	// First look for explicit well-known transcript/summary keys anywhere in the JSON tree.
	for _, key := range []string{"formattedString", "transcript", "transcription", "summary", "text", "NS.string"} {
		if s := findBestStringKey(v, key); s != "" {
			return s
		}
	}
	// Second, assemble SFTranscription-style segments array if present.
	if segs := collectSegmentStrings(v); segs != "" {
		return segs
	}
	// Third, handle NSKeyedArchiver $objects array: pick the longest human-language string.
	if m, ok := v.(map[string]any); ok {
		if objs, ok := m["$objects"].([]any); ok {
			best := ""
			for _, item := range objs {
				s, ok := item.(string)
				if !ok {
					continue
				}
				s = strings.TrimSpace(s)
				if len(s) <= len(best) || isArchiveNoise(s) {
					continue
				}
				if len(strings.Fields(s)) >= 2 || len(s) >= 12 {
					best = s
				}
			}
			if best != "" {
				return best
			}
		}
	}
	return ""
}

func findBestStringKey(v any, wantKey string) string {
	best := ""
	var walk func(any)
	walk = func(node any) {
		switch x := node.(type) {
		case map[string]any:
			for k, val := range x {
				if strings.EqualFold(k, wantKey) {
					if s, ok := val.(string); ok {
						s = strings.TrimSpace(s)
						if len(s) > len(best) && !isArchiveNoise(s) {
							best = s
						}
					}
				}
				walk(val)
			}
		case []any:
			for _, el := range x {
				walk(el)
			}
		}
	}
	walk(v)
	return best
}

func collectSegmentStrings(v any) string {
	var parts []string
	var walk func(any)
	walk = func(node any) {
		switch x := node.(type) {
		case map[string]any:
			if segs, ok := x["segments"].([]any); ok {
				for _, seg := range segs {
					if sm, ok := seg.(map[string]any); ok {
						for _, k := range []string{"substring", "text", "word"} {
							if s, ok := sm[k].(string); ok && strings.TrimSpace(s) != "" {
								parts = append(parts, strings.TrimSpace(s))
								break
							}
						}
					}
				}
			}
			for _, val := range x {
				walk(val)
			}
		case []any:
			for _, el := range x {
				walk(el)
			}
		}
	}
	walk(v)
	return strings.TrimSpace(strings.Join(parts, " "))
}

func isArchiveNoise(s string) bool {
	if s == "" || s == "$null" || strings.HasPrefix(s, "$") {
		return true
	}
	if strings.HasPrefix(s, "NS") && !strings.Contains(s, " ") {
		return true
	}
	if strings.HasPrefix(s, "SF") && !strings.Contains(s, " ") {
		return true
	}
	if strings.HasPrefix(s, "FT") && !strings.Contains(s, " ") {
		return true
	}
	if strings.HasPrefix(s, "com.apple.") && !strings.Contains(s, " ") {
		return true
	}
	if strings.HasPrefix(s, "file://") || strings.HasPrefix(s, "/Users/") || strings.HasPrefix(s, "/var/") {
		return true
	}
	return false
}
