package onehubopt

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/onehubkeys"
)

// CachedResponse represents one cached non-streaming LLM response stored in SQLite.
type CachedResponse struct {
	CacheKey     string
	Model        string
	Provider     string
	ContentType  string
	Body         []byte
	InputTokens  int64
	OutputTokens int64
	Hits         int64
}

// BuildResponseCacheKey hashes the request path, resolved model, and canonical payload bytes.
func BuildResponseCacheKey(path, resolvedModel string, payload []byte) string {
	h := sha256.New()
	h.Write([]byte(strings.TrimSpace(path)))
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(resolvedModel)))
	h.Write([]byte{0})
	h.Write(payload)
	return hex.EncodeToString(h.Sum(nil))
}

// IsCacheableRequest returns true when the request is non-streaming and below MaxTemperature.
func IsCacheableRequest(doc *ojson.Doc, cfg ResponseCacheConfig) bool {
	if !cfg.Enabled || doc == nil {
		return false
	}
	if doc.Get("stream").Bool() {
		return false
	}
	if temp := doc.Get("temperature"); temp.Exists() && temp.Float() > cfg.MaxTemperature {
		return false
	}
	return true
}

// LookupResponseCache queries SQLite for a non-expired cached response and bumps its hit counter.
func LookupResponseCache(store *onehubkeys.Store, cacheKey string) (*CachedResponse, bool) {
	if store == nil || store.DB() == nil || cacheKey == "" {
		return nil, false
	}
	db := store.DB()
	now := time.Now().Unix()
	var item CachedResponse
	errRow := db.QueryRow(
		`SELECT cache_key, model, provider, content_type, body, input_tokens, output_tokens, hits
		 FROM response_cache WHERE cache_key = ? AND expires_at > ?`,
		cacheKey, now,
	).Scan(&item.CacheKey, &item.Model, &item.Provider, &item.ContentType, &item.Body, &item.InputTokens, &item.OutputTokens, &item.Hits)
	if errRow != nil || len(item.Body) == 0 {
		return nil, false
	}
	_, _ = db.Exec(`UPDATE response_cache SET hits = hits + 1 WHERE cache_key = ?`, cacheKey)
	item.Hits++
	return &item, true
}

// StoreResponseCache saves a non-streaming response in SQLite and prunes expired/excess entries.
func StoreResponseCache(store *onehubkeys.Store, cfg ResponseCacheConfig, item CachedResponse) {
	if store == nil || store.DB() == nil || item.CacheKey == "" || len(item.Body) == 0 {
		return
	}
	// Skip storing excessively large responses (> 2 MB).
	if len(item.Body) > 2*1024*1024 {
		return
	}
	db := store.DB()
	now := time.Now().Unix()
	exp := now + int64(cfg.TTLSeconds)
	_, _ = db.Exec(
		`INSERT INTO response_cache(cache_key, model, provider, content_type, body, input_tokens, output_tokens, hits, created_at, expires_at)
		 VALUES(?,?,?,?,?,?,?,0,?,?)
		 ON CONFLICT(cache_key) DO UPDATE SET
		   content_type=excluded.content_type,
		   body=excluded.body,
		   input_tokens=excluded.input_tokens,
		   output_tokens=excluded.output_tokens,
		   expires_at=excluded.expires_at`,
		item.CacheKey, item.Model, item.Provider, item.ContentType, item.Body, item.InputTokens, item.OutputTokens, now, exp,
	)
	_, _ = db.Exec(`DELETE FROM response_cache WHERE expires_at <= ?`, now)
	if cfg.MaxEntries > 0 {
		_, _ = db.Exec(
			`DELETE FROM response_cache WHERE cache_key NOT IN (
				SELECT cache_key FROM response_cache ORDER BY created_at DESC LIMIT ?
			)`,
			cfg.MaxEntries,
		)
	}
}

// ClearResponseCache purges all cached responses in SQLite.
func ClearResponseCache(store *onehubkeys.Store) error {
	if store == nil || store.DB() == nil {
		return nil
	}
	_, errDel := store.DB().Exec(`DELETE FROM response_cache`)
	return errDel
}

// ExtractUsageTokens pulls input/output token counts from OpenAI or Anthropic response JSON.
func ExtractUsageTokens(body []byte) (int64, int64) {
	if len(body) == 0 {
		return 0, 0
	}
	raw := string(body)
	in := ojson.Get(raw, "usage.prompt_tokens").Int()
	if in == 0 {
		in = ojson.Get(raw, "usage.input_tokens").Int()
	}
	out := ojson.Get(raw, "usage.completion_tokens").Int()
	if out == 0 {
		out = ojson.Get(raw, "usage.output_tokens").Int()
	}
	return in, out
}
