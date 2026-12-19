// Package calls reads the Mac's call history and voicemail stores (read-only). iPhone calls arrive here
// through iCloud sync, so an event can be minutes late. Landline does not place calls.
package calls

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/delty/landline/internal/osx"
	"github.com/delty/landline/internal/store"
)

func home() string { h, _ := os.UserHomeDir(); return h }

// override returns a test path. It is honored only in a test instance (LANDLINE_HOME set).
func override(name string) string {
	if os.Getenv("LANDLINE_HOME") == "" {
		return ""
	}
	return os.Getenv(name)
}

func DBPath() string {
	if p := override("LANDLINE_CALLS_DB"); p != "" {
		return p
	}
	return filepath.Join(home(), "Library", "Application Support", "CallHistoryDB", "CallHistory.storedata")
}

// VoicemailPath is the store the Phone app uses for voicemail and video messages (macOS 26).
func VoicemailPath() string {
	if p := override("LANDLINE_VOICEMAIL_DB"); p != "" {
		return p
	}
	return filepath.Join(home(), "Library", "Group Containers", "group.com.apple.FaceTime", "com.apple.facetimemessagestored", "Data Store", "FaceTimeMessageStore-local.sqlitedb")
}

const epoch = 978307200

const cols = `Z_PK, COALESCE(ZUNIQUE_ID,''), COALESCE(CAST(ZADDRESS AS TEXT),''), COALESCE(ZNAME,''), COALESCE(ZDATE,0), COALESCE(ZDURATION,0), COALESCE(ZORIGINATED,0),
 COALESCE(ZANSWERED,0), COALESCE(ZCALLTYPE,1), COALESCE(ZSERVICE_PROVIDER,''), COALESCE(ZHASMESSAGE,0), COALESCE(ZJUNKCONFIDENCE,0), COALESCE(ZLOCATION,'')`

// The columns Landline reads. A macOS update that renames one must give a clear error, not empty data.
var (
	callColumns      = []string{"Z_PK", "ZUNIQUE_ID", "ZADDRESS", "ZNAME", "ZDATE", "ZDURATION", "ZORIGINATED", "ZANSWERED", "ZCALLTYPE", "ZSERVICE_PROVIDER", "ZHASMESSAGE", "ZJUNKCONFIDENCE", "ZLOCATION"}
	voicemailColumns = []string{"Z_PK", "ZFROM", "ZDATECREATED", "ZDATEDELETED", "ZDURATION", "ZTRANSCRIPT", "ZPROVIDER", "ZRECORDUUID"}
)

// SchemaError names the table or column that Landline reads and the database does not have.
type SchemaError struct{ Store, Table, Column string }

func (e *SchemaError) Error() string {
	what := "table " + e.Table
	if e.Column != "" {
		what = "column " + e.Table + "." + e.Column
	}
	return fmt.Sprintf("the %s database has no %s: macOS changed its schema. Fix: update Landline", e.Store, what)
}

func checkSchema(db *sql.DB, storeName, table string, want []string) error {
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		have[strings.ToUpper(n)] = true
	}
	rows.Close()
	if len(have) == 0 {
		return &SchemaError{storeName, table, ""}
	}
	for _, c := range want {
		if !have[c] {
			return &SchemaError{storeName, table, c}
		}
	}
	return nil
}

