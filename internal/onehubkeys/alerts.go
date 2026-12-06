package onehubkeys

import (
	"sort"
	"strings"
	"time"

	"github.com/MoeForge/moego/ojson"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	log "github.com/sirupsen/logrus"
)

// Alert reasons that need the account owner to act outside the proxy.
const (
	AlertValidationRequired = "VALIDATION_REQUIRED"
	AlertTOSViolation       = "TOS_VIOLATION"
	// AlertPromptRejected is raised by the Antigravity executor when Google refuses a
	// third-party agent prompt (a 429 that is not a quota limit). It warns that the
	// account risks a Terms of Service suspension and stays until dismissed.
	AlertPromptRejected = "PROMPT_REJECTED"
)

// AccountAlert records an upstream credential problem that only the account owner
// can fix (for example Google asking to verify the account), together with the
// link the provider returned. It is cleared by the next successful request on the
// same credential or by an explicit dismissal (PROMPT_REJECTED only by dismissal).
type AccountAlert struct {
	AuthIndex    string    `json:"auth_index"`
	AuthID       string    `json:"auth_id,omitempty"`
	Provider     string    `json:"provider,omitempty"`
	Reason       string    `json:"reason"`
	Message      string    `json:"message,omitempty"`
	ActionURL    string    `json:"action_url,omitempty"`
	ActionText   string    `json:"action_text,omitempty"`
	LearnMoreURL string    `json:"learn_more_url,omitempty"`
	At           time.Time `json:"at"`
}

// ParseAccountAlert extracts an actionable google.rpc.ErrorInfo from an upstream error body.
func ParseAccountAlert(body string) *AccountAlert {
	body = strings.TrimSpace(body)
	if body == "" || (!strings.Contains(body, AlertValidationRequired) && !strings.Contains(body, AlertTOSViolation) && !strings.Contains(body, AlertPromptRejected)) {
		return nil
	}
	details := ojson.Get(body, "error.details")
	if !details.IsArray() {
		return nil
	}
	for _, d := range details.Array() {
		reason := strings.ToUpper(strings.TrimSpace(d.Get("reason").String()))
		meta := d.Get("metadata")
		switch reason {
		case AlertValidationRequired:
			return &AccountAlert{
				Reason:       reason,
				Message:      firstNonEmpty(meta.Get("validation_error_message").String(), ojson.Get(body, "error.message").String()),
				ActionURL:    safeURL(meta.Get("validation_url").String()),
				ActionText:   strings.TrimSpace(meta.Get("validation_url_link_text").String()),
				LearnMoreURL: safeURL(meta.Get("validation_learn_more_url").String()),
			}
		case AlertTOSViolation:
			return &AccountAlert{
				Reason:     reason,
				Message:    ojson.Get(body, "error.message").String(),
				ActionURL:  safeURL(meta.Get("appeal_url").String()),
				ActionText: strings.TrimSpace(meta.Get("appeal_url_link_text").String()),
			}
		case AlertPromptRejected:
			return &AccountAlert{
				Reason:  reason,
				Message: firstNonEmpty(meta.Get("alert_message").String(), ojson.Get(body, "error.message").String()),
			}
		}
	}
	return nil
}

// safeURL only keeps https links so the console never renders other schemes.
func safeURL(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(strings.ToLower(u), "https://") && !strings.ContainsAny(u, " \"'<>") {
		return u
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// recordAlertLocked updates alerts from one usage record. Caller holds s.mu.
func (s *Store) recordAlertLocked(record coreusage.Record) {
	idx := strings.TrimSpace(record.AuthIndex)
	if idx == "" {
		return
	}
	if !record.Failed {
		// A refused prompt is a warning about the account, not a broken credential:
		// later successful requests must not hide it.
		if a, ok := s.alerts[idx]; ok && a.Reason != AlertPromptRejected {
			delete(s.alerts, idx)
			s.dirty = true
		}
		return
	}
	alert := ParseAccountAlert(record.Fail.Body)
	if alert == nil {
		return
	}
	alert.AuthIndex = idx
	alert.AuthID = strings.TrimSpace(record.AuthID)
	alert.Provider = strings.TrimSpace(record.Provider)
	alert.At = record.RequestedAt
	if alert.At.IsZero() {
		alert.At = s.now()
	}
	s.alerts[idx] = alert
	s.dirty = true
}

// Alerts returns the current account alerts, newest first.
func (s *Store) Alerts() []AccountAlert {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AccountAlert, 0, len(s.alerts))
	for _, a := range s.alerts {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// AlertFor returns the alert of one credential, if any.
func (s *Store) AlertFor(authIndex string) *AccountAlert {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.alerts[authIndex]; a != nil {
		out := *a
		return &out
	}
	return nil
}

// SetAlert stores an alert detected outside the usage pipeline (for example a quota probe).
func (s *Store) SetAlert(alert AccountAlert) {
	if strings.TrimSpace(alert.AuthIndex) == "" {
		return
	}
	s.mu.Lock()
	a := alert
	s.alerts[alert.AuthIndex] = &a
	s.dirty = true
	s.mu.Unlock()
	if errFlush := s.Flush(); errFlush != nil {
		log.WithError(errFlush).Warn("onehub keys: failed to save account alert")
	}
}

// DismissAlert removes the alert of one credential.
func (s *Store) DismissAlert(authIndex string) error {
	s.mu.Lock()
	if _, ok := s.alerts[authIndex]; !ok {
		s.mu.Unlock()
		return nil
	}
	delete(s.alerts, authIndex)
	s.dirty = true
	s.mu.Unlock()
	return s.Flush()
}

// PruneAlerts drops alerts for credentials that no longer exist.
func (s *Store) PruneAlerts(existing map[string]struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for idx := range s.alerts {
		if _, ok := existing[idx]; !ok {
			delete(s.alerts, idx)
			s.dirty = true
		}
	}
}
