package onehubkeys

import (
	"sort"
	"strings"
	"time"
)

// ModelHealth tracks probe results, consecutive failure streaks, and automatic or manual
// exclusion state for one (provider, model) pair in SQLite.
type ModelHealth struct {
	Provider         string    `json:"provider"`
	Model            string    `json:"model"`
	AuthIndex        string    `json:"auth_index,omitempty"`
	OK               bool      `json:"ok"`
	Blocked          bool      `json:"blocked"`
	ManualOverride   bool      `json:"manual_override,omitempty"`
	Status           int       `json:"status,omitempty"`
	LatencyMs        int64     `json:"latency_ms,omitempty"`
	Error            string    `json:"error,omitempty"`
	Reply            string    `json:"reply,omitempty"`
	ConsecutiveFails int       `json:"consecutive_fails"`
	CheckedAt        time.Time `json:"checked_at"`
}

// HealthKey returns the canonical normalized map key for (provider, model).
func HealthKey(provider, model string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "\x00" + strings.ToLower(strings.TrimSpace(model))
}

// RecordModelProbe updates the health record of (provider, model) from an explicit probe.
// When ok is true, consecutive failures reset and non-manual blocks are automatically cleared.
// When ok is false and autoBlock is enabled, the pair is automatically blocked once
// ConsecutiveFails reaches max(1, failThreshold).
func (s *Store) RecordModelProbe(
	provider, model, authIndex string,
	ok bool,
	status int,
	latencyMs int64,
	errText, reply string,
	autoBlock bool,
	failThreshold int,
) ModelHealth {
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	if s == nil || provider == "" || model == "" {
		return ModelHealth{Provider: provider, Model: model, OK: ok}
	}
	if failThreshold <= 0 {
		failThreshold = 1
	}

	now := s.now().UTC()
	hk := HealthKey(provider, model)

	s.mu.Lock()
	cur := s.health[hk]
	if cur == nil {
		cur = &ModelHealth{Provider: provider, Model: model}
		s.health[hk] = cur
	}
	cur.Provider = provider
	cur.Model = model
	if strings.TrimSpace(authIndex) != "" {
		cur.AuthIndex = strings.TrimSpace(authIndex)
	}
	cur.CheckedAt = now
	cur.LatencyMs = latencyMs
	cur.Status = status

	if ok {
		cur.OK = true
		cur.Error = ""
		cur.Reply = strings.TrimSpace(reply)
		cur.ConsecutiveFails = 0
		if !cur.ManualOverride {
			cur.Blocked = false
		}
	} else {
		cur.OK = false
		cur.Error = strings.TrimSpace(errText)
		cur.ConsecutiveFails++
		if autoBlock && !cur.ManualOverride && cur.ConsecutiveFails >= failThreshold {
			cur.Blocked = true
		}
	}
	out := *cur
	s.dirty = true
	s.mu.Unlock()

	_ = s.Flush()
	return out
}

// RecordPassiveModelResult updates consecutive failure streaks from live proxy traffic.
// Successful live calls automatically heal non-manual blocks; repeated live failures
// quarantine the (provider, model) pair when autoBlock is enabled.
func (s *Store) RecordPassiveModelResult(provider, model string, failed bool, errText string, autoBlock bool, failThreshold int) {
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	if s == nil || provider == "" || model == "" || provider == "unknown" || model == "unknown" {
		return
	}
	if failThreshold <= 0 {
		failThreshold = 3
	}

	now := s.now().UTC()
	hk := HealthKey(provider, model)

	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.health[hk]
	if !failed {
		if cur == nil {
			// Record passive proof of life so Auto-Combo knows this model works even before an active scan.
			s.health[hk] = &ModelHealth{
				Provider:  provider,
				Model:     model,
				OK:        true,
				Status:    200,
				CheckedAt: now,
			}
			s.dirty = true
			return
		}
		changed := !cur.OK || cur.ConsecutiveFails > 0 || (!cur.ManualOverride && cur.Blocked)
		cur.OK = true
		cur.Error = ""
		cur.ConsecutiveFails = 0
		cur.CheckedAt = now
		if !cur.ManualOverride {
			cur.Blocked = false
		}
		if changed {
			s.dirty = true
		}
		return
	}

	if cur == nil {
		cur = &ModelHealth{Provider: provider, Model: model, OK: true}
		s.health[hk] = cur
	}
	cur.ConsecutiveFails++
	cur.CheckedAt = now
	if strings.TrimSpace(errText) != "" {
		cur.Error = strings.TrimSpace(errText)
	}
	if autoBlock && !cur.ManualOverride && cur.ConsecutiveFails >= failThreshold {
		cur.OK = false
		cur.Blocked = true
	}
	s.dirty = true
}

