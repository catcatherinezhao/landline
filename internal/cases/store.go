// Package cases implements Landline's generic, open-source Autonomous Cases kernel:
// a dedicated SQLite WAL store (life.db), idempotent effects state machine, runtime TTL locks,
// Shepherd lease/wake loop, 5-layer versioning & rollback, and deterministic replay runner.
package cases

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// SchemaVersion is stored in both PRAGMA user_version and the schema_version table.
const SchemaVersion = 2

// StampFormat formats UTC timestamps with fixed width so string comparison matches chronological order.
const StampFormat = "2006-01-02T15:04:05.000000000Z"

// Stamp formats t in UTC using StampFormat.
func Stamp(t time.Time) string { return t.UTC().Format(StampFormat) }

// Now returns the current UTC timestamp formatted with StampFormat.
func Now() string { return Stamp(time.Now()) }

// ParseTime parses an RFC3339, StampFormat, or YYYY-MM-DD timestamp.
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	for _, layout := range []string{StampFormat, time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q (use RFC3339 or YYYY-MM-DD)", s)
}

// HashString returns the lowercase hex SHA-256 of s.
func HashString(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// DefaultDir returns the default private Lifeline instance directory.
// LANDLINE_LIFELINE_DIR (or legacy LANDLINE_LIFE_DIR) overrides it for isolated tests and custom setups.
func DefaultDir() string {
	if d := strings.TrimSpace(os.Getenv("LANDLINE_LIFELINE_DIR")); d != "" {
		return ExpandDir(d)
	}
	if d := strings.TrimSpace(os.Getenv("LANDLINE_LIFE_DIR")); d != "" {
		return ExpandDir(d)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "lifeline")
}

// ExpandDir resolves a leading "~/" against the current user's home directory.
func ExpandDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return DefaultDir()
	}
	if dir == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	if strings.HasPrefix(dir, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, dir[2:])
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	return abs
}

// Store owns the dedicated life.db SQLite connection and serializes compound writes.
type Store struct {
	DB   *sql.DB
	Dir  string
	Path string
	mu   sync.Mutex
	now  func() time.Time
}

// SetClock overrides the clock for deterministic testing and replay.
func (s *Store) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn == nil {
		s.now = time.Now
	} else {
		s.now = fn
	}
}

func (s *Store) clockNow() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) nowStamp() string { return Stamp(s.clockNow()) }

