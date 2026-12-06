package onehubkeys

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	log "github.com/sirupsen/logrus"
	_ "modernc.org/sqlite"
)

// DBFileName is the unified SQLite database stored next to config.yaml.
const DBFileName = "onehub-data.db"

const sqliteSchema = `
CREATE TABLE IF NOT EXISTS client_keys_meta (
	key_id     TEXT PRIMARY KEY,
	name       TEXT NOT NULL DEFAULT '',
	grp        TEXT NOT NULL DEFAULT '',
	tags_json  TEXT NOT NULL DEFAULT '[]',
	note       TEXT NOT NULL DEFAULT '',
	disabled   INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS client_keys_usage (
	key_id                TEXT PRIMARY KEY,
	requests              INTEGER NOT NULL DEFAULT 0,
	failed                INTEGER NOT NULL DEFAULT 0,
	input_tokens          INTEGER NOT NULL DEFAULT 0,
	output_tokens         INTEGER NOT NULL DEFAULT 0,
	cached_tokens         INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens     INTEGER NOT NULL DEFAULT 0,
	cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
	saved_tokens          INTEGER NOT NULL DEFAULT 0,
	total_tokens          INTEGER NOT NULL DEFAULT 0,
	last_used_at          TEXT NOT NULL DEFAULT '',
	last_model            TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS usage_daily (
	day                   TEXT NOT NULL,
	key_id                TEXT NOT NULL,
	requests              INTEGER NOT NULL DEFAULT 0,
	failed                INTEGER NOT NULL DEFAULT 0,
	input_tokens          INTEGER NOT NULL DEFAULT 0,
	output_tokens         INTEGER NOT NULL DEFAULT 0,
	cached_tokens         INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens     INTEGER NOT NULL DEFAULT 0,
	cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
	saved_tokens          INTEGER NOT NULL DEFAULT 0,
	total_tokens          INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, key_id)
);

CREATE TABLE IF NOT EXISTS usage_models (
	key_id                TEXT NOT NULL,
	model                 TEXT NOT NULL,
	requests              INTEGER NOT NULL DEFAULT 0,
	failed                INTEGER NOT NULL DEFAULT 0,
	input_tokens          INTEGER NOT NULL DEFAULT 0,
	output_tokens         INTEGER NOT NULL DEFAULT 0,
	cached_tokens         INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens     INTEGER NOT NULL DEFAULT 0,
	cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
	saved_tokens          INTEGER NOT NULL DEFAULT 0,
	total_tokens          INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (key_id, model)
);

CREATE TABLE IF NOT EXISTS usage_flows (
	day                   TEXT NOT NULL,
	key_id                TEXT NOT NULL,
	model                 TEXT NOT NULL,
	provider              TEXT NOT NULL,
	requests              INTEGER NOT NULL DEFAULT 0,
	failed                INTEGER NOT NULL DEFAULT 0,
	input_tokens          INTEGER NOT NULL DEFAULT 0,
	output_tokens         INTEGER NOT NULL DEFAULT 0,
	cached_tokens         INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens     INTEGER NOT NULL DEFAULT 0,
	cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
	saved_tokens          INTEGER NOT NULL DEFAULT 0,
	total_tokens          INTEGER NOT NULL DEFAULT 0,
	latency_ms_sum        INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, key_id, model, provider)
);

CREATE INDEX IF NOT EXISTS idx_usage_flows_day ON usage_flows(day);

CREATE TABLE IF NOT EXISTS account_alerts (
	auth_index     TEXT PRIMARY KEY,
	auth_id        TEXT NOT NULL DEFAULT '',
	provider       TEXT NOT NULL DEFAULT '',
	reason         TEXT NOT NULL DEFAULT '',
	message        TEXT NOT NULL DEFAULT '',
	action_url     TEXT NOT NULL DEFAULT '',
	action_text    TEXT NOT NULL DEFAULT '',
	learn_more_url TEXT NOT NULL DEFAULT '',
	at             TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS optimizer_config (
	id           INTEGER PRIMARY KEY CHECK (id = 1),
	payload_json TEXT NOT NULL,
	updated_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS optimizer_stats (
	id                      INTEGER PRIMARY KEY CHECK (id = 1),
	rtk_compressed_requests INTEGER NOT NULL DEFAULT 0,
	rtk_saved_tokens        INTEGER NOT NULL DEFAULT 0,
	cache_hits              INTEGER NOT NULL DEFAULT 0,
	cache_saved_tokens      INTEGER NOT NULL DEFAULT 0,
	combo_fallbacks         INTEGER NOT NULL DEFAULT 0,
	combo_smart_routes      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS response_cache (
	cache_key     TEXT PRIMARY KEY,
	model         TEXT NOT NULL DEFAULT '',
	provider      TEXT NOT NULL DEFAULT '',
	content_type  TEXT NOT NULL DEFAULT 'application/json',
	body          BLOB NOT NULL,
	input_tokens  INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	hits          INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL,
	expires_at    INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_response_cache_expires ON response_cache(expires_at);

CREATE TABLE IF NOT EXISTS model_health (
	provider          TEXT NOT NULL,
	model             TEXT NOT NULL,
	auth_index        TEXT NOT NULL DEFAULT '',
	ok                INTEGER NOT NULL DEFAULT 1,
	blocked           INTEGER NOT NULL DEFAULT 0,
	manual_override   INTEGER NOT NULL DEFAULT 0,
	status            INTEGER NOT NULL DEFAULT 0,
	latency_ms        INTEGER NOT NULL DEFAULT 0,
	error             TEXT NOT NULL DEFAULT '',
	reply             TEXT NOT NULL DEFAULT '',
	consecutive_fails INTEGER NOT NULL DEFAULT 0,
	checked_at        TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (provider, model)
);
`

