package cases

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// CollectorConfig describes one scheduled external collector/job in config.yaml.
type CollectorConfig struct {
	Name        string `json:"name"`
	Cmd         string `json:"cmd"`
	IntervalSec int    `json:"interval_sec"`
	Ingest      bool   `json:"ingest"`
	Enabled     bool   `json:"enabled"`
	TimeoutSec  int    `json:"timeout_sec"`
}

// Config is the generic runtime configuration parsed from <dir>/config.yaml.
type Config struct {
	BackupDir          string            `json:"backup_dir"`
	BackupIntervalSec  int               `json:"backup_interval_sec"`
	BackupRetainDaily  int               `json:"backup_retain_daily"`
	BackupRetainWeekly int               `json:"backup_retain_weekly"`
	BackfillCmd        string            `json:"backfill_cmd"`
	MasterThreadID     string            `json:"master_thread_id"`
	MaxActors          int               `json:"max_actors"`
	MaxPerChrome       int               `json:"max_per_chrome_profile"`
	LeaseMinutes       int               `json:"lease_minutes"`
	DailyAPICapUSD     float64           `json:"daily_api_cap_usd"`
	DispatchCmd        string            `json:"dispatch_cmd"`
	NudgeCmd           string            `json:"nudge_cmd"`
	VerifyCmd          string            `json:"verify_cmd"`
	DiagnoseCmd        string            `json:"diagnose_cmd"`
	NotifyCmd          string            `json:"notify_cmd"`
	AutoDispatch       bool              `json:"auto_dispatch"`
	DefaultHarness     string            `json:"default_harness"`
	NtfyTopic          string            `json:"ntfy_topic"`
	MaxNonP0PerDay     int               `json:"max_non_p0_per_day"`
	AskFirst           []string          `json:"ask_first"`
	Collectors         []CollectorConfig `json:"collectors"`
}

// DefaultConfig returns sensible generic defaults when config.yaml is absent or partial.
func DefaultConfig() Config {
	return Config{
		BackupIntervalSec:  86400,
		BackupRetainDaily:  14,
		BackupRetainWeekly: 8,
		MaxActors:          DefaultMaxRunningActors,
		MaxPerChrome:       1,
		LeaseMinutes:       15,
		DailyAPICapUSD:     5.0,
		DefaultHarness:     "codex",
		MaxNonP0PerDay:     3,
		AskFirst:           []string{},
		Collectors:         []CollectorConfig{},
	}
}

// LoadConfig reads <dir>/config.yaml using a lightweight indentation-aware YAML parser
// (zero third-party dependencies). Supports both map and list forms for `collectors:`.
// Missing files return DefaultConfig cleanly.
func LoadConfig(dir string) Config {
	cfg := DefaultConfig()
	baseDir := ExpandDir(dir)
	path := filepath.Join(baseDir, "config.yaml")
	f, err := os.Open(path)
	if err != nil {
		return cfg
	}
	defer f.Close()

	collectorsMap := map[string]*CollectorConfig{}
	var collectorsList []*CollectorConfig
	var curListCollector *CollectorConfig
	var section string
	var subSection string
	var inAskFirst bool

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		raw := sc.Text()
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := countIndent(raw)
		if indent == 0 {
			inAskFirst = false
			subSection = ""
			curListCollector = nil
			k, v, ok := splitKV(trimmed)
			if !ok {
				continue
			}
			section = k
			if k == "ask_first" && v == "" {
				inAskFirst = true
				continue
			}
			applyFlatConfig(&cfg, baseDir, "", k, v)
			continue
		}

		// List items (either ask_first entries or list-style collectors: - name: ...).
		if strings.HasPrefix(trimmed, "- ") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			if section == "collectors" {
				c := &CollectorConfig{
					IntervalSec: 3600,
					Ingest:      true,
					Enabled:     true,
					TimeoutSec:  300,
				}
				if k, v, ok := splitKV(rest); ok {
					applyCollectorField(c, k, v)
				}
				collectorsList = append(collectorsList, c)
				curListCollector = c
				subSection = ""
				continue
			}
			item := stripYAMLQuotes(rest)
			if inAskFirst && item != "" {
				cfg.AskFirst = append(cfg.AskFirst, item)
			}
			continue
		}

		k, v, ok := splitKV(trimmed)
		if !ok {
			continue
		}

		if section == "collectors" && curListCollector != nil && indent >= 4 {
			applyCollectorField(curListCollector, k, v)
			continue
		}

		if indent == 2 {
			curListCollector = nil
			inAskFirst = (section == "autonomy" && k == "ask_first")
			if section == "collectors" && v == "" {
				subSection = k
				if _, exists := collectorsMap[k]; !exists {
					collectorsMap[k] = &CollectorConfig{
						Name:        k,
						IntervalSec: 3600,
						Ingest:      true,
						Enabled:     true,
						TimeoutSec:  300,
					}
				}
				continue
			}
			if v == "" {
				subSection = k
				continue
			}
			subSection = ""
			applyFlatConfig(&cfg, baseDir, section, k, v)
			continue
		}

		if section == "collectors" && subSection != "" {
			if c := collectorsMap[subSection]; c != nil {
				applyCollectorField(c, k, v)
			}
		}
	}

	seen := map[string]bool{}
	for _, c := range collectorsList {
		if c.Name != "" && strings.TrimSpace(c.Cmd) != "" {
			cfg.Collectors = append(cfg.Collectors, *c)
			seen[c.Name] = true
		}
	}
	names := make([]string, 0, len(collectorsMap))
	for name, c := range collectorsMap {
		if !seen[name] && strings.TrimSpace(c.Cmd) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		cfg.Collectors = append(cfg.Collectors, *collectorsMap[name])
	}
	return cfg
}

