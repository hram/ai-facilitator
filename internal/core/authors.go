package core

import (
	"regexp"
	"slices"
	"strings"
)

// Older messages lack a display name. Use one seen later for the same
// Telegram account in this topic, while preserving names recorded at the time.
func NamesFromTopic(history []Event) []Event {
	names := make(map[string]string)
	for _, e := range history {
		if e.Author != "" && e.AuthorName != "" {
			names[e.Author] = e.AuthorName
		}
	}
	out := slices.Clone(history)
	for i := range out {
		if out[i].AuthorName == "" {
			out[i].AuthorName = names[out[i].Author]
		}
	}
	return out
}

var plainCitation = regexp.MustCompile(`[ \t]*\([0-9]+(?:[ \t]*,[ \t]*[0-9]+)*\)`)

func WithoutSourceNumbers(text string, ids []string) string {
	return plainCitation.ReplaceAllStringFunc(text, func(match string) string {
		citation := Trim(match)
		values := strings.Split(citation[1:len(citation)-1], ",")
		for _, id := range values {
			if !slices.Contains(ids, Trim(id)) {
				return match
			}
		}
		return ""
	})
}