const schemaSQL = `
CREATE TABLE IF NOT EXISTS schema_version (
	version INTEGER PRIMARY KEY,
	applied_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kv (
	k TEXT PRIMARY KEY,
	v TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cases (
	id TEXT PRIMARY KEY,
	mandate TEXT NOT NULL DEFAULT 'protect',
	goal_id TEXT NOT NULL DEFAULT '',
	parent_id TEXT NOT NULL DEFAULT '',
	blocked_by TEXT NOT NULL DEFAULT '',
	option_group_id TEXT NOT NULL DEFAULT '',
	dedupe_key TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	priority TEXT NOT NULL DEFAULT 'p2_normal',
	status TEXT NOT NULL DEFAULT 'queued',
	due_at TEXT NOT NULL DEFAULT '',
	defer_until TEXT NOT NULL DEFAULT '',
	wake_entity_key TEXT NOT NULL DEFAULT '',
	wake_event_type TEXT NOT NULL DEFAULT '',
	experiment_json TEXT NOT NULL DEFAULT '',
	checklist_json TEXT NOT NULL DEFAULT '[]',
	value_usd REAL NOT NULL DEFAULT 0,
	done_criteria TEXT NOT NULL DEFAULT '',
	playbook_ref TEXT NOT NULL DEFAULT '',
	owner_harness TEXT NOT NULL DEFAULT '',
	owner_thread_id TEXT NOT NULL DEFAULT '',
	lease_expires_at TEXT NOT NULL DEFAULT '',
	next_check_at TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_cases_dedupe_open
	ON cases(dedupe_key) WHERE dedupe_key != '' AND status NOT IN ('done', 'dropped');
CREATE INDEX IF NOT EXISTS idx_cases_status ON cases(status);
CREATE INDEX IF NOT EXISTS idx_cases_mandate ON cases(mandate);
CREATE INDEX IF NOT EXISTS idx_cases_goal ON cases(goal_id);
CREATE INDEX IF NOT EXISTS idx_cases_parent ON cases(parent_id);
CREATE INDEX IF NOT EXISTS idx_cases_option_group ON cases(option_group_id);
CREATE INDEX IF NOT EXISTS idx_cases_wake ON cases(wake_entity_key);

CREATE TABLE IF NOT EXISTS case_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	case_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	detail_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_case_events_case ON case_events(case_id, id);

CREATE TABLE IF NOT EXISTS effects (
	effect_key TEXT PRIMARY KEY,
	case_id TEXT NOT NULL,
	operation TEXT NOT NULL,
	account TEXT NOT NULL DEFAULT '',
	target TEXT NOT NULL DEFAULT '',
	payload_hash TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'prepared',
	provider_ref TEXT NOT NULL DEFAULT '',
	evidence TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_effects_case ON effects(case_id);
CREATE INDEX IF NOT EXISTS idx_effects_state ON effects(state);

CREATE TABLE IF NOT EXISTS expectations (
	id TEXT PRIMARY KEY,
	case_id TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'absence',
	title TEXT NOT NULL,
	entity_key TEXT NOT NULL DEFAULT '',
	match_expr TEXT NOT NULL DEFAULT '',
	expected_by TEXT NOT NULL DEFAULT '',
	tolerance_sec INTEGER NOT NULL DEFAULT 0,
	on_match TEXT NOT NULL DEFAULT 'open_case',
	mandate TEXT NOT NULL DEFAULT 'protect',
	spend_envelope_usd REAL NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'active',
	last_checked_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_expectations_status ON expectations(status, mode);
CREATE INDEX IF NOT EXISTS idx_expectations_entity ON expectations(entity_key);

CREATE TABLE IF NOT EXISTS facts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	topic TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'fact',
	fact_text TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT '',
	observed_at TEXT NOT NULL,
	effective_at TEXT NOT NULL DEFAULT '',
	authority TEXT NOT NULL DEFAULT 'observed',
	trust_level TEXT NOT NULL DEFAULT 'medium',
	superseded_by TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_facts_topic ON facts(topic);
CREATE INDEX IF NOT EXISTS idx_facts_kind ON facts(kind);

CREATE VIRTUAL TABLE IF NOT EXISTS facts_fts USING fts5(
	topic, kind, fact_text, source,
	content='facts',
	content_rowid='id'
);

CREATE TRIGGER IF NOT EXISTS facts_ai AFTER INSERT ON facts BEGIN
	INSERT INTO facts_fts(rowid, topic, kind, fact_text, source)
	VALUES (new.id, new.topic, new.kind, new.fact_text, new.source);
END;

CREATE TRIGGER IF NOT EXISTS facts_ad AFTER DELETE ON facts BEGIN
	INSERT INTO facts_fts(facts_fts, rowid, topic, kind, fact_text, source)
	VALUES ('delete', old.id, old.topic, old.kind, old.fact_text, old.source);
END;

CREATE TRIGGER IF NOT EXISTS facts_au AFTER UPDATE ON facts BEGIN
	INSERT INTO facts_fts(facts_fts, rowid, topic, kind, fact_text, source)
	VALUES ('delete', old.id, old.topic, old.kind, old.fact_text, old.source);
	INSERT INTO facts_fts(rowid, topic, kind, fact_text, source)
	VALUES (new.id, new.topic, new.kind, new.fact_text, new.source);
END;

CREATE TABLE IF NOT EXISTS runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	case_id TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'actor',
	harness TEXT NOT NULL DEFAULT '',
	model_tier TEXT NOT NULL DEFAULT '',
	thread_id TEXT NOT NULL DEFAULT '',
	exit_status TEXT NOT NULL DEFAULT '',
	input_tokens INTEGER NOT NULL DEFAULT 0,
	api_usd REAL NOT NULL DEFAULT 0,
	est_sub_usd REAL NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_runs_case ON runs(case_id);
CREATE INDEX IF NOT EXISTS idx_runs_created ON runs(created_at);

CREATE TABLE IF NOT EXISTS notifications (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	short_id TEXT NOT NULL,
	case_id TEXT NOT NULL DEFAULT '',
	story_hash TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'normal',
	title TEXT NOT NULL,
	body TEXT NOT NULL DEFAULT '',
	deep_link TEXT NOT NULL DEFAULT '',
	delivered_channel TEXT NOT NULL DEFAULT '',
	read_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_notifications_story ON notifications(story_hash);
CREATE INDEX IF NOT EXISTS idx_notifications_created ON notifications(created_at);

CREATE TABLE IF NOT EXISTS improvements (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	target_scope TEXT NOT NULL DEFAULT 'private',
	title TEXT NOT NULL,
	git_commit TEXT NOT NULL DEFAULT '',
	metric_query TEXT NOT NULL DEFAULT '',
	baseline_val REAL NOT NULL DEFAULT 0,
	check_at TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active',
	revert_cmd TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_improvements_scope ON improvements(target_scope, status);

CREATE TABLE IF NOT EXISTS locks (
	resource_key TEXT PRIMARY KEY,
	case_id TEXT NOT NULL,
	owner_thread_id TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS jobs (
	job_name TEXT PRIMARY KEY,
	interval_sec INTEGER NOT NULL DEFAULT 0,
	next_run_at TEXT NOT NULL DEFAULT '',
	lock_pid INTEGER NOT NULL DEFAULT 0,
	last_status TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT ''
);
`

