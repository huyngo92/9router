package onehubkeys

import (
	"os"
	"sort"
	"strings"
	"time"
)

// ActiveFlowInput describes one currently executing request flow (Client -> Model -> Provider).
type ActiveFlowInput struct {
	ClientKeyID string `json:"client_key_id"`
	Model       string `json:"model"`
	Provider    string `json:"provider"`
	Count       int64  `json:"count"`
}

// FlowEdge represents one aggregated Client -> Model -> Provider flow edge.
type FlowEdge struct {
	ClientID     string `json:"client_id"`
	ClientName   string `json:"client_name"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	Requests     int64  `json:"requests"`
	Failed       int64  `json:"failed"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	CachedTokens int64  `json:"cached_tokens"`
	SavedTokens  int64  `json:"saved_tokens"`
	TotalTokens  int64  `json:"total_tokens"`
	AvgLatencyMs int64  `json:"avg_latency_ms"`
	ActiveCount  int64  `json:"active_count"`
}

// DailyTelemetry aggregates all traffic for one local calendar day.
type DailyTelemetry struct {
	Day                 string `json:"day"`
	Requests            int64  `json:"requests"`
	Failed              int64  `json:"failed"`
	InputTokens         int64  `json:"input_tokens"`
	OutputTokens        int64  `json:"output_tokens"`
	CachedTokens        int64  `json:"cached_tokens"`
	CacheReadTokens     int64  `json:"cache_read_tokens"`
	CacheCreationTokens int64  `json:"cache_creation_tokens"`
	SavedTokens         int64  `json:"saved_tokens"`
	TotalTokens         int64  `json:"total_tokens"`
}

// CacheSummary summarizes prompt caching, RTK compression, local response cache, and combo routing.
type CacheSummary struct {
	Requests              int64   `json:"requests"`
	InputTokens           int64   `json:"input_tokens"`
	OutputTokens          int64   `json:"output_tokens"`
	CachedTokens          int64   `json:"cached_tokens"`
	CacheReadTokens       int64   `json:"cache_read_tokens"`
	CacheCreationTokens   int64   `json:"cache_creation_tokens"`
	RTKCompressedRequests int64   `json:"rtk_compressed_requests"`
	RTKSavedTokens        int64   `json:"rtk_saved_tokens"`
	ResponseCacheHits     int64   `json:"response_cache_hits"`
	ResponseCacheSaved    int64   `json:"response_cache_saved_tokens"`
	ResponseCacheEntries  int64   `json:"response_cache_entries"`
	ComboFallbacks        int64   `json:"combo_fallbacks"`
	ComboSmartRoutes      int64   `json:"combo_smart_routes"`
	TotalSavedTokens      int64   `json:"total_saved_tokens"`
	CacheHitRate          float64 `json:"cache_hit_rate"`
}

// DBInfo reports SQLite database storage health for the console.
type DBInfo struct {
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	TotalFlows  int    `json:"total_flows"`
	TotalKeys   int    `json:"total_keys"`
	TotalAlerts int    `json:"total_alerts"`
}

