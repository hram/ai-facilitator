package journal

import (
	"database/sql"
	"slices"

	"ai-facilitator/internal/core"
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

func (j *Journal) MemoryEntries(chat, topic int64, goal string, count int) []core.MemoryEntry {
	return Rows[core.MemoryEntry](j, `(
        SELECT json_set(payload,'$.id',id,'$.supersedes',NULL) AS payload
        FROM discussion_memory WHERE chat=? AND topic=? AND goal=? AND replaced_by IS NULL
        ORDER BY id DESC LIMIT ?
    )`, chat, topic, goal, count)
}

func (j *Journal) GroupMemory(chat int64, goal string, count int) []core.MemoryEntry {
	return Rows[core.MemoryEntry](j, `(
        SELECT json_set(payload,'$.id',id,'$.supersedes',NULL) AS payload
        FROM discussion_memory WHERE chat=? AND goal=? AND replaced_by IS NULL
        ORDER BY id DESC LIMIT ?
    )`, chat, goal, count)
}

func (j *Journal) MemoryOffset(chat, topic int64, goal string) int64 {
	return Scalar[int64](j, "SELECT update_id FROM memory_cursor WHERE chat=? AND topic=? AND goal=?", chat, topic, goal)
}

func (j *Journal) SaveMemory(goal core.Event, topic, offset int64, messages []core.Event, notes []core.MemoryNote) {
	j.Transaction(func(tx *sql.Tx) {
		current := Scalar[string](tx, "SELECT event_id FROM events WHERE chat=? AND kind='goal' ORDER BY sequence DESC LIMIT 1", goal.Chat)
		if current != goal.Id {
			return
		}
		cursor := Scalar[int64](tx, "SELECT update_id FROM memory_cursor WHERE chat=? AND topic=? AND goal=?", goal.Chat, topic, goal.Id)
		if cursor != offset {
			return
		}
		for _, m := range messages {
			raw := Scalar[string](tx, `SELECT payload FROM events WHERE chat=? AND topic IS ? AND event_id=? AND kind='message'`, goal.Chat, TopicValue(topic), m.Id)
			if raw == "" || core.Decode[core.Event](raw).UpdateId != m.UpdateId {
				return
			}
		}
		for _, note := range notes {
			entry := core.MemoryEntry{
				Chat: goal.Chat, Topic: topic, Goal: goal.Id, Confirmation: "model_inferred",
				Kind: note.Kind, Text: note.Text, Sources: note.Sources, Supersedes: note.Supersedes,
			}
			for _, m := range messages {
				if slices.Contains(note.Sources, m.Id) && (entry.At == "" || core.Instant(m.At).After(core.Instant(entry.At))) {
					entry.At = m.At
				}
			}
			id, err := Exec(tx, `INSERT INTO discussion_memory(chat,topic,goal,payload) VALUES(?,?,?,?)`, goal.Chat, topic, goal.Id, core.JSONText(entry)).LastInsertId()
			core.Check(err)
			for _, old := range note.Supersedes {
				Exec(tx, `UPDATE discussion_memory SET replaced_by=? WHERE id=? AND chat=? AND topic=? AND goal=? AND replaced_by IS NULL`,
					id, old, goal.Chat, topic, goal.Id)
			}
		}
		Exec(tx, `INSERT INTO memory_cursor(chat,topic,goal,update_id) VALUES(?,?,?,?)
            ON CONFLICT(chat,topic,goal) DO UPDATE SET update_id=excluded.update_id`,
			goal.Chat, topic, goal.Id, messages[len(messages)-1].UpdateId)
	})
}