// SetModelBlocked manually blocks or restores a (provider, model) pair.
// When provider is "*", applies to all known entries of model (plus a wildcard guard).
func (s *Store) SetModelBlocked(provider, model string, blocked bool) []ModelHealth {
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	if s == nil || model == "" {
		return nil
	}
	if provider == "" {
		provider = "*"
	}

	now := s.now().UTC()
	targetModelLower := strings.ToLower(model)
	var updated []ModelHealth

	s.mu.Lock()
	if provider == "*" {
		matchedAny := false
		for _, h := range s.health {
			if h != nil && strings.ToLower(h.Model) == targetModelLower {
				matchedAny = true
				h.Blocked = blocked
				h.ManualOverride = blocked
				if !blocked {
					h.ConsecutiveFails = 0
					h.OK = true
					h.Error = ""
				}
				h.CheckedAt = now
				updated = append(updated, *h)
			}
		}
		if !matchedAny && blocked {
			hk := HealthKey("*", model)
			entry := &ModelHealth{
				Provider:       "*",
				Model:          model,
				OK:             false,
				Blocked:        true,
				ManualOverride: true,
				CheckedAt:      now,
			}
			s.health[hk] = entry
			updated = append(updated, *entry)
		} else if !blocked {
			delete(s.health, HealthKey("*", model))
		}
	} else {
		hk := HealthKey(provider, model)
		cur := s.health[hk]
		if cur == nil {
			cur = &ModelHealth{Provider: provider, Model: model, OK: !blocked}
			s.health[hk] = cur
		}
		cur.Provider = provider
		cur.Model = model
		cur.Blocked = blocked
		cur.ManualOverride = blocked
		if !blocked {
			cur.ConsecutiveFails = 0
			cur.OK = true
			cur.Error = ""
		}
		cur.CheckedAt = now
		updated = append(updated, *cur)
	}
	s.dirty = true
	s.mu.Unlock()

	_ = s.Flush()
	return updated
}

// UnblockAllModels clears blocked flags and failure counters across all models.
func (s *Store) UnblockAllModels() int {
	if s == nil {
		return 0
	}
	count := 0
	s.mu.Lock()
	for k, h := range s.health {
		if h == nil {
			continue
		}
		if h.Blocked || h.ManualOverride {
			count++
		}
		if h.Provider == "*" {
			delete(s.health, k)
			continue
		}
		h.Blocked = false
		h.ManualOverride = false
		h.ConsecutiveFails = 0
		h.OK = true
		h.Error = ""
	}
	if count > 0 {
		s.dirty = true
	}
	s.mu.Unlock()
	if count > 0 {
		_ = s.Flush()
	}
	return count
}

// ClearModelHealth deletes all recorded model health entries.
func (s *Store) ClearModelHealth() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.health = map[string]*ModelHealth{}
	s.dirty = true
	s.mu.Unlock()
	return s.Flush()
}

// ModelHealthList returns all recorded model health entries sorted by provider and model.
func (s *Store) ModelHealthList() []ModelHealth {
	if s == nil {
		return []ModelHealth{}
	}
	s.mu.RLock()
	out := make([]ModelHealth, 0, len(s.health))
	for _, h := range s.health {
		if h != nil {
			out = append(out, *h)
		}
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// ModelHealthFor returns the recorded ModelHealth for (provider, model), if any.
func (s *Store) ModelHealthFor(provider, model string) (ModelHealth, bool) {
	if s == nil {
		return ModelHealth{}, false
	}
	s.mu.RLock()
	h := s.health[HealthKey(provider, model)]
	if h == nil {
		h = s.health[HealthKey("*", model)]
	}
	if h == nil {
		s.mu.RUnlock()
		return ModelHealth{}, false
	}
	cp := *h
	s.mu.RUnlock()
	return cp, true
}

// IsProviderModelBlocked reports whether (provider, model) is currently marked blocked.
func (s *Store) IsProviderModelBlocked(provider, model string) bool {
	if s == nil || strings.TrimSpace(model) == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if w := s.health[HealthKey("*", model)]; w != nil && w.Blocked {
		return true
	}
	if strings.TrimSpace(provider) == "" {
		return false
	}
	if h := s.health[HealthKey(provider, model)]; h != nil && h.Blocked {
		return true
	}
	return false
}

// IsModelGloballyBlocked reports whether a model should be hidden from /v1/models:
// either a wildcard block exists, or every active provider serving the model is blocked.
func (s *Store) IsModelGloballyBlocked(model string, activeProviders []string) bool {
	model = strings.TrimSpace(model)
	if s == nil || model == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if w := s.health[HealthKey("*", model)]; w != nil && w.Blocked {
		return true
	}
	if len(activeProviders) == 0 {
		// Check if there are any entries for this model and all of them are blocked.
		target := strings.ToLower(model)
		found := 0
		blocked := 0
		for _, h := range s.health {
			if h != nil && strings.ToLower(h.Model) == target {
				found++
				if h.Blocked {
					blocked++
				}
			}
		}
		return found > 0 && found == blocked
	}
	checkedProviders := 0
	for _, p := range activeProviders {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		checkedProviders++
		h := s.health[HealthKey(p, model)]
		if h == nil || !h.Blocked {
			return false
		}
	}
	return checkedProviders > 0
}