func openSQLite(path string) (*sql.DB, error) {
	dsn := ":memory:"
	if strings.TrimSpace(path) != "" {
		if errDir := os.MkdirAll(filepath.Dir(path), 0o755); errDir != nil {
			return nil, fmt.Errorf("create sqlite dir: %w", errDir)
		}
		dsn = path
	}
	db, errOpen := sql.Open("sqlite", dsn)
	if errOpen != nil {
		return nil, fmt.Errorf("open sqlite: %w", errOpen)
	}
	// Single writer pool avoids SQLITE_BUSY under concurrent Go goroutines.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	pragmas := []string{
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	}
	if dsn != ":memory:" {
		pragmas = append(pragmas, "PRAGMA journal_mode = WAL;", "PRAGMA synchronous = NORMAL;")
	}
	for _, p := range pragmas {
		if _, errPragma := db.Exec(p); errPragma != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite pragma %q: %w", p, errPragma)
		}
	}
	if _, errSchema := db.Exec(sqliteSchema); errSchema != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init sqlite schema: %w", errSchema)
	}
	if dsn != ":memory:" {
		_ = os.Chmod(path, 0o600)
	}
	return db, nil
}

func (s *Store) loadFromSQLite() error {
	if s.db == nil {
		return nil
	}
	// 1. Meta
	rows, errMeta := s.db.Query(`SELECT key_id, name, grp, tags_json, note, disabled, created_at FROM client_keys_meta`)
	if errMeta != nil {
		return errMeta
	}
	for rows.Next() {
		var id, name, grp, tagsJSON, note, createdAt string
		var disabled int
		if errScan := rows.Scan(&id, &name, &grp, &tagsJSON, &note, &disabled, &createdAt); errScan != nil {
			continue
		}
		var tags []string
		_ = json.Unmarshal([]byte(tagsJSON), &tags)
		var ts time.Time
		if createdAt != "" {
			ts, _ = time.Parse(time.RFC3339Nano, createdAt)
		}
		s.meta[id] = &Meta{
			Name:      name,
			Group:     grp,
			Tags:      NormalizeTags(tags),
			Note:      note,
			Disabled:  disabled != 0,
			CreatedAt: ts,
		}
		if disabled != 0 {
			s.disabled[id] = struct{}{}
		}
	}
	if errClose := rows.Close(); errClose != nil {
		log.WithError(errClose).Debug("onehub sqlite: close meta rows")
	}

	// 2. Usage summary
	uRows, errUsage := s.db.Query(`SELECT key_id, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens, last_used_at, last_model FROM client_keys_usage`)
	if errUsage != nil {
		return errUsage
	}
	for uRows.Next() {
		var id, lastUsed, lastModel string
		u := &Usage{Daily: map[string]*Counter{}, Models: map[string]*Counter{}}
		if errScan := uRows.Scan(
			&id,
			&u.Requests,
			&u.Failed,
			&u.InputTokens,
			&u.OutputTokens,
			&u.CachedTokens,
			&u.CacheReadTokens,
			&u.CacheCreationTokens,
			&u.SavedTokens,
			&u.TotalTokens,
			&lastUsed,
			&lastModel,
		); errScan != nil {
			continue
		}
		if lastUsed != "" {
			u.LastUsedAt, _ = time.Parse(time.RFC3339Nano, lastUsed)
		}
		u.LastModel = lastModel
		s.usage[id] = u
	}
	if errClose := uRows.Close(); errClose != nil {
		log.WithError(errClose).Debug("onehub sqlite: close usage rows")
	}

	// 3. Daily usage
	dRows, errDaily := s.db.Query(`SELECT day, key_id, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens FROM usage_daily`)
	if errDaily != nil {
		return errDaily
	}
	for dRows.Next() {
		var day, id string
		c := &Counter{}
		if errScan := dRows.Scan(
			&day, &id,
			&c.Requests, &c.Failed, &c.InputTokens, &c.OutputTokens,
			&c.CachedTokens, &c.CacheReadTokens, &c.CacheCreationTokens, &c.SavedTokens, &c.TotalTokens,
		); errScan != nil {
			continue
		}
		u := s.ensureUsageLocked(id)
		u.Daily[day] = c
	}
	if errClose := dRows.Close(); errClose != nil {
		log.WithError(errClose).Debug("onehub sqlite: close daily rows")
	}

	// 4. Model usage
	mRows, errMod := s.db.Query(`SELECT key_id, model, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens FROM usage_models`)
	if errMod != nil {
		return errMod
	}
	for mRows.Next() {
		var id, model string
		c := &Counter{}
		if errScan := mRows.Scan(
			&id, &model,
			&c.Requests, &c.Failed, &c.InputTokens, &c.OutputTokens,
			&c.CachedTokens, &c.CacheReadTokens, &c.CacheCreationTokens, &c.SavedTokens, &c.TotalTokens,
		); errScan != nil {
			continue
		}
		u := s.ensureUsageLocked(id)
		u.Models[model] = c
	}
	if errClose := mRows.Close(); errClose != nil {
		log.WithError(errClose).Debug("onehub sqlite: close model rows")
	}

	// 5. Flows
	fRows, errFlows := s.db.Query(`SELECT day, key_id, model, provider, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens, latency_ms_sum FROM usage_flows`)
	if errFlows != nil {
		return errFlows
	}
	for fRows.Next() {
		var f FlowRecord
		if errScan := fRows.Scan(
			&f.Day, &f.KeyID, &f.Model, &f.Provider,
			&f.Requests, &f.Failed, &f.InputTokens, &f.OutputTokens,
			&f.CachedTokens, &f.CacheReadTokens, &f.CacheCreationTokens, &f.SavedTokens, &f.TotalTokens,
			&f.LatencyMsSum,
		); errScan != nil {
			continue
		}
		s.flows[flowKey(f.Day, f.KeyID, f.Model, f.Provider)] = &f
	}
	if errClose := fRows.Close(); errClose != nil {
		log.WithError(errClose).Debug("onehub sqlite: close flow rows")
	}

	// 6. Alerts
	aRows, errAlerts := s.db.Query(`SELECT auth_index, auth_id, provider, reason, message, action_url, action_text, learn_more_url, at FROM account_alerts`)
	if errAlerts != nil {
		return errAlerts
	}
	for aRows.Next() {
		var a AccountAlert
		var atStr string
		if errScan := aRows.Scan(&a.AuthIndex, &a.AuthID, &a.Provider, &a.Reason, &a.Message, &a.ActionURL, &a.ActionText, &a.LearnMoreURL, &atStr); errScan != nil {
			continue
		}
		if atStr != "" {
			a.At, _ = time.Parse(time.RFC3339Nano, atStr)
		}
		s.alerts[a.AuthIndex] = &a
	}
	if errClose := aRows.Close(); errClose != nil {
		log.WithError(errClose).Debug("onehub sqlite: close alert rows")
	}

	// 7. Optimizer stats
	var st OptimizerStats
	errStat := s.db.QueryRow(`SELECT rtk_compressed_requests, rtk_saved_tokens, cache_hits, cache_saved_tokens, combo_fallbacks, combo_smart_routes FROM optimizer_stats WHERE id = 1`).
		Scan(&st.RTKCompressedRequests, &st.RTKSavedTokens, &st.CacheHits, &st.CacheSavedTokens, &st.ComboFallbacks, &st.ComboSmartRoutes)
	if errStat == nil {
		s.optStats = st
	}

	// 8. Optimizer config JSON
	var optJSON string
	if errOpt := s.db.QueryRow(`SELECT payload_json FROM optimizer_config WHERE id = 1`).Scan(&optJSON); errOpt == nil && optJSON != "" {
		s.optConfigJSON = optJSON
	}

	// 9. Model health
	hRows, errHealth := s.db.Query(`SELECT provider, model, auth_index, ok, blocked, manual_override, status, latency_ms, error, reply, consecutive_fails, checked_at FROM model_health`)
	if errHealth == nil {
		for hRows.Next() {
			var h ModelHealth
			var okInt, blockedInt, manualInt int
			var checkedStr string
			if errScan := hRows.Scan(
				&h.Provider, &h.Model, &h.AuthIndex,
				&okInt, &blockedInt, &manualInt,
				&h.Status, &h.LatencyMs, &h.Error, &h.Reply,
				&h.ConsecutiveFails, &checkedStr,
			); errScan != nil {
				continue
			}
			h.OK = okInt != 0
			h.Blocked = blockedInt != 0
			h.ManualOverride = manualInt != 0
			if checkedStr != "" {
				h.CheckedAt, _ = time.Parse(time.RFC3339Nano, checkedStr)
			}
			s.health[HealthKey(h.Provider, h.Model)] = &h
		}
		if errClose := hRows.Close(); errClose != nil {
			log.WithError(errClose).Debug("onehub sqlite: close model_health rows")
		}
	}

	return nil
}

