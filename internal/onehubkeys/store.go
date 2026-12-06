// Package onehubkeys keeps ONEhub metadata (name, group, tags, note, enabled state),
// traffic statistics, flow telemetry, account alerts, and optimizer state in a
// unified SQLite database (onehub-data.db) next to config.yaml.
//
// Legacy onehub-keys.json files are migrated automatically on first startup.
package onehubkeys

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/json"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	log "github.com/sirupsen/logrus"
)

// FileName is the legacy JSON store filename kept for backward compatibility and migration.
const FileName = "onehub-keys.json"

// AnonymousKeyID is used in flow telemetry when a request has no client API key.
const AnonymousKeyID = "_direct"

// dailyRetention is how many days of per-day counters and flows are kept.
const dailyRetention = 90

// flushInterval bounds how long usage counters stay only in memory before flushing to SQLite.
const flushInterval = 5 * time.Second

// Meta is the operator-facing description of a client key.
type Meta struct {
	Name      string    `json:"name,omitempty"`
	Group     string    `json:"group,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	Note      string    `json:"note,omitempty"`
	Disabled  bool      `json:"disabled,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

// Counter aggregates requests, tokens, and prompt-cache / optimizer savings.
type Counter struct {
	Requests            int64 `json:"requests"`
	Failed              int64 `json:"failed"`
	InputTokens         int64 `json:"input_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
	CachedTokens        int64 `json:"cached_tokens,omitempty"`
	CacheReadTokens     int64 `json:"cache_read_tokens,omitempty"`
	CacheCreationTokens int64 `json:"cache_creation_tokens,omitempty"`
	SavedTokens         int64 `json:"saved_tokens,omitempty"`
	TotalTokens         int64 `json:"total_tokens"`
}

func (c *Counter) add(failed bool, in, out, cached, cacheRead, cacheCreate, saved, total int64) {
	c.Requests++
	if failed {
		c.Failed++
	}
	c.InputTokens += in
	c.OutputTokens += out
	c.CachedTokens += cached
	c.CacheReadTokens += cacheRead
	c.CacheCreationTokens += cacheCreate
	c.SavedTokens += saved
	c.TotalTokens += total
}

func (c *Counter) merge(other *Counter) {
	if other == nil {
		return
	}
	c.Requests += other.Requests
	c.Failed += other.Failed
	c.InputTokens += other.InputTokens
	c.OutputTokens += other.OutputTokens
	c.CachedTokens += other.CachedTokens
	c.CacheReadTokens += other.CacheReadTokens
	c.CacheCreationTokens += other.CacheCreationTokens
	c.SavedTokens += other.SavedTokens
	c.TotalTokens += other.TotalTokens
}

// Usage is the traffic recorded for one client key.
type Usage struct {
	Counter
	LastUsedAt time.Time           `json:"last_used_at,omitempty"`
	LastModel  string              `json:"last_model,omitempty"`
	Daily      map[string]*Counter `json:"daily,omitempty"`
	Models     map[string]*Counter `json:"models,omitempty"`
}

func (u *Usage) clone() *Usage {
	if u == nil {
		return &Usage{}
	}
	out := *u
	out.Daily = make(map[string]*Counter, len(u.Daily))
	for k, v := range u.Daily {
		c := *v
		out.Daily[k] = &c
	}
	out.Models = make(map[string]*Counter, len(u.Models))
	for k, v := range u.Models {
		c := *v
		out.Models[k] = &c
	}
	return &out
}

// FlowRecord aggregates daily Client -> Model -> Provider traffic in SQLite.
type FlowRecord struct {
	Day      string `json:"day"`
	KeyID    string `json:"key_id"`
	Model    string `json:"model"`
	Provider string `json:"provider"`
	Counter
	LatencyMsSum int64 `json:"latency_ms_sum,omitempty"`
}

func flowKey(day, keyID, model, provider string) string {
	return day + "\x00" + keyID + "\x00" + model + "\x00" + provider
}

// OptimizerStats tracks cumulative savings from 9router-inspired features.
type OptimizerStats struct {
	RTKCompressedRequests int64 `json:"rtk_compressed_requests"`
	RTKSavedTokens        int64 `json:"rtk_saved_tokens"`
	CacheHits             int64 `json:"cache_hits"`
	CacheSavedTokens      int64 `json:"cache_saved_tokens"`
	ComboFallbacks        int64 `json:"combo_fallbacks"`
	ComboSmartRoutes      int64 `json:"combo_smart_routes"`
}

type legacyFileData struct {
	Version int                      `json:"version"`
	Meta    map[string]*Meta         `json:"meta"`
	Usage   map[string]*Usage        `json:"usage"`
	Alerts  map[string]*AccountAlert `json:"alerts,omitempty"`
}

// Store holds metadata, usage, flows, alerts, and optimizer settings backed by SQLite.
type Store struct {
	mu            sync.RWMutex
	dbMu          sync.Mutex
	path          string
	db            *sql.DB
	meta          map[string]*Meta
	usage         map[string]*Usage
	flows         map[string]*FlowRecord
	disabled      map[string]struct{}
	alerts        map[string]*AccountAlert
	health        map[string]*ModelHealth
	passiveAuto   bool
	passiveThresh int
	optStats      OptimizerStats
	optConfigJSON string
	dirty         bool
	now           func() time.Time
}

// KeyID derives a stable identifier that does not reveal the key.
func KeyID(key string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:8])
}

// NewStore creates a SQLite-backed store at path. An empty path uses an in-memory SQLite database.
func NewStore(path string) *Store {
	s := &Store{
		path:          path,
		meta:          map[string]*Meta{},
		usage:         map[string]*Usage{},
		flows:         map[string]*FlowRecord{},
		disabled:      map[string]struct{}{},
		alerts:        map[string]*AccountAlert{},
		health:        map[string]*ModelHealth{},
		passiveAuto:   true,
		passiveThresh: 3,
		now:           time.Now,
	}
	// If path points at an existing legacy JSON file, migrate its content before opening SQLite.
	var legacyData *legacyFileData
	if path != "" {
		legacyData = tryReadLegacyJSON(path)
		if legacyData != nil {
			// Replace the legacy JSON file in place only if path itself was JSON.
			_ = os.Rename(path, path+".migrated.bak")
		}
	}

	db, errOpen := openSQLite(path)
	if errOpen != nil {
		log.WithError(errOpen).Warn("onehub keys: failed to open sqlite store, falling back to in-memory")
		db, _ = openSQLite("")
	}
	s.db = db
	if errLoad := s.loadFromSQLite(); errLoad != nil {
		log.WithError(errLoad).Warn("onehub keys: failed to load sqlite state")
	}

	// Auto-migrate legacy onehub-keys.json next to onehub-data.db if DB is empty.
	if legacyData == nil && path != "" && len(s.meta) == 0 && len(s.usage) == 0 && len(s.alerts) == 0 {
		legacyPath := filepath.Join(filepath.Dir(path), FileName)
		if legacyPath != path {
			legacyData = tryReadLegacyJSON(legacyPath)
		}
	}
	if legacyData != nil {
		s.importLegacyLocked(legacyData)
		s.dirty = true
		if errFlush := s.Flush(); errFlush != nil {
			log.WithError(errFlush).Warn("onehub keys: failed to persist migrated legacy json into sqlite")
		} else {
			log.Infof("onehub keys: migrated legacy %s into sqlite %s", FileName, path)
		}
	}
	return s
}

func tryReadLegacyJSON(path string) *legacyFileData {
	raw, errRead := os.ReadFile(path)
	if errRead != nil || len(raw) == 0 {
		return nil
	}
	// SQLite files always start with "SQLite format 3\x00".
	if len(raw) >= 16 && string(raw[:15]) == "SQLite format 3" {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var fd legacyFileData
	if errDec := json.Unmarshal(raw, &fd); errDec != nil {
		return nil
	}
	return &fd
}

func (s *Store) importLegacyLocked(fd *legacyFileData) {
	if fd.Meta != nil {
		for id, m := range fd.Meta {
			if m == nil {
				continue
			}
			s.meta[id] = m
			if m.Disabled {
				s.disabled[id] = struct{}{}
			}
		}
	}
	if fd.Usage != nil {
		for id, u := range fd.Usage {
			if u == nil {
				continue
			}
			s.usage[id] = u
		}
	}
	for idx, a := range fd.Alerts {
		if a != nil {
			s.alerts[idx] = a
		}
	}
}

var (
	defaultMu    sync.Mutex
	defaultStore = NewStore("")
	flushOnce    sync.Once
)

// Default returns the process-wide store.
func Default() *Store {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	return defaultStore
}

// Configure points the process-wide store at onehub-data.db next to configFilePath,
// registers the usage plugin and starts periodic flushing.
func Configure(configFilePath string) *Store {
	path := ""
	if strings.TrimSpace(configFilePath) != "" {
		path = filepath.Join(filepath.Dir(configFilePath), DBFileName)
	}
	defaultMu.Lock()
	if defaultStore.path != path {
		if errClose := defaultStore.Close(); errClose != nil {
			log.WithError(errClose).Warn("onehub keys: failed to close previous store")
		}
		defaultStore = NewStore(path)
	}
	store := defaultStore
	defaultMu.Unlock()

	coreusage.RegisterNamedPlugin("onehub-client-keys", usagePlugin{})
	flushOnce.Do(func() { go flushLoop() })
	return store
}

func flushLoop() {
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	for range ticker.C {
		if errFlush := Default().Flush(); errFlush != nil {
			log.WithError(errFlush).Warn("onehub keys: failed to flush sqlite store")
		}
	}
}

// usagePlugin forwards usage records to whichever store is current.
type usagePlugin struct{}

func (usagePlugin) HandleUsage(_ context.Context, record coreusage.Record) {
	Default().Record(record)
}

// Flush writes pending in-memory changes atomically to SQLite.
func (s *Store) Flush() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if !s.dirty || s.db == nil {
		s.dirty = false
		s.mu.Unlock()
		return nil
	}
	metaCopy := make(map[string]*Meta, len(s.meta))
	for k, v := range s.meta {
		if v == nil {
			continue
		}
		c := *v
		c.Tags = append([]string(nil), v.Tags...)
		metaCopy[k] = &c
	}
	usageCopy := make(map[string]*Usage, len(s.usage))
	for k, v := range s.usage {
		if v != nil {
			usageCopy[k] = v.clone()
		}
	}
	flowsCopy := make(map[string]*FlowRecord, len(s.flows))
	for k, v := range s.flows {
		if v != nil {
			c := *v
			flowsCopy[k] = &c
		}
	}
	alertsCopy := make(map[string]*AccountAlert, len(s.alerts))
	for k, v := range s.alerts {
		if v != nil {
			c := *v
			alertsCopy[k] = &c
		}
	}
	healthCopy := make(map[string]*ModelHealth, len(s.health))
	for k, v := range s.health {
		if v != nil {
			c := *v
			healthCopy[k] = &c
		}
	}
	optStatsCopy := s.optStats
	optCfgCopy := s.optConfigJSON
	s.dirty = false
	s.mu.Unlock()

	s.dbMu.Lock()
	errPersist := s.persistToSQLite(metaCopy, usageCopy, flowsCopy, alertsCopy, healthCopy, optStatsCopy, optCfgCopy)
	s.dbMu.Unlock()
	if errPersist != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return errPersist
	}
	return nil
}

// IsDisabled reports whether the client key was switched off.
func (s *Store) IsDisabled(key string) bool {
	if s == nil || key == "" {
		return false
	}
	id := KeyID(key)
	s.mu.RLock()
	_, ok := s.disabled[id]
	s.mu.RUnlock()
	return ok
}

// Record adds one usage record to the key that made the request, updates daily/model/flow
// telemetry (including real upstream cache token readings), and tracks account alerts.
func (s *Store) Record(record coreusage.Record) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.recordAlertLocked(record)
	s.mu.Unlock()

	key := strings.TrimSpace(record.APIKey)
	in := record.Detail.InputTokens
	out := record.Detail.OutputTokens
	cached := record.Detail.CachedTokens
	cacheRead := record.Detail.CacheReadTokens
	cacheCreate := record.Detail.CacheCreationTokens
	effectiveCached := cacheRead
	if cached > effectiveCached {
		effectiveCached = cached
	}
	total := record.Detail.TotalTokens
	if total == 0 {
		total = in + out
	}
	at := record.RequestedAt
	if at.IsZero() {
		at = s.now()
	}
	model := strings.TrimSpace(record.Alias)
	if model == "" {
		model = strings.TrimSpace(record.Model)
	}
	if model == "" {
		model = "unknown"
	}
	provider := strings.TrimSpace(record.Provider)
	if provider == "" {
		provider = "unknown"
	}
	day := at.Local().Format("2006-01-02")
	latencyMs := record.Latency.Milliseconds()
	if latencyMs < 0 {
		latencyMs = 0
	}

	s.mu.Lock()

	flowKeyID := AnonymousKeyID
	if key != "" {
		id := KeyID(key)
		flowKeyID = id
		u := s.ensureUsageLocked(id)
		u.Counter.add(record.Failed, in, out, cached, cacheRead, cacheCreate, effectiveCached, total)
		if u.Daily[day] == nil {
			u.Daily[day] = &Counter{}
			pruneDaily(u.Daily, at)
		}
		u.Daily[day].add(record.Failed, in, out, cached, cacheRead, cacheCreate, effectiveCached, total)
		if u.Models[model] == nil {
			u.Models[model] = &Counter{}
		}
		u.Models[model].add(record.Failed, in, out, cached, cacheRead, cacheCreate, effectiveCached, total)
		if at.After(u.LastUsedAt) {
			u.LastUsedAt = at
			u.LastModel = model
		}
	}

	fk := flowKey(day, flowKeyID, model, provider)
	fl := s.flows[fk]
	if fl == nil {
		fl = &FlowRecord{Day: day, KeyID: flowKeyID, Model: model, Provider: provider}
		s.flows[fk] = fl
		pruneFlowsLocked(s.flows, at)
	}
	fl.Counter.add(record.Failed, in, out, cached, cacheRead, cacheCreate, effectiveCached, total)
	fl.LatencyMsSum += latencyMs
	passiveAuto := s.passiveAuto
	passiveThresh := s.passiveThresh
	s.dirty = true
	s.mu.Unlock()

	// Update passive model health tracking outside the main lock.
	errSnippet := strings.TrimSpace(record.Fail.Body)
	if len(errSnippet) > 300 {
		errSnippet = errSnippet[:300] + "…"
	}
	s.RecordPassiveModelResult(provider, model, record.Failed, errSnippet, passiveAuto, passiveThresh)
}

// SetPassiveHealthPolicy configures whether repeated live proxy failures auto-quarantine a model.
func (s *Store) SetPassiveHealthPolicy(autoBlock bool, threshold int) {
	if s == nil {
		return
	}
	if threshold <= 0 {
		threshold = 3
	}
	s.mu.Lock()
	s.passiveAuto = autoBlock
	s.passiveThresh = threshold
	s.mu.Unlock()
}

// RecordOptimizerEvent records savings from RTK compression, local response cache, or combo routing.
func (s *Store) RecordOptimizerEvent(rtkCompressed bool, rtkSavedTokens int64, cacheHit bool, cacheSavedTokens int64, comboFallback bool, comboSmartRoute bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if rtkCompressed {
		s.optStats.RTKCompressedRequests++
		if rtkSavedTokens > 0 {
			s.optStats.RTKSavedTokens += rtkSavedTokens
		}
	}
	if cacheHit {
		s.optStats.CacheHits++
		if cacheSavedTokens > 0 {
			s.optStats.CacheSavedTokens += cacheSavedTokens
		}
	}
	if comboFallback {
		s.optStats.ComboFallbacks++
	}
	if comboSmartRoute {
		s.optStats.ComboSmartRoutes++
	}
	s.dirty = true
	s.mu.Unlock()
}

// GetOptimizerConfigJSON returns the raw persisted optimizer JSON config.
func (s *Store) GetOptimizerConfigJSON() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.optConfigJSON
}

// SetOptimizerConfigJSON saves optimizer config JSON into SQLite.
func (s *Store) SetOptimizerConfigJSON(raw string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.optConfigJSON = raw
	s.dirty = true
	s.mu.Unlock()
	return s.Flush()
}

// OptimizerStatsSnapshot returns a copy of cumulative optimizer savings stats.
func (s *Store) OptimizerStatsSnapshot() OptimizerStats {
	if s == nil {
		return OptimizerStats{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.optStats
}

func pruneDaily(daily map[string]*Counter, now time.Time) {
	cutoff := now.Local().AddDate(0, 0, -dailyRetention).Format("2006-01-02")
	for day := range daily {
		if day < cutoff {
			delete(daily, day)
		}
	}
}

func pruneFlowsLocked(flows map[string]*FlowRecord, now time.Time) {
	cutoff := now.Local().AddDate(0, 0, -dailyRetention).Format("2006-01-02")
	for k, f := range flows {
		if f == nil || f.Day < cutoff {
			delete(flows, k)
		}
	}
}

// Entry is one client key as presented to the management API.
type Entry struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Meta  Meta   `json:"meta"`
	Usage *Usage `json:"usage"`
}

// List merges the configured keys with their metadata and usage, in config order.
// Metadata and usage for keys that are no longer configured are dropped.
func (s *Store) List(keys []string) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[string]struct{}, len(keys))
	out := make([]Entry, 0, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		id := KeyID(key)
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		e := Entry{ID: id, Key: key, Usage: s.usage[id].clone()}
		if m := s.meta[id]; m != nil {
			e.Meta = *m
			e.Meta.Tags = append([]string(nil), m.Tags...)
		}
		out = append(out, e)
	}
	if len(keys) > 0 {
		s.pruneLocked(seen)
	}
	return out
}

func (s *Store) pruneLocked(keep map[string]struct{}) {
	for id := range s.meta {
		if _, ok := keep[id]; !ok {
			delete(s.meta, id)
			delete(s.disabled, id)
			s.dirty = true
		}
	}
	for id := range s.usage {
		if _, ok := keep[id]; !ok {
			delete(s.usage, id)
			s.dirty = true
		}
	}
}

// Patch carries optional metadata changes.
type Patch struct {
	Name     *string   `json:"name"`
	Group    *string   `json:"group"`
	Tags     *[]string `json:"tags"`
	Note     *string   `json:"note"`
	Disabled *bool     `json:"disabled"`
}

// Update applies a patch to the key with the given id and saves the store.
func (s *Store) Update(id string, p Patch) (Meta, error) {
	s.mu.Lock()
	m := s.meta[id]
	if m == nil {
		m = &Meta{CreatedAt: s.now().UTC()}
		s.meta[id] = m
	}
	if p.Name != nil {
		m.Name = strings.TrimSpace(*p.Name)
	}
	if p.Group != nil {
		m.Group = strings.TrimSpace(*p.Group)
	}
	if p.Tags != nil {
		m.Tags = NormalizeTags(*p.Tags)
	}
	if p.Note != nil {
		m.Note = strings.TrimSpace(*p.Note)
	}
	if p.Disabled != nil {
		m.Disabled = *p.Disabled
		if m.Disabled {
			s.disabled[id] = struct{}{}
		} else {
			delete(s.disabled, id)
		}
	}
	out := *m
	out.Tags = append([]string(nil), m.Tags...)
	s.dirty = true
	s.mu.Unlock()
	return out, s.Flush()
}

// Remove forgets metadata and usage for id.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	delete(s.meta, id)
	delete(s.usage, id)
	delete(s.disabled, id)
	s.dirty = true
	s.mu.Unlock()
	return s.Flush()
}

// ResetUsage clears the traffic counters for id.
func (s *Store) ResetUsage(id string) error {
	s.mu.Lock()
	delete(s.usage, id)
	for k, f := range s.flows {
		if f != nil && f.KeyID == id {
			delete(s.flows, k)
		}
	}
	s.dirty = true
	s.mu.Unlock()
	return s.Flush()
}

// NormalizeTags trims, lowercases, de-duplicates and sorts tags.
func NormalizeTags(tags []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}
