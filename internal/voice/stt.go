package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/delty/landline/internal/osx"
)

// Provider endpoints (variables so tests can point at httptest servers).
var (
	DeepgramBaseURL = "https://api.deepgram.com/v1/listen"
	OpenAIBaseURL   = "https://api.openai.com/v1"
	GeminiBaseURL   = "https://generativelanguage.googleapis.com/v1beta/models"
)

// ProviderInfo describes one selectable transcription provider for the UI and iOS app.
type ProviderInfo struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Configured     bool   `json:"configured"`
	SupportsBias   bool   `json:"supports_bias"`
	SupportsStream bool   `json:"supports_stream"`
	Recommended    bool   `json:"recommended,omitempty"`
}

// ResolveAPIKey looks up a provider key in Keychain ("voice:key:<provider>"), env var, then ~/.env (in memory only).
func ResolveAPIKey(provider string) string {
	keychainName := ""
	envName := ""
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "deepgram", "deepgram-nova3":
		keychainName, envName = "voice:key:deepgram", "DEEPGRAM_API_KEY"
	case "openai", "openai-gpt4o-mini-transcribe", "openai-gpt4o-transcribe":
		keychainName, envName = "voice:key:openai", "OPENAI_API_KEY"
	case "gemini", "gemini-2.5-flash", "gemini-2.5-flash-lite":
		keychainName, envName = "voice:key:gemini", "GEMINI_API_KEY"
	default:
		return ""
	}
	if keychainName != "" {
		if v, err := osx.GetSecret(keychainName); err == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if envName != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v
		}
		if v := readDotEnvKey(envName); v != "" {
			return v
		}
	}
	return ""
}

func readDotEnvKey(name string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".env"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != name {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		return v
	}
	return ""
}

