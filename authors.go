package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

func (m message) authorName() string {
	if m.Sender != nil {
		return ""
	}
	name := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, m.From.FirstName+" "+m.From.LastName)
	return limit(strings.Join(strings.Fields(name), " "), 96)
}

// Older messages lack a display name. Use one seen later for the same
// Telegram account in this topic, while preserving names recorded at the time.
func namesFromTopic(history []Event) []Event {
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

func withoutSourceNumbers(text string, ids []string) string {
	return plainCitation.ReplaceAllStringFunc(text, func(match string) string {
		citation := trim(match)
		values := strings.Split(citation[1:len(citation)-1], ",")
		for _, id := range values {
			if !slices.Contains(ids, trim(id)) {
				return match
			}
		}
		return ""
	})
}