func applyCollectorField(c *CollectorConfig, k, v string) {
	switch k {
	case "name":
		c.Name = stripYAMLQuotes(v)
	case "cmd":
		c.Cmd = stripYAMLQuotes(v)
	case "interval_sec":
		if n, err := strconv.Atoi(stripYAMLQuotes(v)); err == nil && n > 0 {
			c.IntervalSec = n
		}
	case "ingest":
		c.Ingest = parseYAMLBool(v, true)
	case "enabled":
		c.Enabled = parseYAMLBool(v, true)
	case "timeout_sec":
		if n, err := strconv.Atoi(stripYAMLQuotes(v)); err == nil && n > 0 {
			c.TimeoutSec = n
		}
	}
}

func resolveConfigPath(baseDir, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || filepath.IsAbs(raw) {
		return ExpandDir(raw)
	}
	return filepath.Clean(filepath.Join(baseDir, raw))
}

func applyFlatConfig(cfg *Config, baseDir, section, k, rawVal string) {
	v := stripYAMLQuotes(rawVal)
	switch section {
	case "", "instance":
		switch k {
		case "backup_dir":
			if v != "" {
				cfg.BackupDir = resolveConfigPath(baseDir, v)
			}
		case "backup_interval_sec":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.BackupIntervalSec = n
			}
		case "backup_keep_daily", "backup_retain_daily":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.BackupRetainDaily = n
			}
		case "backup_keep_weekly", "backup_retain_weekly":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.BackupRetainWeekly = n
			}
		case "backfill_cmd":
			cfg.BackfillCmd = v
		case "master_thread_id":
			cfg.MasterThreadID = v
		case "dispatch_cmd":
			cfg.DispatchCmd = v
		case "nudge_cmd":
			cfg.NudgeCmd = v
		case "verify_cmd":
			cfg.VerifyCmd = v
		case "diagnose_cmd":
			cfg.DiagnoseCmd = v
		case "notify_cmd":
			cfg.NotifyCmd = v
		case "auto_dispatch":
			cfg.AutoDispatch = parseYAMLBool(v, false)
		case "default_harness":
			if v != "" {
				cfg.DefaultHarness = v
			}
		}
	case "master_thread":
		switch k {
		case "id", "thread_id", "master_thread_id":
			if v != "" {
				cfg.MasterThreadID = v
			}
		}
	case "hooks":
		switch k {
		case "dispatch_cmd":
			cfg.DispatchCmd = v
		case "nudge_cmd":
			cfg.NudgeCmd = v
		case "verify_cmd":
			cfg.VerifyCmd = v
		case "diagnose_cmd":
			cfg.DiagnoseCmd = v
		case "notify_cmd":
			cfg.NotifyCmd = v
		case "auto_dispatch":
			cfg.AutoDispatch = parseYAMLBool(v, false)
		case "default_harness":
			if v != "" {
				cfg.DefaultHarness = v
			}
		}
	case "caps", "concurrency":
		switch k {
		case "max_actors", "max_running_actors":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.MaxActors = n
			}
		case "max_per_chrome_profile":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.MaxPerChrome = n
			}
		case "lease_minutes":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.LeaseMinutes = n
			}
		case "daily_api_usd_cap", "daily_api_cap_usd":
			if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
				cfg.DailyAPICapUSD = f
			}
		}
	case "pacing":
		if k == "daily_api_cap_usd" || k == "daily_api_usd_cap" {
			if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
				cfg.DailyAPICapUSD = f
			}
		}
	case "attention_budget":
		switch k {
		case "ntfy_topic":
			cfg.NtfyTopic = v
		case "max_non_p0_per_day":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				cfg.MaxNonP0PerDay = n
			}
		}
	case "backup":
		switch k {
		case "dir":
			if v != "" {
				cfg.BackupDir = resolveConfigPath(baseDir, v)
			}
		case "interval_sec":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.BackupIntervalSec = n
			}
		case "retain_daily", "keep_daily":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.BackupRetainDaily = n
			}
		case "retain_weekly", "keep_weekly":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.BackupRetainWeekly = n
			}
		}
	}
}

func countIndent(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func splitKV(line string) (string, string, bool) {
	idx := strings.IndexByte(line, ':')
	if idx <= 0 {
		return "", "", false
	}
	k := strings.TrimSpace(line[:idx])
	v := strings.TrimSpace(line[idx+1:])
	if len(v) > 0 && v[0] != '"' && v[0] != '\'' {
		if cidx := strings.Index(v, " #"); cidx >= 0 {
			v = strings.TrimSpace(v[:cidx])
		}
	}
	return k, v, true
}

func stripYAMLQuotes(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		return v[1 : len(v)-1]
	}
	return v
}

func parseYAMLBool(v string, def bool) bool {
	switch strings.ToLower(stripYAMLQuotes(v)) {
	case "true", "yes", "1", "on":
		return true
	case "false", "no", "0", "off":
		return false
	default:
		return def
	}
}
