package bgphe

import "strings"

// withSourceBracket appends " (reason)" when name is non-empty, otherwise returns reason alone.
// Matches RIPE Atlas-only naming (e.g. "Pacific Community (RIPE Atlas only)").
func withSourceBracket(name, reason string) string {
	reason = strings.TrimSpace(reason)
	name = strings.TrimSpace(name)
	if reason == "" {
		return name
	}
	tag := " (" + reason + ")"
	if name == "" || name == reason {
		return reason
	}
	if strings.HasSuffix(name, tag) {
		return name
	}
	return name + tag
}
