package main

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	recentContextMessages  = 40
	relatedContextMessages = 10
)

type contextStep struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Text    string `json:"text"`
	Result  string `json:"result,omitempty"`
	Blocker string `json:"blocker,omitempty"`
}

func (b *bot) contextSteps(k thread, goal string) []contextStep {
	if goal == "" {
		return nil
	}
	var progress []contextStep
	for _, step := range b.db.steps(k.chat) {
		if step.Goal != goal || step.Topic != k.topic || step.Confirmation == "" {
			continue
		}
		progress = append(progress, contextStep{step.Id, step.State, limit(step.Text, 300), limit(step.Result, 300), limit(step.Blocker, 300)})
	}
	return last(progress, 10)
}

func contextWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// compactHistory reserves space for the latest messages first, then adds a small
// number of older primary sources. Matching is local and scoped to the supplied history.
func (in Input) compactHistory(history []Event) Input {
	in.Messages = nil
	in.ContextTruncated = true // Reserve space for the coverage indicator.
	recent := in.recentHistory(last(history, recentContextMessages))
	selected := make(map[string]bool, len(recent)+relatedContextMessages)
	for _, e := range recent {
		selected[e.Id] = true
	}
	remaining := maxAnalystChars - utf8.RuneCountInString(jsonText(in))
	for _, e := range recent {
		remaining -= utf8.RuneCountInString(jsonText(e)) + 1
	}

	words := map[string]bool{}
	for _, text := range []string{in.Request, in.Goal} {
		for _, w := range contextWords(text) {
			if utf8.RuneCountInString(w) >= 4 {
				words[w] = true
			}
		}
	}
	for _, e := range last(recent, 3) {
		for _, w := range contextWords(e.Text) {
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
	older := history[:max(0, len(history)-recentContextMessages)]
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
		for _, w := range contextWords(e.Text) {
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
		if added == relatedContextMessages || len(recent) == 0 {
			break
		}
		e := history[candidate.index]
		size := utf8.RuneCountInString(jsonText(e)) + 1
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
