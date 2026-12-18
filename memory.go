package main

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"slices"
	"time"
)

//go:embed prompts/memory-v1.txt
var memoryPrompt string

const (
	memoryBatchSize   = 40
	memoryContextSize = 20
)

const memorySchema = `
CREATE TABLE IF NOT EXISTS discussion_memory (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat INTEGER NOT NULL,
    topic INTEGER NOT NULL,
    goal TEXT NOT NULL,
    replaced_by INTEGER,
    payload TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS discussion_memory_scope ON discussion_memory(chat, topic, goal, id);
CREATE INDEX IF NOT EXISTS discussion_memory_replacement ON discussion_memory(replaced_by);
CREATE TABLE IF NOT EXISTS memory_cursor (
    chat INTEGER NOT NULL,
    topic INTEGER NOT NULL,
    goal TEXT NOT NULL,
    update_id INTEGER NOT NULL,
    PRIMARY KEY (chat,topic,goal)
);
CREATE TRIGGER IF NOT EXISTS memory_source_edited AFTER UPDATE OF payload ON events
WHEN OLD.kind='message' AND OLD.payload<>NEW.payload
BEGIN
    DELETE FROM discussion_memory WHERE chat=OLD.chat AND topic=coalesce(OLD.topic,0)
        AND OLD.event_id IN (SELECT value FROM json_each(discussion_memory.payload,'$.sources'));
END;
CREATE TRIGGER IF NOT EXISTS memory_source_deleted AFTER DELETE ON events
BEGIN
    DELETE FROM discussion_memory WHERE chat=OLD.chat AND (
        (OLD.kind='goal' AND goal=OLD.event_id)
        OR (OLD.kind='message' AND topic=coalesce(OLD.topic,0)
            AND OLD.event_id IN (SELECT value FROM json_each(discussion_memory.payload,'$.sources')))
    );
    DELETE FROM memory_cursor WHERE chat=OLD.chat AND OLD.kind='goal' AND goal=OLD.event_id;
END;
CREATE TRIGGER IF NOT EXISTS memory_replacement_deleted AFTER DELETE ON discussion_memory
BEGIN
    UPDATE discussion_memory SET replaced_by=OLD.replaced_by WHERE replaced_by=OLD.id;
END;
`

type memoryNote struct {
	Kind       string   `json:"kind"`
	Text       string   `json:"text"`
	Sources    []string `json:"sources"`
	Supersedes []int64  `json:"supersedes,omitempty"`
}

type memoryEntry struct {
	ID           int64  `json:"id"`
	Chat         int64  `json:"chat"`
	Topic        int64  `json:"topic"`
	Goal         string `json:"goal"`
	At           string `json:"at"`
	Confirmation string `json:"confirmation"`
	memoryNote
}

func (j journal) memoryEntries(k thread, goal string, count int) []memoryEntry {
	return rows[memoryEntry](j, `(
        SELECT json_set(payload,'$.id',id,'$.supersedes',NULL) AS payload
        FROM discussion_memory WHERE chat=? AND topic=? AND goal=? AND replaced_by IS NULL
        ORDER BY id DESC LIMIT ?
    )`, k.chat, k.topic, goal, count)
}

func (j journal) groupMemory(chat int64, goal string, count int) []memoryEntry {
	return rows[memoryEntry](j, `(
        SELECT json_set(payload,'$.id',id,'$.supersedes',NULL) AS payload
        FROM discussion_memory WHERE chat=? AND goal=? AND replaced_by IS NULL
        ORDER BY id DESC LIMIT ?
    )`, chat, goal, count)
}

func (j journal) memoryOffset(k thread, goal string) int64 {
	return scalar[int64](j, "SELECT update_id FROM memory_cursor WHERE chat=? AND topic=? AND goal=?", k.chat, k.topic, goal)
}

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

func (j journal) saveMemory(goal Event, topic, offset int64, messages []Event, notes []memoryNote) {
	j.transaction(func(tx *sql.Tx) {
		current := scalar[string](tx, "SELECT event_id FROM events WHERE chat=? AND kind='goal' ORDER BY sequence DESC LIMIT 1", goal.Chat)
		if current != goal.Id {
			return
		}
		cursor := scalar[int64](tx, "SELECT update_id FROM memory_cursor WHERE chat=? AND topic=? AND goal=?", goal.Chat, topic, goal.Id)
		if cursor != offset {
			return
		}
		for _, m := range messages {
			raw := scalar[string](tx, `SELECT payload FROM events WHERE chat=? AND topic IS ? AND event_id=? AND kind='message'`, goal.Chat, topicValue(topic), m.Id)
			if raw == "" || decode[Event](raw).UpdateId != m.UpdateId {
				return
			}
		}
		for _, note := range notes {
			entry := memoryEntry{Chat: goal.Chat, Topic: topic, Goal: goal.Id, Confirmation: "model_inferred", memoryNote: note}
			for _, m := range messages {
				if slices.Contains(note.Sources, m.Id) && (entry.At == "" || instant(m.At).After(instant(entry.At))) {
					entry.At = m.At
				}
			}
			id, err := exec(tx, `INSERT INTO discussion_memory(chat,topic,goal,payload) VALUES(?,?,?,?)`, goal.Chat, topic, goal.Id, jsonText(entry)).LastInsertId()
			check(err)
			for _, old := range note.Supersedes {
				exec(tx, `UPDATE discussion_memory SET replaced_by=? WHERE id=? AND chat=? AND topic=? AND goal=? AND replaced_by IS NULL`,
					id, old, goal.Chat, topic, goal.Id)
			}
		}
		exec(tx, `INSERT INTO memory_cursor(chat,topic,goal,update_id) VALUES(?,?,?,?)
            ON CONFLICT(chat,topic,goal) DO UPDATE SET update_id=excluded.update_id`,
			goal.Chat, topic, goal.Id, messages[len(messages)-1].UpdateId)
	})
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
		offset := b.db.memoryOffset(e.key(), goal.Id)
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
		in := Input{Goal: goal.Text, Criterion: goal.Criterion, Deadline: goal.Deadline, Now: stamp(now), Memory: b.db.memoryEntries(e.key(), goal.Id, memoryContextSize)}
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
