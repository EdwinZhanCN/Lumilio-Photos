package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

// RedactPath is what a support bundle shows in place of a host path: a short
// digest, stable per path, so two events about one path still correlate
// (legacy: api/storage/diagnostics.go redactSupportPath).
func RedactPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(path))
	return "<redacted:" + hex.EncodeToString(digest[:6]) + ">"
}

var supportPathPattern = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*:/+|\\\\|(?:^|[[:space:]\(\[\{"'=,:;])[a-z]:[\\/]|(?:^|[[:space:]\(\[\{"'=,:;])/[^/])`)

func containsPath(value string) bool {
	t := strings.TrimSpace(value)
	if strings.HasPrefix(t, "/") || strings.HasPrefix(t, `\\`) {
		return true
	}
	if len(t) >= 3 && t[1] == ':' && (t[2] == '\\' || t[2] == '/') {
		return true
	}
	return supportPathPattern.MatchString(value)
}

func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, c := range t {
			t[k] = redactValue(c)
		}
		return t
	case []any:
		for i, c := range t {
			t[i] = redactValue(c)
		}
		return t
	case string:
		if containsPath(t) {
			return RedactPath(t)
		}
		return t
	}
	return v
}

// RedactDetails redacts every string of an audit event's details that holds a
// path; details that are not JSON become `{"redacted":true}`.
func RedactDetails(details []byte) json.RawMessage {
	if len(details) == 0 {
		return details
	}
	var v any
	if err := json.Unmarshal(details, &v); err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	out, err := json.Marshal(redactValue(v))
	if err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	return out
}
