package upstream

import "strings"

// GoogleBaseURL is the only Google API origin for chat and image requests.
const GoogleBaseURL = "https://generativelanguage.googleapis.com"

// Recognize both AI Studio auth keys and legacy API keys, including malformed
// copies. A Google credential pasted into the OpenAI profile stays local.
func LooksLikeGoogleKey(key string) bool {
	key = strings.Trim(strings.TrimSpace(key), "\"'")
	return strings.HasPrefix(key, "AQ.") || strings.HasPrefix(key, "AIza")
}

// ValidGeminiKey checks the envelope only. Google validates the credential.
func ValidGeminiKey(key string) bool {
	if len(key) < 12 || len(key) > 4096 || !LooksLikeGoogleKey(key) {
		return false
	}
	for _, c := range key {
		if c < 33 || c > 126 || c == '"' || c == '\'' || c == ',' {
			return false
		}
	}
	return true
}