// Open opens or initializes life.db inside dir (mode 0700).
func Open(dir string) (*Store, error) {
	dir = ExpandDir(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create cases dir %s: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	path := filepath.Join(dir, "life.db")
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open life.db: %w", err)
	}
	db.SetMaxOpenConns(1)

	var version int
	_ = db.QueryRow("PRAGMA user_version").Scan(&version)
	if version > SchemaVersion {
		db.Close()
		return nil, fmt.Errorf("life.db schema version %d is newer than supported version %d; update landline", version, SchemaVersion)
	}
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil || check != "ok" {
		db.Close()
		return nil, fmt.Errorf("life.db integrity check failed (%s, %v); restore from backup with landline cases rollback db", check, err)
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate life.db schema: %w", err)
	}
	// Forward-compatible column migrations for existing DBs.
	for _, alter := range []string{
		"ALTER TABLE improvements ADD COLUMN target_scope TEXT NOT NULL DEFAULT 'private'",
		"ALTER TABLE cases ADD COLUMN checklist_json TEXT NOT NULL DEFAULT '[]'",
	} {
		if _, err := db.Exec(alter); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("alter life.db: %w", err)
		}
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO schema_version(version, applied_at) VALUES(?, ?)", SchemaVersion, Now()); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version=%d", SchemaVersion)); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return &Store{DB: db, Dir: dir, Path: path, now: time.Now}, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	if s == nil || s.DB == nil {
		return nil
	}
	return s.DB.Close()
}

// GetKV reads a value from the kv table.
func (s *Store) GetKV(k string) string {
	var v string
	_ = s.DB.QueryRow("SELECT v FROM kv WHERE k=?", k).Scan(&v)
	return v
}

// SetKV writes a key/value pair into kv.
func (s *Store) SetKV(k, v string) error {
	_, err := s.DB.Exec("INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v", k, v)
	return err
}

// GetKVJSON unmarshals a JSON value from kv.
func (s *Store) GetKVJSON(k string, out any) bool {
	v := s.GetKV(k)
	return v != "" && json.Unmarshal([]byte(v), out) == nil
}

// SetKVJSON marshals v and stores it in kv.
func (s *Store) SetKVJSON(k string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.SetKV(k, string(b))
}

func (s *Store) nextSeq(counterKey, prefix string) (string, error) {
	var cur int64
	var raw string
	if err := s.DB.QueryRow("SELECT v FROM kv WHERE k=?", counterKey).Scan(&raw); err == nil {
		fmt.Sscan(raw, &cur)
	}
	cur++
	if err := s.SetKV(counterKey, fmt.Sprintf("%d", cur)); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%d", prefix, cur), nil
}