// TelemetrySnapshot is the unified payload powering Dashboard charts and the Particle Flow Sankey.
type TelemetrySnapshot struct {
	Days          int              `json:"days"`
	InFlightTotal int64            `json:"in_flight_total"`
	ActiveEdges   []FlowEdge       `json:"active_edges"`
	Edges         []FlowEdge       `json:"edges"`
	Daily         []DailyTelemetry `json:"daily"`
	CacheSummary  CacheSummary     `json:"cache_summary"`
	DBInfo        DBInfo           `json:"db_info"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// TelemetrySnapshot builds a combined historical + real-time telemetry view from SQLite.
func (s *Store) TelemetrySnapshot(days int, activeTotal int64, activeFlows []ActiveFlowInput) TelemetrySnapshot {
	if days <= 0 {
		days = 14
	}
	if days > dailyRetention {
		days = dailyRetention
	}
	now := s.now()
	cutoff := now.Local().AddDate(0, 0, -(days - 1)).Format("2006-01-02")

	s.mu.RLock()
	nameOf := func(keyID string) string {
		if keyID == "" || keyID == AnonymousKeyID {
			return "Trực tiếp"
		}
		if m := s.meta[keyID]; m != nil && strings.TrimSpace(m.Name) != "" {
			return m.Name
		}
		if len(keyID) > 8 {
			return "Key " + keyID[:8]
		}
		return "Key " + keyID
	}

	type edgeAgg struct {
		edge         FlowEdge
		latencyMsSum int64
	}
	edgeMap := map[string]*edgeAgg{}
	dailyMap := map[string]*DailyTelemetry{}

	var cacheSum CacheSummary
	cacheSum.RTKCompressedRequests = s.optStats.RTKCompressedRequests
	cacheSum.RTKSavedTokens = s.optStats.RTKSavedTokens
	cacheSum.ResponseCacheHits = s.optStats.CacheHits
	cacheSum.ResponseCacheSaved = s.optStats.CacheSavedTokens
	cacheSum.ComboFallbacks = s.optStats.ComboFallbacks
	cacheSum.ComboSmartRoutes = s.optStats.ComboSmartRoutes

	for _, f := range s.flows {
		if f == nil || f.Day < cutoff {
			continue
		}
		// Daily bucket
		d := dailyMap[f.Day]
		if d == nil {
			d = &DailyTelemetry{Day: f.Day}
			dailyMap[f.Day] = d
		}
		d.Requests += f.Requests
		d.Failed += f.Failed
		d.InputTokens += f.InputTokens
		d.OutputTokens += f.OutputTokens
		d.CachedTokens += f.CachedTokens
		d.CacheReadTokens += f.CacheReadTokens
		d.CacheCreationTokens += f.CacheCreationTokens
		d.SavedTokens += f.SavedTokens
		d.TotalTokens += f.TotalTokens

		// Cache totals
		cacheSum.Requests += f.Requests
		cacheSum.InputTokens += f.InputTokens
		cacheSum.OutputTokens += f.OutputTokens
		cacheSum.CachedTokens += f.CachedTokens
		cacheSum.CacheReadTokens += f.CacheReadTokens
		cacheSum.CacheCreationTokens += f.CacheCreationTokens

		// Aggregated flow edge across the window
		ek := f.KeyID + "\x00" + f.Model + "\x00" + f.Provider
		agg := edgeMap[ek]
		if agg == nil {
			agg = &edgeAgg{
				edge: FlowEdge{
					ClientID:   f.KeyID,
					ClientName: nameOf(f.KeyID),
					Model:      f.Model,
					Provider:   f.Provider,
				},
			}
			edgeMap[ek] = agg
		}
		agg.edge.Requests += f.Requests
		agg.edge.Failed += f.Failed
		agg.edge.InputTokens += f.InputTokens
		agg.edge.OutputTokens += f.OutputTokens
		effCached := f.CacheReadTokens
		if f.CachedTokens > effCached {
			effCached = f.CachedTokens
		}
		agg.edge.CachedTokens += effCached
		agg.edge.SavedTokens += f.SavedTokens
		agg.edge.TotalTokens += f.TotalTokens
		agg.latencyMsSum += f.LatencyMsSum
	}

	// Fallback: if flows table is empty (for instance right after legacy JSON migration),
	// populate daily buckets from legacy per-key daily usage so charts stay accurate.
	if len(dailyMap) == 0 {
		for _, u := range s.usage {
			if u == nil {
				continue
			}
			for day, c := range u.Daily {
				if day < cutoff || c == nil {
					continue
				}
				d := dailyMap[day]
				if d == nil {
					d = &DailyTelemetry{Day: day}
					dailyMap[day] = d
				}
				d.Requests += c.Requests
				d.Failed += c.Failed
				d.InputTokens += c.InputTokens
				d.OutputTokens += c.OutputTokens
				d.CachedTokens += c.CachedTokens
				d.CacheReadTokens += c.CacheReadTokens
				d.CacheCreationTokens += c.CacheCreationTokens
				d.SavedTokens += c.SavedTokens
				d.TotalTokens += c.TotalTokens
			}
		}
	}

	// Merge real-time active flows into both activeEdges and edgeMap.
	activeEdges := make([]FlowEdge, 0, len(activeFlows))
	for _, af := range activeFlows {
		if af.Count <= 0 {
			continue
		}
		cid := strings.TrimSpace(af.ClientKeyID)
		if cid == "" {
			cid = AnonymousKeyID
		}
		model := strings.TrimSpace(af.Model)
		if model == "" {
			model = "routing"
		}
		prov := strings.TrimSpace(af.Provider)
		if prov == "" {
			prov = "pending"
		}
		ae := FlowEdge{
			ClientID:    cid,
			ClientName:  nameOf(cid),
			Model:       model,
			Provider:    prov,
			ActiveCount: af.Count,
		}
		activeEdges = append(activeEdges, ae)

		ek := cid + "\x00" + model + "\x00" + prov
		agg := edgeMap[ek]
		if agg == nil {
			agg = &edgeAgg{edge: ae}
			edgeMap[ek] = agg
		} else {
			agg.edge.ActiveCount += af.Count
		}
	}

	dbInfo := DBInfo{
		Path:        s.path,
		TotalFlows:  len(s.flows),
		TotalKeys:   len(s.meta),
		TotalAlerts: len(s.alerts),
	}
	s.mu.RUnlock()

	if dbInfo.Path != "" {
		if st, errStat := os.Stat(dbInfo.Path); errStat == nil {
			dbInfo.SizeBytes = st.Size()
		}
	}
	if s.db != nil {
		var entries int64
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM response_cache WHERE expires_at > ?`, time.Now().Unix()).Scan(&entries)
		cacheSum.ResponseCacheEntries = entries
	}

	effPromptCache := cacheSum.CacheReadTokens
	if cacheSum.CachedTokens > effPromptCache {
		effPromptCache = cacheSum.CachedTokens
	}
	cacheSum.TotalSavedTokens = effPromptCache + cacheSum.RTKSavedTokens + cacheSum.ResponseCacheSaved
	denom := cacheSum.InputTokens + cacheSum.RTKSavedTokens + cacheSum.ResponseCacheSaved
	if denom > 0 {
		cacheSum.CacheHitRate = float64(cacheSum.TotalSavedTokens) / float64(denom) * 100
		if cacheSum.CacheHitRate > 100 {
			cacheSum.CacheHitRate = 100
		}
	}

	edges := make([]FlowEdge, 0, len(edgeMap))
	for _, agg := range edgeMap {
		e := agg.edge
		if e.Requests > 0 {
			e.AvgLatencyMs = agg.latencyMsSum / e.Requests
		}
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].ActiveCount != edges[j].ActiveCount {
			return edges[i].ActiveCount > edges[j].ActiveCount
		}
		if edges[i].TotalTokens != edges[j].TotalTokens {
			return edges[i].TotalTokens > edges[j].TotalTokens
		}
		return edges[i].Requests > edges[j].Requests
	})

	// Build contiguous daily series for the last `days` calendar days.
	daily := make([]DailyTelemetry, 0, days)
	for i := days - 1; i >= 0; i-- {
		day := now.Local().AddDate(0, 0, -i).Format("2006-01-02")
		if d := dailyMap[day]; d != nil {
			daily = append(daily, *d)
		} else {
			daily = append(daily, DailyTelemetry{Day: day})
		}
	}

	return TelemetrySnapshot{
		Days:          days,
		InFlightTotal: activeTotal,
		ActiveEdges:   activeEdges,
		Edges:         edges,
		Daily:         daily,
		CacheSummary:  cacheSum,
		DBInfo:        dbInfo,
		UpdatedAt:     now.UTC(),
	}
}
