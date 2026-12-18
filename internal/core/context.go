package core

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	RecentContextMessages  = 40
	RelatedContextMessages = 10
	MaxHistoryMessages     = 1000
	MaxAnalystChars        = 400_000
)

func ContextWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// CompactHistory reserves space for the latest messages first, then adds a small
// number of older primary sources. Matching is local and scoped to the supplied history.
func (in Input) CompactHistory(history []Event) Input {
	in.Messages = nil
	in.ContextTruncated = true // Reserve space for the coverage indicator.
	recent := in.RecentHistory(Last(history, RecentContextMessages))
	selected := make(map[string]bool, len(recent)+RelatedContextMessages)
	for _, e := range recent {
		selected[e.Id] = true
	}
	remaining := MaxAnalystChars - utf8.RuneCountInString(JSONText(in))
	for _, e := range recent {
		remaining -= utf8.RuneCountInString(JSONText(e)) + 1
	}

	words := map[string]bool{}
	for _, text := range []string{in.Request, in.Goal} {
		for _, w := range ContextWords(text) {
			if utf8.RuneCountInString(w) >= 4 {
				words[w] = true
			}
		}
	}
	for _, e := range Last(recent, 3) {
		for _, w := range ContextWords(e.Text) {
			if utf8.RuneCountInString(w) >= 4 {
				words[w] = true
			}
		}
	}
	sources := map[string]bool{}
	for _, entry := range in.Memory {
		for _, id := range entry.Sources {
			sources[id] = true
		}
	}
	type match struct{ index, score int }
	var related []match
	older := history[:max(0, len(history)-RecentContextMessages)]
	anchors := map[int]bool{}
	if in.Period != nil && len(older) > 0 {
		// Cover the start of the period and evenly spaced intervals before the recent block.
		for i := range 8 {
			anchors[i*len(older)/8] = true
		}
	}
	for i, e := range older {
		score := 0
		if sources[e.Id] {
			score = 3
		}
		matched := map[string]bool{}
		for _, w := range ContextWords(e.Text) {
			if words[w] && !matched[w] {
				score++
				matched[w] = true
			}
		}
		if anchors[i] {
			score += 100_000
		}
		if score > 0 {
			related = append(related, match{i, score})
		}
	}
	slices.SortFunc(related, func(a, b match) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return b.index - a.index
	})
	added := 0
	for _, candidate := range related {
		if added == RelatedContextMessages || len(recent) == 0 {
			break
		}
		e := history[candidate.index]
		size := utf8.RuneCountInString(JSONText(e)) + 1
		if size <= remaining {
			selected[e.Id] = true
			added++
			remaining -= size
		}
	}
	for _, e := range history {
		if selected[e.Id] {
			in.Messages = append(in.Messages, e)
		}
	}
	in.ContextTruncated = len(in.Messages) < len(history)
	return in
}

// Keep a contiguous suffix. The empty array already accounts for both brackets.
// Measure serialized events so escaped characters consume their actual JSON space.
func (in Input) RecentHistory(history []Event) []Event {
	history = Last(history, MaxHistoryMessages)
	in.Messages = []Event{}
	remaining := MaxAnalystChars - utf8.RuneCountInString(JSONText(in))
	start := len(history)
	for start > 0 {
		size := utf8.RuneCountInString(JSONText(history[start-1]))
		if start < len(history) {
			size++ // comma between events
		}
		if size > remaining {
			break
		}
		remaining -= size
		start--
	}
	return history[start:]
}