// open opens the call history and validates its schema.
func open() (*sql.DB, error) {
	db, err := osx.OpenRO(DBPath())
	if err != nil {
		return nil, err
	}
	if err := checkSchema(db, "call history", "ZCALLRECORD", callColumns); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// openVoicemail opens the voicemail store and validates its schema. A Mac without the store gives an os.IsNotExist error.
func openVoicemail() (*sql.DB, error) {
	db, err := osx.OpenRO(VoicemailPath())
	if err != nil {
		return nil, err
	}
	if err := checkSchema(db, "voicemail", "ZSTOREDMESSAGE", voicemailColumns); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func scan(rows *sql.Rows) (out []store.Event, last int64) {
	defer rows.Close()
	for rows.Next() {
		var pk int64
		var uid, addr, name, provider, location string
		var date, dur float64
		var originated, answered, ctype, hasMsg, junk int
		rows.Scan(&pk, &uid, &addr, &name, &date, &dur, &originated, &answered, &ctype, &provider, &hasMsg, &junk, &location)
		last = pk
		e := store.Event{Source: "calls", Idem: firstNonEmpty(uid, fmt.Sprint(pk)), Actor: osx.Phone(addr), ActorName: name,
			At: time.Unix(epoch+int64(date), 0).UTC().Format(time.RFC3339), Meta: map[string]string{"duration_s": fmt.Sprint(int(dur))}}
		e.ID = e.Idem
		switch {
		case strings.Contains(provider, "FaceTime") && ctype == 8:
			e.Meta["service"] = "facetime_video"
		case strings.Contains(provider, "FaceTime"):
			e.Meta["service"] = "facetime_audio"
		default:
			e.Meta["service"] = "phone"
		}
		if location != "" {
			e.Meta["location"] = location
		}
		who := firstNonEmpty(name, firstNonEmpty(e.Actor, "an unknown number"))
		switch {
		case originated == 1:
			e.Kind, e.Bucket, e.Text = "call_out", "echo", fmt.Sprintf("You called %s (%d s)", who, int(dur))
		case answered == 1:
			e.Kind, e.Bucket, e.Text = "call", "echo", fmt.Sprintf("Call from %s, answered (%d s)", who, int(dur))
		case hasMsg == 1:
			e.Kind, e.Text = "voicemail", fmt.Sprintf("Missed call from %s with a voicemail", who)
		default:
			e.Kind, e.Text = "missed_call", fmt.Sprintf("Missed call from %s", who)
		}
		if junk > 0 && originated == 0 && answered == 0 { // an answered call stays "echo", junk or not
			e.Meta["junk"] = "1"
			e.Bucket = "strangers"
		}
		out = append(out, e)
	}
	return
}

// Check does a real read. It is how setup verifies access to the call history.
func Check() (count int, err error) {
	db, err := open()
	if err != nil {
		return 0, err
	}
	defer db.Close()
	err = db.QueryRow("SELECT COUNT(*) FROM ZCALLRECORD").Scan(&count)
	return
}

// Recent lists calls, newest first. direction is "", "in", "out", "missed", or "voicemail".
func Recent(since time.Time, direction string, limit int) ([]store.Event, error) {
	if direction == "voicemail" {
		return recentVoicemails(since, limit)
	}
	db, err := open()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	where, args := "WHERE 1=1", []any{}
	if !since.IsZero() {
		where += " AND ZDATE>=?"
		args = append(args, since.Unix()-epoch)
	}
	switch direction {
	case "in":
		where += " AND ZORIGINATED=0"
	case "out":
		where += " AND ZORIGINATED=1"
	case "missed":
		where += " AND ZORIGINATED=0 AND ZANSWERED=0"
	}
	rows, err := db.Query("SELECT "+cols+" FROM ZCALLRECORD "+where+" ORDER BY ZDATE DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	out, _ := scan(rows)
	if out == nil {
		out = []store.Event{}
	}
	if direction == "out" {
		return out, nil
	}
	// Voicemails from the voicemail store are merged in by time. A Mac without that store, or with a store this
	// version cannot read, still lists its calls; Voicemails and CheckVoicemail report the store's own error.
	if vms, err := Voicemails(since, limit); err == nil && len(vms) > 0 {
		out = append(out, vms...)
		sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
		if len(out) > limit {
			out = out[:limit]
		}
	}
	return out, nil
}

func recentVoicemails(since time.Time, limit int) ([]store.Event, error) {
	vms, vmErr := Voicemails(since, limit)
	out := []store.Event{}
	if vmErr == nil {
		out = append(out, vms...)
	}
	// Also include CallHistory rows flagged ZHASMESSAGE=1 (deduplicated against FaceTimeMessageStore rows
	// from the same caller within 2 minutes).
	if db, err := open(); err == nil {
		defer db.Close()
		where, args := "WHERE ZHASMESSAGE=1", []any{}
		if !since.IsZero() {
			where += " AND ZDATE>=?"
			args = append(args, since.Unix()-epoch)
		}
		if rows, err := db.Query("SELECT "+cols+" FROM ZCALLRECORD "+where+" ORDER BY ZDATE DESC LIMIT ?", append(args, limit)...); err == nil {
			chEvs, _ := scan(rows)
			for _, ce := range chEvs {
				if !hasMatchingVoicemail(out, ce) {
					out = append(out, ce)
				}
			}
		}
	} else if vmErr != nil {
		return nil, vmErr
	}
	if vmErr != nil && len(out) == 0 {
		return nil, vmErr
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func hasMatchingVoicemail(existing []store.Event, cand store.Event) bool {
	ct, err := time.Parse(time.RFC3339, cand.At)
	if err != nil {
		return false
	}
	for _, ev := range existing {
		if ev.Actor != cand.Actor {
			continue
		}
		et, err := time.Parse(time.RFC3339, ev.At)
		if err != nil {
			continue
		}
		diff := et.Sub(ct)
		if diff < 0 {
			diff = -diff
		}
		if diff <= 2*time.Minute {
			return true
		}
	}
	return false
}

type vm struct {
	pk int64
	at time.Time
	e  store.Event
}

type vmColumnFlags struct {
	hasTranscriptData bool
	hasSummaryData    bool
	hasFileType       bool
	hasTranscriptType bool
	hasMessageType    bool
	hasIsRead         bool
}

func inspectVMColumns(db *sql.DB) vmColumnFlags {
	var f vmColumnFlags
	rows, err := db.Query("SELECT name FROM pragma_table_info('ZSTOREDMESSAGE')")
	if err != nil {
		return f
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		rows.Scan(&name)
		switch strings.ToUpper(name) {
		case "ZTRANSCRIPTDATA":
			f.hasTranscriptData = true
		case "ZSUMMARYDATA":
			f.hasSummaryData = true
		case "ZFILETYPE":
			f.hasFileType = true
		case "ZTRANSCRIPTTYPE":
			f.hasTranscriptType = true
		case "ZMESSAGETYPE":
			f.hasMessageType = true
		case "ZISREAD":
			f.hasIsRead = true
		}
	}
	return f
}

func buildVMSelectCols(f vmColumnFlags) string {
	expr := func(has bool, col, fallback string) string {
		if has {
			return col
		}
		return fallback
	}
	return strings.Join([]string{
		"Z_PK",
		"COALESCE(CAST(ZFROM AS TEXT),'')",
		"COALESCE(ZDATECREATED,0)",
		"COALESCE(ZDURATION,0)",
		"ZTRANSCRIPT",
		expr(f.hasTranscriptData, "ZTRANSCRIPTDATA", "NULL"),
		expr(f.hasSummaryData, "ZSUMMARYDATA", "NULL"),
		"COALESCE(ZPROVIDER,'')",
		"ZRECORDUUID",
		expr(f.hasFileType, "COALESCE(ZFILETYPE,'')", "''"),
		expr(f.hasTranscriptType, "COALESCE(ZTRANSCRIPTTYPE,'')", "''"),
		expr(f.hasMessageType, "COALESCE(ZMESSAGETYPE,0)", "0"),
		expr(f.hasIsRead, "COALESCE(ZISREAD,-1)", "-1"),
	}, ", ")
}

func scanVoicemail(rows *sql.Rows, storePath string) []vm {
	defer rows.Close()
	storeDir := filepath.Dir(storePath)
	assetCache := loadAssetFileCache(storeDir)
	out := []vm{}
	for rows.Next() {
		var pk int64
		var sender, provider, fileType, transcriptType string
		var date, dur float64
		var transcript, transcriptData, summaryData, uuidRaw []byte
		var msgType, isRead int
		rows.Scan(&pk, &sender, &date, &dur, &transcript, &transcriptData, &summaryData, &provider, &uuidRaw, &fileType, &transcriptType, &msgType, &isRead)

		uuid := formatUUID16(uuidRaw)
		uuidHex := ""
		if len(uuidRaw) > 0 {
			uuidHex = strings.ToUpper(fmt.Sprintf("%x", uuidRaw))
		}
		idemKey := firstNonEmpty(uuidHex, fmt.Sprint(pk))
		atTime := time.Unix(epoch+int64(date), 0).UTC()

		trFile, audioFile := findVoicemailFiles(storeDir, uuid, fileType, transcriptType, assetCache)

		// Extract transcript from ZTRANSCRIPT, ZTRANSCRIPTDATA, or external Assets/*.transcript / *.plist.
		text := decodeTranscriptBytes(resolveCoreDataBlob(transcript, storePath))
		if text == "" && len(transcriptData) > 0 {
			text = decodeTranscriptBytes(resolveCoreDataBlob(transcriptData, storePath))
		}
		if text == "" && trFile != "" {
			if raw, err := os.ReadFile(trFile); err == nil {
				text = decodeTranscriptBytes(raw)
			}
		}

		// Extract optional Apple Intelligence voicemail summary.
		summary := ""
		if len(summaryData) > 0 {
			summary = decodeTranscriptBytes(resolveCoreDataBlob(summaryData, storePath))
		}

		meta := map[string]string{
			"duration_s": fmt.Sprint(int(dur)),
			"provider":   provider,
		}
		if uuid != "" {
			meta["record_uuid"] = uuid
		}
		if text != "" {
			meta["transcript"] = "1"
			meta["transcript_source"] = "apple"
		}
		if summary != "" {
			meta["summary"] = summary
		}
		if audioFile != "" {
			meta["audio_path"] = audioFile
		}
		if isRead == 0 {
			meta["is_read"] = "0"
		} else if isRead == 1 {
			meta["is_read"] = "1"
		}
		if msgType == 2 || strings.EqualFold(filepath.Ext(audioFile), ".mov") || strings.Contains(strings.ToLower(fileType), "movie") {
			meta["media_type"] = "video"
		} else {
			meta["media_type"] = "audio"
		}

		body := firstNonEmpty(text, firstNonEmpty(summary, "New voicemail (no transcript yet)"))
		e := store.Event{
			ID:     "vm-" + idemKey,
			Idem:   "vm-" + idemKey,
			Source: "calls",
			Kind:   "voicemail",
			Actor:  osx.Phone(handleIn(sender)),
			At:     atTime.Format(time.RFC3339),
			Meta:   meta,
			Text:   body,
		}
		out = append(out, vm{pk: pk, at: atTime, e: e})
	}
	return out
}

// Voicemails lists the voicemails in the voicemail store, newest first. A Mac without the store gives an empty list.
func Voicemails(since time.Time, limit int) ([]store.Event, error) {
	out := []store.Event{}
	vmPath := VoicemailPath()
	db, err := openVoicemail()
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer db.Close()
	sel := buildVMSelectCols(inspectVMColumns(db))
	where, args := "WHERE ZDATEDELETED IS NULL", []any{}
	if !since.IsZero() {
		where += " AND ZDATECREATED>=?"
		args = append(args, since.Unix()-epoch)
	}
	rows, err := db.Query("SELECT "+sel+" FROM ZSTOREDMESSAGE "+where+" ORDER BY ZDATECREATED DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	for _, v := range scanVoicemail(rows, vmPath) {
		out = append(out, v.e)
	}
	return out, nil
}

// CheckVoicemail does a real read of the voicemail store. present is false on a Mac that has no store.
func CheckVoicemail() (count int, present bool, err error) {
	db, err := openVoicemail()
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, true, err
	}
	defer db.Close()
	err = db.QueryRow("SELECT COUNT(*) FROM ZSTOREDMESSAGE WHERE ZDATEDELETED IS NULL").Scan(&count)
	return count, true, err
}

// InspectVoicemail checks both ZSTOREDMESSAGE count and CloudKit sync health (ANSCKEVENT)
// so Landline can explain why voicemails are missing (for example, iCloud Phone & FaceTime sync off).
func InspectVoicemail() (VoicemailSyncInfo, error) {
	db, err := openVoicemail()
	if os.IsNotExist(err) {
		return VoicemailSyncInfo{
			Present:   false,
			SyncState: "unavailable",
			Fix:       "macOS Phone voicemail store is not present on this Mac (requires macOS 26+ with Phone / FaceTime).",
		}, nil
	}
	if err != nil {
		return VoicemailSyncInfo{Present: true, SyncState: "sync_error"}, err
	}
	defer db.Close()

	info := VoicemailSyncInfo{Present: true, SyncState: "ok"}
	if err := db.QueryRow("SELECT COUNT(*) FROM ZSTOREDMESSAGE WHERE ZDATEDELETED IS NULL").Scan(&info.Count); err != nil {
		return info, err
	}

	// Inspect ANSCKEVENT (NSPersistentCloudKitContainer sync log) if present.
	var hasCK int
	_ = db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='ANSCKEVENT'").Scan(&hasCK)
	if hasCK == 0 {
		return info, nil
	}
	var succeeded, errCode int
	var errDomain sql.NullString
	var endedAt sql.NullFloat64
	if err := db.QueryRow("SELECT COALESCE(ZSUCCEEDED,0), COALESCE(ZERRORCODE,0), ZERRORDOMAIN, ZENDEDAT FROM ANSCKEVENT ORDER BY Z_PK DESC LIMIT 1").
		Scan(&succeeded, &errCode, &errDomain, &endedAt); err != nil {
		return info, nil
	}
	if endedAt.Valid && endedAt.Float64 > 0 {
		info.LastSyncAt = time.Unix(epoch+int64(endedAt.Float64), 0).UTC().Format(time.RFC3339)
	}
	if succeeded == 0 && errCode != 0 {
		info.ErrorCode = errCode
		info.ErrorDomain = errDomain.String
		_ = db.QueryRow("SELECT COUNT(*) FROM ANSCKEVENT WHERE ZSUCCEEDED=0 AND ZERRORCODE=?", errCode).Scan(&info.FailureCount)
		if info.ErrorDomain == "NSCocoaErrorDomain" && (errCode == 134400 || errCode == 134405) {
			info.SyncState = "icloud_disabled"
			info.Fix = fmt.Sprintf("iCloud sync for Phone & FaceTime is off on this Mac (CloudKit error %d). Enable Phone & FaceTime in System Settings -> Apple Account -> iCloud (and on iPhone: Settings -> Apple Account -> iCloud -> Phone & FaceTime).", errCode)
		} else {
			info.SyncState = "sync_error"
			info.Fix = fmt.Sprintf("macOS voicemail CloudKit sync is failing (%s %d). Check Apple Account / iCloud status in System Settings.", info.ErrorDomain, errCode)
		}
	}
	return info, nil
}

const (
	maxPendingTranscripts = 100
	pendingTranscriptTTL  = time.Hour
	backfillMinBatch      = 10
	backfillAgeWindow     = 24 * time.Hour
)

type Source struct {
	S               *store.Store
	Publish         func(*store.Event) (bool, error)
	History         func(*store.Event) (bool, error) // optional: saves historical backfill voicemails without waking agents
	TranscribeAudio func(audioPath string) string    // optional: STT fallback when Apple has no transcript and audio_path exists
	pendingVM       map[int64]time.Time              // voicemail Z_PKs published without transcript yet, to re-check on subsequent ticks
}

func (s *Source) healthDetail(vmErr string) string {
	detail := "watching the call history"
	if vmErr != "" {
		if strings.HasPrefix(vmErr, "voicemail") {
			detail += "; " + vmErr
		} else {
			detail += "; voicemail is not read: " + vmErr
		}
	}
	return detail
}

func (s *Source) Run(stop <-chan struct{}) {
	p, v := DBPath(), VoicemailPath()
	tick := osx.Watch([]string{p, p + "-wal", v, v + "-wal"}, 15*time.Second, stop)
	lastErr, lastVM := "", ""
	wroteOK := false
	for {
		err := s.sync()
		if err == nil {
			vmErr := ""
			if verr := s.syncVoicemail(); verr != nil {
				vmErr = verr.Error()
			} else if info, ierr := InspectVoicemail(); ierr == nil && info.Present && info.SyncState != "ok" && info.Fix != "" {
				vmErr = "voicemail sync: " + info.Fix
			}
			if vmErr != lastVM { // the call history still works; report voicemail status changes once
				lastVM = vmErr
				if vmErr != "" {
					s.S.Log("warn", "calls", "voicemail store issue", map[string]any{"detail": vmErr})
				}
				s.S.SetJSON("calls.health", map[string]string{"state": "ok", "detail": s.healthDetail(vmErr), "at": store.Now()})
				wroteOK = true
			}
		}
		switch {
		case err != nil && err.Error() != lastErr:
			lastErr = err.Error()
			wroteOK = false
			s.S.SetJSON("calls.health", map[string]string{"state": "error", "detail": lastErr, "at": store.Now()})
			s.S.Log("error", "calls", "cannot read the call history", map[string]any{"error": lastErr})
		case err == nil && (!wroteOK || lastErr != "" || s.S.Get("calls.health") == ""):
			lastErr = ""
			wroteOK = true
			s.S.SetJSON("calls.health", map[string]string{"state": "ok", "detail": s.healthDetail(lastVM), "at": store.Now()})
		}
		select {
		case <-stop:
			return
		case <-tick:
			time.Sleep(300 * time.Millisecond)
		}
	}
}

func (s *Source) sync() error {
	db, err := open()
	if err != nil {
		return err
	}
	defer db.Close()
	cur := s.S.Get("calls.cursor")
	if cur == "" {
		var n sql.NullInt64
		if err := db.QueryRow("SELECT MAX(Z_PK) FROM ZCALLRECORD").Scan(&n); err != nil {
			return err
		}
		s.S.Set("calls.cursor", fmt.Sprint(n.Int64))
		return nil
	}
	cursor, _ := strconv.ParseInt(cur, 10, 64)
	rows, err := db.Query("SELECT "+cols+" FROM ZCALLRECORD WHERE Z_PK>? ORDER BY Z_PK LIMIT 200", cursor)
	if err != nil {
		return err
	}
	evs, last := scan(rows)
	for i := range evs {
		if _, err := s.Publish(&evs[i]); err != nil {
			return err
		}
	}
	if last > cursor {
		s.S.Set("calls.cursor", fmt.Sprint(last))
	}
	return nil
}

// syncVoicemail reads new rows from the Phone app's message store (FaceTimeMessageStore-local.sqlitedb),
// decodes transcripts from inline blobs, external CoreData storage, or Data Store/Assets files,
// falls back to Landline STT when audio is on disk without an Apple transcript, and avoids waking agents
// for historical CloudKit backfills when iCloud sync is enabled after being empty.
func (s *Source) syncVoicemail() error {
	vmPath := VoicemailPath()
	db, err := openVoicemail()
	if os.IsNotExist(err) {
		return nil // no store on this Mac
	}
	if err != nil {
		return err
	}
	defer db.Close()
	cur := s.S.Get("voicemail.cursor")
	if cur == "" {
		var n sql.NullInt64
		if err := db.QueryRow("SELECT MAX(Z_PK) FROM ZSTOREDMESSAGE").Scan(&n); err != nil {
			return err
		}
		s.S.Set("voicemail.cursor", fmt.Sprint(n.Int64))
		return nil
	}
	cursor, _ := strconv.ParseInt(cur, 10, 64)
	sel := buildVMSelectCols(inspectVMColumns(db))
	rows, err := db.Query("SELECT "+sel+" FROM ZSTOREDMESSAGE WHERE Z_PK>? AND ZDATEDELETED IS NULL ORDER BY Z_PK LIMIT 50", cursor)
	if err != nil {
		return err
	}
	pending := scanVoicemail(rows, vmPath) // rows are closed before the store is used

	// When cursor is 0 (previously empty store) and a large CloudKit sync arrives, save voicemails
	// older than 24h as quiet history instead of flooding the agent inbox with months of old voicemails.
	now := time.Now()
	isBackfill := cursor == 0 && len(pending) >= backfillMinBatch

	saved := cursor
	for _, v := range pending { // the cursor never passes an unsaved voicemail
		if isBackfill && now.Sub(v.at) > backfillAgeWindow {
			if s.History != nil {
				if _, err = s.History(&v.e); err != nil {
					break
				}
			}
			saved = v.pk
			continue
		}
		if v.e.Meta["transcript"] != "1" && v.e.Meta["audio_path"] != "" && s.TranscribeAudio != nil {
			if stt := strings.TrimSpace(s.TranscribeAudio(v.e.Meta["audio_path"])); stt != "" {
				v.e.Text = stt
				v.e.Meta["transcript"] = "1"
				v.e.Meta["transcript_source"] = "stt"
			}
		}
		if _, err = s.Publish(&v.e); err != nil {
			break
		}
		saved = v.pk
		if v.e.Meta["transcript"] != "1" {
			s.trackPendingTranscript(v.pk)
		}
	}
	if saved > cursor {
		s.S.Set("voicemail.cursor", fmt.Sprint(saved))
	}
	if err == nil {
		err = s.recheckPendingTranscripts(db, sel, vmPath)
	}
	return err
}

func (s *Source) trackPendingTranscript(pk int64) {
	if s.pendingVM == nil {
		s.pendingVM = map[int64]time.Time{}
	}
	if len(s.pendingVM) >= maxPendingTranscripts {
		var oldestPK int64
		var oldestAt time.Time
		for k, at := range s.pendingVM {
			if oldestAt.IsZero() || at.Before(oldestAt) {
				oldestPK, oldestAt = k, at
			}
		}
		if oldestPK != 0 {
			delete(s.pendingVM, oldestPK)
		}
	}
	s.pendingVM[pk] = time.Now()
}

func (s *Source) recheckPendingTranscripts(db *sql.DB, sel, vmPath string) error {
	if len(s.pendingVM) == 0 {
		return nil
	}
	now := time.Now()
	pks := make([]int64, 0, len(s.pendingVM))
	for pk, at := range s.pendingVM {
		if now.Sub(at) > pendingTranscriptTTL {
			delete(s.pendingVM, pk)
			continue
		}
		pks = append(pks, pk)
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i] < pks[j] })
	for _, pk := range pks {
		rows, err := db.Query("SELECT "+sel+" FROM ZSTOREDMESSAGE WHERE Z_PK=? AND ZDATEDELETED IS NULL", pk)
		if err != nil {
			return err
		}
		found := scanVoicemail(rows, vmPath) // closes rows before Publish
		if len(found) == 0 {
			delete(s.pendingVM, pk) // deleted
			continue
		}
		v := found[0]
		if v.e.Meta["transcript"] != "1" && v.e.Meta["audio_path"] != "" && s.TranscribeAudio != nil {
			if stt := strings.TrimSpace(s.TranscribeAudio(v.e.Meta["audio_path"])); stt != "" {
				v.e.Text = stt
				v.e.Meta["transcript"] = "1"
				v.e.Meta["transcript_source"] = "stt"
			}
		}
		if v.e.Meta["transcript"] != "1" {
			continue
		}
		v.e.Idem = v.e.Idem + ":transcript"
		v.e.ID = v.e.Idem
		v.e.Meta["transcript_update"] = "1"
		if _, err := s.Publish(&v.e); err != nil {
			return err
		}
		delete(s.pendingVM, pk)
	}
	return nil
}

// handleIn finds a phone number or an email inside a stored sender value.
func handleIn(s string) string {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsDigit(r) || unicode.IsLetter(r) || strings.ContainsRune("+@._-", r))
	}) {
		if strings.Contains(f, "@") || (len(f) >= 7 && strings.Trim(f, "+0123456789") == "") {
			return f
		}
	}
	return s
}

// printable returns the readable text in a blob (a plain string or an archived one).
func printable(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	best, cur := "", strings.Builder{}
	flush := func() {
		if cur.Len() > len(best) {
			best = cur.String()
		}
		cur.Reset()
	}
	for _, r := range string(b) {
		if r == unicode.ReplacementChar || (r < 32 && r != '\n') {
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	if len(strings.Fields(best)) < 2 {
		return ""
	}
	return strings.TrimSpace(best)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
