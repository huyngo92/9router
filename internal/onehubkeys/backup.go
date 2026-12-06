package onehubkeys

import (
	"fmt"
	"strings"
	"time"
)

// OAuthAccountBackup represents an exported OAuth credential file from auth-dir.
type OAuthAccountBackup struct {
	Name      string `json:"name"`
	Provider  string `json:"provider,omitempty"`
	Label     string `json:"label,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	SizeBytes int    `json:"size_bytes,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Data      string `json:"data"`
}

// ExportOptions controls which sections are included when building a BackupBundle.
type ExportOptions struct {
	IncludeKeys      bool
	IncludeOptimizer bool
	IncludeTelemetry bool
}

// DefaultExportOptions returns ExportOptions with all SQLite sections enabled.
func DefaultExportOptions() ExportOptions {
	return ExportOptions{
		IncludeKeys:      true,
		IncludeOptimizer: true,
		IncludeTelemetry: true,
	}
}

// ImportOptions controls which sections of a BackupBundle are restored into SQLite.
type ImportOptions struct {
	Mode            string
	ImportKeys      bool
	ImportOptimizer bool
	ImportTelemetry bool
}

// BackupBundle is the portable JSON snapshot for unified Export / Import of ONEhub Proxy data.
type BackupBundle struct {
	Version         int                      `json:"version"`
	ExportedAt      time.Time                `json:"exported_at"`
	ServerID        string                   `json:"server_id,omitempty"`
	OAuthAccounts   []OAuthAccountBackup     `json:"oauth_accounts,omitempty"`
	ClientAPIKeys   []string                 `json:"client_api_keys,omitempty"`
	Meta            map[string]*Meta         `json:"meta,omitempty"`
	Usage           map[string]*Usage        `json:"usage,omitempty"`
	Flows           []FlowRecord             `json:"flows,omitempty"`
	Alerts          map[string]*AccountAlert `json:"alerts,omitempty"`
	ModelHealth     []ModelHealth            `json:"model_health,omitempty"`
	OptimizerConfig string                   `json:"optimizer_config_json,omitempty"`
	OptimizerStats  OptimizerStats           `json:"optimizer_stats"`
	ConfigYAML      string                   `json:"config_yaml,omitempty"`
}

// ImportSummary reports what an import operation applied across OAuth, config.yaml, and SQLite.
type ImportSummary struct {
	Mode              string   `json:"mode"`
	OAuthImported     int      `json:"oauth_imported"`
	OAuthFailed       []string `json:"oauth_failed,omitempty"`
	ConfigRestored    bool     `json:"config_restored"`
	ProvidersImported int      `json:"providers_imported"`
	MetaImported      int      `json:"meta_imported"`
	UsageImported     int      `json:"usage_imported"`
	FlowsImported     int      `json:"flows_imported"`
	AlertsImported    int      `json:"alerts_imported"`
	HealthImported    int      `json:"health_imported"`
	APIKeysAdded      int      `json:"api_keys_added"`
	OptimizerRestored bool     `json:"optimizer_restored"`
}

// ExportBundle builds a complete snapshot of SQLite data alongside optional configured keys and YAML.
func (s *Store) ExportBundle(serverID string, configuredKeys []string, configYAML string) (*BackupBundle, error) {
	return s.ExportBundleWithOptions(serverID, configuredKeys, configYAML, nil, DefaultExportOptions())
}