// ProvidersStatus lists all supported STT options and whether each has credentials available.
func ProvidersStatus() []ProviderInfo {
	hasDG := ResolveAPIKey("deepgram") != ""
	hasOA := ResolveAPIKey("openai") != ""
	hasGM := ResolveAPIKey("gemini") != ""
	return []ProviderInfo{
		{ID: "deepgram-nova3", Label: "Deepgram Nova-3", Configured: hasDG, SupportsBias: true, SupportsStream: true, Recommended: true},
		{ID: "openai-gpt4o-mini-transcribe", Label: "OpenAI GPT-4o Mini Transcribe", Configured: hasOA, SupportsBias: true, SupportsStream: false},
		{ID: "openai-gpt4o-transcribe", Label: "OpenAI GPT-4o Transcribe", Configured: hasOA, SupportsBias: true, SupportsStream: false},
		{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash", Configured: hasGM, SupportsBias: true, SupportsStream: false},
		{ID: "gemini-2.5-flash-lite", Label: "Gemini 2.5 Flash Lite", Configured: hasGM, SupportsBias: true, SupportsStream: false},
		{ID: "apple-on-device", Label: "Apple On-Device Speech", Configured: true, SupportsBias: true, SupportsStream: true},
	}
}

// EffectiveProvider picks the concrete STT engine when cfg.Provider is "auto" or empty.
func EffectiveProvider(requested string) string {
	p := strings.TrimSpace(strings.ToLower(requested))
	if p != "" && p != "auto" {
		return p
	}
	if ResolveAPIKey("deepgram") != "" {
		return "deepgram-nova3"
	}
	if ResolveAPIKey("openai") != "" {
		return "openai-gpt4o-mini-transcribe"
	}
	if ResolveAPIKey("gemini") != "" {
		return "gemini-2.5-flash"
	}
	return "apple-on-device"
}

// TranscribeRequest encapsulates audio bytes plus self-learning vocabulary context.
type TranscribeRequest struct {
	Provider    string
	Audio       []byte
	Filename    string
	MimeType    string
	Terms       []string
	Corrections []Correction
	APIKey      string // optional override for tests
}

// Transcribe transcribes short or long audio using the selected fast STT provider with vocabulary biasing.
func Transcribe(ctx context.Context, req TranscribeRequest) (text string, providerUsed string, latencyMs int64, err error) {
	if len(req.Audio) == 0 {
		return "", "", 0, errors.New("empty audio payload")
	}
	providerUsed = EffectiveProvider(req.Provider)
	mime := strings.TrimSpace(req.MimeType)
	if mime == "" {
		ext := strings.ToLower(filepath.Ext(req.Filename))
		switch ext {
		case ".wav":
			mime = "audio/wav"
		case ".mp3":
			mime = "audio/mpeg"
		case ".ogg", ".opus":
			mime = "audio/ogg"
		case ".webm":
			mime = "audio/webm"
		default:
			mime = "audio/mp4"
		}
	}
	key := strings.TrimSpace(req.APIKey)
	if key == "" {
		key = ResolveAPIKey(providerUsed)
	}
	t0 := time.Now()
	switch providerUsed {
	case "deepgram-nova3":
		if key == "" {
			return "", providerUsed, 0, errors.New("Deepgram API key not configured (set DEEPGRAM_API_KEY or save key in iPhone settings)")
		}
		text, err = transcribeDeepgram(ctx, key, req.Audio, mime, req.Terms)
	case "openai-gpt4o-mini-transcribe":
		if key == "" {
			return "", providerUsed, 0, errors.New("OpenAI API key not configured (set OPENAI_API_KEY or save key in iPhone settings)")
		}
		text, err = transcribeOpenAI(ctx, key, "gpt-4o-mini-transcribe", req.Audio, req.Filename, req.Terms)
	case "openai-gpt4o-transcribe":
		if key == "" {
			return "", providerUsed, 0, errors.New("OpenAI API key not configured (set OPENAI_API_KEY or save key in iPhone settings)")
		}
		text, err = transcribeOpenAI(ctx, key, "gpt-4o-transcribe", req.Audio, req.Filename, req.Terms)
	case "gemini-2.5-flash", "gemini-2.5-flash-lite":
		if key == "" {
			return "", providerUsed, 0, errors.New("Gemini API key not configured (set GEMINI_API_KEY or save key in iPhone settings)")
		}
		text, err = transcribeGemini(ctx, key, providerUsed, req.Audio, mime, req.Terms, req.Corrections)
	case "apple-on-device":
		return "", providerUsed, 0, errors.New("apple-on-device runs on the iPhone client; send text or select a cloud STT provider")
	default:
		return "", providerUsed, 0, fmt.Errorf("unsupported STT provider %q", providerUsed)
	}
	latencyMs = time.Since(t0).Milliseconds()
	return strings.TrimSpace(text), providerUsed, latencyMs, err
}

func transcribeDeepgram(ctx context.Context, key string, audio []byte, mime string, terms []string) (string, error) {
	u, err := url.Parse(DeepgramBaseURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("model", "nova-3")
	q.Set("smart_format", "true")
	q.Set("punctuate", "true")
	q.Set("language", "en")
	// Deepgram Nova-3 natively accepts keyterm parameters for domain vocabulary biasing.
	limit := len(terms)
	if limit > 80 {
		limit = 80
	}
	for _, t := range terms[:limit] {
		if s := strings.TrimSpace(t); s != "" {
			q.Add("keyterm", s)
		}
	}
	u.RawQuery = q.Encode()

	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(audio))
	if err != nil {
		return "", err
	}
	hreq.Header.Set("Authorization", "Token "+key)
	hreq.Header.Set("Content-Type", mime)
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(hreq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("Deepgram HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rb)))
	}
	var out struct {
		Results struct {
			Channels []struct {
				Alternatives []struct {
					Transcript string `json:"transcript"`
				} `json:"alternatives"`
			} `json:"channels"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", fmt.Errorf("Deepgram decode: %w", err)
	}
	if len(out.Results.Channels) == 0 || len(out.Results.Channels[0].Alternatives) == 0 {
		return "", nil
	}
	return out.Results.Channels[0].Alternatives[0].Transcript, nil
}

func transcribeOpenAI(ctx context.Context, key, model string, audio []byte, filename string, terms []string) (string, error) {
	if strings.TrimSpace(filename) == "" {
		filename = "voice.m4a"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("language", "en")
	if len(terms) > 0 {
		limit := len(terms)
		if limit > 80 {
			limit = 80
		}
		_ = mw.WriteField("prompt", "Key vocabulary and spellings: "+strings.Join(terms[:limit], ", "))
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(audio); err != nil {
		return "", err
	}
	_ = mw.Close()

	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(OpenAIBaseURL, "/")+"/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	hreq.Header.Set("Authorization", "Bearer "+key)
	hreq.Header.Set("Content-Type", mw.FormDataContentType())
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(hreq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("OpenAI HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rb)))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", fmt.Errorf("OpenAI decode: %w", err)
	}
	return out.Text, nil
}

func transcribeGemini(ctx context.Context, key, model string, audio []byte, mime string, terms []string, corrections []Correction) (string, error) {
	var pb strings.Builder
	pb.WriteString("Transcribe this audio accurately verbatim. Output ONLY the transcript text with no commentary.")
	if len(terms) > 0 {
		limit := len(terms)
		if limit > 100 {
			limit = 100
		}
		pb.WriteString("\nPreferred vocabulary spellings: " + strings.Join(terms[:limit], ", ") + ".")
	}
	if len(corrections) > 0 {
		limit := len(corrections)
		if limit > 50 {
			limit = 50
		}
		pairs := make([]string, 0, limit)
		for _, c := range corrections[:limit] {
			pairs = append(pairs, c.Heard+" -> "+c.Intended)
		}
		pb.WriteString("\nLearned personal spelling corrections: " + strings.Join(pairs, "; ") + ".")
	}
	payload := map[string]any{
		"contents": []map[string]any{{
			"parts": []map[string]any{
				{"text": pb.String()},
				{"inline_data": map[string]any{
					"mime_type": mime,
					"data":      base64.StdEncoding.EncodeToString(audio),
				}},
			},
		}},
		"generationConfig": map[string]any{"temperature": 0.0},
	}
	raw, _ := json.Marshal(payload)
	endpoint := strings.TrimRight(GeminiBaseURL, "/") + "/" + url.PathEscape(model) + ":generateContent?key=" + url.QueryEscape(key)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	hreq.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(hreq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("Gemini HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rb)))
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", fmt.Errorf("Gemini decode: %w", err)
	}
	if len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return "", nil
	}
	return out.Candidates[0].Content.Parts[0].Text, nil
}
