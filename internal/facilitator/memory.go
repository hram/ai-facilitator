package facilitator

import (
	"fmt"
	"os"
	"slices"
	"time"
)

const (
	memoryBatchSize   = 40
	memoryContextSize = 20
)

func memoryNotes(raw string, prior []memoryEntry, messages []Event) ([]memoryNote, bool) {
	var result struct{ Items []memoryNote }
	if !strict(raw, &result) || result.Items == nil || len(result.Items) > 8 {
		return nil, false
	}
	replaced := map[int64]bool{}
	for i, note := range result.Items {
		result.Items[i].Text = trim(note.Text)
		if !one(note.Kind, "fact", "decision", "rejection", "disagreement", "open_question", "hypothesis", "result") ||
			trim(note.Text) == "" || len([]rune(note.Text)) > 500 || len(note.Sources) > 5 ||
			!evidence(note.Sources, messages) || len(note.Supersedes) > 5 {
			return nil, false
		}
		for _, id := range note.Supersedes {
			if replaced[id] || !slices.ContainsFunc(prior, func(e memoryEntry) bool { return e.ID == id }) {
				return nil, false
			}
			replaced[id] = true
		}
	}
	return result.Items, true
}

func (b *bot) refreshMemory(latest []Event) {
	if b.memoryModel == nil || b.active && (!b.db.control(b.chat).enabled || b.db.control(b.chat).paused) {
		return
	}
	goal := b.db.goal(b.chat)
	if goal.Id == "" {
		return
	}
	now := b.now()
	for _, e := range latest {
		offset := b.db.memoryOffset(e.Key(), goal.Id)
		if e.UpdateId <= offset || now.Before(b.memoryRetry[e.Topic]) || plus(instant(e.At), b.p.Pause).After(now) {
			continue
		}
		messages := slices.DeleteFunc(b.db.history(b.chat, e.Topic), func(m Event) bool {
			return m.UpdateId <= offset || m.UpdateId <= goal.UpdateId ||
				instant(m.At).Before(instant(goal.At)) || instant(m.At).Before(plus(now, -b.days*86400))
		})
		if len(messages) == 0 {
			continue
		}
		in := Input{Goal: goal.Text, Criterion: goal.Criterion, Deadline: goal.Deadline, Now: stamp(now), Memory: b.db.memoryEntries(e.Key(), goal.Id, memoryContextSize)}
		in.Messages = messages[:min(len(messages), memoryBatchSize)]
		raw, ok := b.memoryModel(in)
		notes, valid := memoryNotes(raw, in.Memory, in.Messages)
		if !ok || !valid {
			if b.memoryRetry == nil {
				b.memoryRetry = map[int64]time.Time{}
			}
			b.memoryRetry[e.Topic] = now.Add(5 * time.Minute)
			fmt.Fprintln(os.Stderr, "Не удалось обновить память обсуждения. Повтор через пять минут.")
			return
		}
		b.db.saveMemory(goal, e.Topic, offset, in.Messages, notes)
		return
	}
}