// ExportBundleWithOptions builds a selective snapshot of SQLite data, OAuth accounts, and config.yaml.
func (s *Store) ExportBundleWithOptions(
	serverID string,
	configuredKeys []string,
	configYAML string,
	oauthAccounts []OAuthAccountBackup,
	opts ExportOptions,
) (*BackupBundle, error) {
	if s == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	if errFlush := s.Flush(); errFlush != nil {
		return nil, errFlush
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	bundle := &BackupBundle{
		Version:       3,
		ExportedAt:    s.now().UTC(),
		ServerID:      serverID,
		OAuthAccounts: append([]OAuthAccountBackup(nil), oauthAccounts...),
		ConfigYAML:    configYAML,
	}

	if opts.IncludeKeys {
		bundle.ClientAPIKeys = append([]string(nil), configuredKeys...)
		meta := make(map[string]*Meta, len(s.meta))
		for id, m := range s.meta {
			if m == nil {
				continue
			}
			c := *m
			c.Tags = append([]string(nil), m.Tags...)
			meta[id] = &c
		}
		bundle.Meta = meta
	}

	if opts.IncludeTelemetry {
		usage := make(map[string]*Usage, len(s.usage))
		for id, u := range s.usage {
			if u != nil {
				usage[id] = u.clone()
			}
		}
		flows := make([]FlowRecord, 0, len(s.flows))
		for _, f := range s.flows {
			if f != nil {
				flows = append(flows, *f)
			}
		}
		alerts := make(map[string]*AccountAlert, len(s.alerts))
		for id, a := range s.alerts {
			if a != nil {
				c := *a
				alerts[id] = &c
			}
		}
		bundle.Usage = usage
		bundle.Flows = flows
		bundle.Alerts = alerts
	}

	if opts.IncludeOptimizer {
		health := make([]ModelHealth, 0, len(s.health))
		for _, h := range s.health {
			if h != nil {
				health = append(health, *h)
			}
		}
		bundle.ModelHealth = health
		bundle.OptimizerConfig = s.optConfigJSON
		bundle.OptimizerStats = s.optStats
	}

	return bundle, nil
}

// ImportBundle restores a BackupBundle into SQLite using either "merge" or "replace" mode.
func (s *Store) ImportBundle(b *BackupBundle, mode string) (ImportSummary, error) {
	return s.ImportBundleWithOptions(b, ImportOptions{
		Mode:            mode,
		ImportKeys:      true,
		ImportOptimizer: true,
		ImportTelemetry: true,
	})
}

// ImportBundleWithOptions selectively restores SQLite sections from a BackupBundle.
func (s *Store) ImportBundleWithOptions(b *BackupBundle, opts ImportOptions) (ImportSummary, error) {
	if s == nil || b == nil {
		return ImportSummary{}, fmt.Errorf("invalid backup bundle")
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "replace" {
		mode = "merge"
	}

	summary := ImportSummary{Mode: mode}

	s.mu.Lock()
	if mode == "replace" {
		if opts.ImportKeys {
			s.meta = map[string]*Meta{}
			s.disabled = map[string]struct{}{}
		}
		if opts.ImportTelemetry {
			s.usage = map[string]*Usage{}
			s.flows = map[string]*FlowRecord{}
			s.alerts = map[string]*AccountAlert{}
		}
		if opts.ImportOptimizer {
			s.health = map[string]*ModelHealth{}
			s.optStats = OptimizerStats{}
		}
	}

	if opts.ImportKeys {
		for id, m := range b.Meta {
			if m == nil || strings.TrimSpace(id) == "" {
				continue
			}
			c := *m
			c.Tags = NormalizeTags(m.Tags)
			if mode == "replace" || s.meta[id] == nil {
				s.meta[id] = &c
			} else {
				cur := s.meta[id]
				if cur.Name == "" {
					cur.Name = c.Name
				}
				if cur.Group == "" {
					cur.Group = c.Group
				}
				if cur.Note == "" {
					cur.Note = c.Note
				}
				if len(c.Tags) > 0 {
					cur.Tags = NormalizeTags(append(cur.Tags, c.Tags...))
				}
			}
			if s.meta[id].Disabled {
				s.disabled[id] = struct{}{}
			} else {
				delete(s.disabled, id)
			}
			summary.MetaImported++
		}
	}

	if opts.ImportTelemetry {
		for id, u := range b.Usage {
			if u == nil || strings.TrimSpace(id) == "" {
				continue
			}
			if mode == "replace" || s.usage[id] == nil {
				s.usage[id] = u.clone()
			} else {
				cur := s.ensureUsageLocked(id)
				cur.Counter.merge(&u.Counter)
				if u.LastUsedAt.After(cur.LastUsedAt) {
					cur.LastUsedAt = u.LastUsedAt
					cur.LastModel = u.LastModel
				}
				for day, dc := range u.Daily {
					if dc == nil {
						continue
					}
					if cur.Daily[day] == nil {
						c := *dc
						cur.Daily[day] = &c
					} else {
						cur.Daily[day].merge(dc)
					}
				}
				for model, mc := range u.Models {
					if mc == nil {
						continue
					}
					if cur.Models[model] == nil {
						c := *mc
						cur.Models[model] = &c
					} else {
						cur.Models[model].merge(mc)
					}
				}
			}
			summary.UsageImported++
		}

		for _, f := range b.Flows {
			if f.Day == "" || f.Model == "" {
				continue
			}
			fk := flowKey(f.Day, f.KeyID, f.Model, f.Provider)
			if mode == "replace" || s.flows[fk] == nil {
				c := f
				s.flows[fk] = &c
			} else {
				s.flows[fk].Counter.merge(&f.Counter)
				s.flows[fk].LatencyMsSum += f.LatencyMsSum
			}
			summary.FlowsImported++
		}

		for idx, a := range b.Alerts {
			if a == nil || strings.TrimSpace(idx) == "" {
				continue
			}
			c := *a
			s.alerts[idx] = &c
			summary.AlertsImported++
		}
	}

	if opts.ImportOptimizer {
		for _, h := range b.ModelHealth {
			if strings.TrimSpace(h.Provider) == "" || strings.TrimSpace(h.Model) == "" {
				continue
			}
			cp := h
			s.health[HealthKey(h.Provider, h.Model)] = &cp
			summary.HealthImported++
		}

		if strings.TrimSpace(b.OptimizerConfig) != "" {
			s.optConfigJSON = b.OptimizerConfig
			summary.OptimizerRestored = true
		}
		if mode == "replace" {
			s.optStats = b.OptimizerStats
		} else {
			s.optStats.RTKCompressedRequests += b.OptimizerStats.RTKCompressedRequests
			s.optStats.RTKSavedTokens += b.OptimizerStats.RTKSavedTokens
			s.optStats.CacheHits += b.OptimizerStats.CacheHits
			s.optStats.CacheSavedTokens += b.OptimizerStats.CacheSavedTokens
			s.optStats.ComboFallbacks += b.OptimizerStats.ComboFallbacks
			s.optStats.ComboSmartRoutes += b.OptimizerStats.ComboSmartRoutes
		}
	}

	s.dirty = true
	s.mu.Unlock()

	if errFlush := s.Flush(); errFlush != nil {
		return summary, errFlush
	}
	return summary, nil
}