func (s *Store) ensureUsageLocked(id string) *Usage {
	u := s.usage[id]
	if u == nil {
		u = &Usage{Daily: map[string]*Counter{}, Models: map[string]*Counter{}}
		s.usage[id] = u
	}
	if u.Daily == nil {
		u.Daily = map[string]*Counter{}
	}
	if u.Models == nil {
		u.Models = map[string]*Counter{}
	}
	return u
}

func (s *Store) persistToSQLite(
	meta map[string]*Meta,
	usage map[string]*Usage,
	flows map[string]*FlowRecord,
	alerts map[string]*AccountAlert,
	health map[string]*ModelHealth,
	optStats OptimizerStats,
	optConfigJSON string,
) error {
	if s.db == nil {
		return nil
	}
	tx, errTx := s.db.Begin()
	if errTx != nil {
		return errTx
	}
	rollback := func() {
		if errRb := tx.Rollback(); errRb != nil && errRb != sql.ErrTxDone {
			log.WithError(errRb).Debug("onehub sqlite: rollback failed")
		}
	}

	for _, tbl := range []string{"client_keys_meta", "client_keys_usage", "usage_daily", "usage_models", "usage_flows", "account_alerts", "model_health"} {
		if _, errDel := tx.Exec("DELETE FROM " + tbl); errDel != nil {
			rollback()
			return errDel
		}
	}

	for id, m := range meta {
		if m == nil {
			continue
		}
		tagsBytes, _ := json.Marshal(m.Tags)
		created := ""
		if !m.CreatedAt.IsZero() {
			created = m.CreatedAt.UTC().Format(time.RFC3339Nano)
		}
		disabled := 0
		if m.Disabled {
			disabled = 1
		}
		if _, errIns := tx.Exec(
			`INSERT INTO client_keys_meta(key_id, name, grp, tags_json, note, disabled, created_at) VALUES(?,?,?,?,?,?,?)`,
			id, m.Name, m.Group, string(tagsBytes), m.Note, disabled, created,
		); errIns != nil {
			rollback()
			return errIns
		}
	}

	for id, u := range usage {
		if u == nil {
			continue
		}
		lastUsed := ""
		if !u.LastUsedAt.IsZero() {
			lastUsed = u.LastUsedAt.UTC().Format(time.RFC3339Nano)
		}
		if _, errIns := tx.Exec(
			`INSERT INTO client_keys_usage(key_id, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens, last_used_at, last_model) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, u.Requests, u.Failed, u.InputTokens, u.OutputTokens, u.CachedTokens, u.CacheReadTokens, u.CacheCreationTokens, u.SavedTokens, u.TotalTokens, lastUsed, u.LastModel,
		); errIns != nil {
			rollback()
			return errIns
		}
		for day, c := range u.Daily {
			if c == nil {
				continue
			}
			if _, errIns := tx.Exec(
				`INSERT INTO usage_daily(day, key_id, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				day, id, c.Requests, c.Failed, c.InputTokens, c.OutputTokens, c.CachedTokens, c.CacheReadTokens, c.CacheCreationTokens, c.SavedTokens, c.TotalTokens,
			); errIns != nil {
				rollback()
				return errIns
			}
		}
		for model, c := range u.Models {
			if c == nil {
				continue
			}
			if _, errIns := tx.Exec(
				`INSERT INTO usage_models(key_id, model, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				id, model, c.Requests, c.Failed, c.InputTokens, c.OutputTokens, c.CachedTokens, c.CacheReadTokens, c.CacheCreationTokens, c.SavedTokens, c.TotalTokens,
			); errIns != nil {
				rollback()
				return errIns
			}
		}
	}

	for _, f := range flows {
		if f == nil {
			continue
		}
		if _, errIns := tx.Exec(
			`INSERT INTO usage_flows(day, key_id, model, provider, requests, failed, input_tokens, output_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, saved_tokens, total_tokens, latency_ms_sum) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.Day, f.KeyID, f.Model, f.Provider,
			f.Requests, f.Failed, f.InputTokens, f.OutputTokens,
			f.CachedTokens, f.CacheReadTokens, f.CacheCreationTokens, f.SavedTokens, f.TotalTokens, f.LatencyMsSum,
		); errIns != nil {
			rollback()
			return errIns
		}
	}

	for idx, a := range alerts {
		if a == nil {
			continue
		}
		atStr := ""
		if !a.At.IsZero() {
			atStr = a.At.UTC().Format(time.RFC3339Nano)
		}
		if _, errIns := tx.Exec(
			`INSERT INTO account_alerts(auth_index, auth_id, provider, reason, message, action_url, action_text, learn_more_url, at) VALUES(?,?,?,?,?,?,?,?,?)`,
			idx, a.AuthID, a.Provider, a.Reason, a.Message, a.ActionURL, a.ActionText, a.LearnMoreURL, atStr,
		); errIns != nil {
			rollback()
			return errIns
		}
	}

	for _, h := range health {
		if h == nil || strings.TrimSpace(h.Provider) == "" || strings.TrimSpace(h.Model) == "" {
			continue
		}
		okInt := 0
		if h.OK {
			okInt = 1
		}
		blockedInt := 0
		if h.Blocked {
			blockedInt = 1
		}
		manualInt := 0
		if h.ManualOverride {
			manualInt = 1
		}
		checkedStr := ""
		if !h.CheckedAt.IsZero() {
			checkedStr = h.CheckedAt.UTC().Format(time.RFC3339Nano)
		}
		if _, errIns := tx.Exec(
			`INSERT INTO model_health(provider, model, auth_index, ok, blocked, manual_override, status, latency_ms, error, reply, consecutive_fails, checked_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			 ON CONFLICT(provider, model) DO UPDATE SET
			   auth_index=excluded.auth_index,
			   ok=excluded.ok,
			   blocked=excluded.blocked,
			   manual_override=excluded.manual_override,
			   status=excluded.status,
			   latency_ms=excluded.latency_ms,
			   error=excluded.error,
			   reply=excluded.reply,
			   consecutive_fails=excluded.consecutive_fails,
			   checked_at=excluded.checked_at`,
			h.Provider, h.Model, h.AuthIndex, okInt, blockedInt, manualInt, h.Status, h.LatencyMs, h.Error, h.Reply, h.ConsecutiveFails, checkedStr,
		); errIns != nil {
			rollback()
			return errIns
		}
	}

	if _, errStat := tx.Exec(
		`INSERT INTO optimizer_stats(id, rtk_compressed_requests, rtk_saved_tokens, cache_hits, cache_saved_tokens, combo_fallbacks, combo_smart_routes)
		 VALUES(1,?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET
		   rtk_compressed_requests=excluded.rtk_compressed_requests,
		   rtk_saved_tokens=excluded.rtk_saved_tokens,
		   cache_hits=excluded.cache_hits,
		   cache_saved_tokens=excluded.cache_saved_tokens,
		   combo_fallbacks=excluded.combo_fallbacks,
		   combo_smart_routes=excluded.combo_smart_routes`,
		optStats.RTKCompressedRequests, optStats.RTKSavedTokens, optStats.CacheHits, optStats.CacheSavedTokens, optStats.ComboFallbacks, optStats.ComboSmartRoutes,
	); errStat != nil {
		rollback()
		return errStat
	}

	if optConfigJSON != "" {
		if _, errOpt := tx.Exec(
			`INSERT INTO optimizer_config(id, payload_json, updated_at) VALUES(1,?,?)
			 ON CONFLICT(id) DO UPDATE SET payload_json=excluded.payload_json, updated_at=excluded.updated_at`,
			optConfigJSON, time.Now().UTC().Format(time.RFC3339Nano),
		); errOpt != nil {
			rollback()
			return errOpt
		}
	}

	return tx.Commit()
}

// DB exposes the underlying SQLite connection for response cache operations.
func (s *Store) DB() *sql.DB {
	if s == nil {
		return nil
	}
	return s.db
}

// Path returns the configured SQLite database file path (empty for in-memory store).
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Close flushes pending writes and closes the SQLite handle.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	_ = s.Flush()
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// ExportSQLiteFile writes a clean, consistent SQLite snapshot to destPath via VACUUM INTO.
func (s *Store) ExportSQLiteFile(destPath string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("sqlite database unavailable")
	}
	if errFlush := s.Flush(); errFlush != nil {
		return errFlush
	}
	_ = os.Remove(destPath)
	escaped := strings.ReplaceAll(destPath, "'", "''")
	_, errVac := s.db.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped))
	return errVac
}
