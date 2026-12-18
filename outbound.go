package main

import (
	"fmt"
	"os"
	"time"
)

const outboundSchema = `
CREATE TABLE IF NOT EXISTS outbound_messages (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    chat INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    payload TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS outbound_messages_chat_sequence
    ON outbound_messages(chat, sequence DESC);
`

type outboundMessage struct {
	Chat        int64    `json:"chat"`
	Topic       int64    `json:"topic"`
	At          string   `json:"at"`
	Kind        string   `json:"kind"`
	ReplyTo     int64    `json:"replyTo"`
	MessageID   int64    `json:"messageId,omitempty"`
	Delivery    string   `json:"delivery"`
	Text        string   `json:"text"`
	Sources     []string `json:"sources,omitempty"`
	Diagnostics []string `json:"diagnostics,omitempty"`
}

func (j journal) outbound(chat int64, cutoff time.Time, count int) []outboundMessage {
	return rows[outboundMessage](j, `outbound_messages
        WHERE chat=? AND created_at>=? ORDER BY sequence DESC LIMIT ?`, chat, cutoff.Unix(), count)
}

func (b *bot) sendRecorded(kind string, topic, reply int64, text string, sources []string, diagnostics ...string) bool {
	now := b.now()
	entry := outboundMessage{
		Chat: b.chat, Topic: topic, At: stamp(now), Kind: kind, ReplyTo: reply,
		Delivery: "UNKNOWN", Text: text, Sources: sources, Diagnostics: diagnostics,
	}
	// Record the attempt before sending so a lost response does not imply failure.
	sequence, err := exec(b.db, `INSERT INTO outbound_messages(chat,created_at,payload) VALUES(?,?,?)`,
		entry.Chat, now.Unix(), jsonText(entry)).LastInsertId()
	check(err)

	entry.MessageID = b.send(topic, reply, text)
	if entry.MessageID <= 0 {
		fmt.Fprintln(os.Stderr, "Отправка не подтверждена. Автоматического повтора не будет.")
		return false
	}
	entry.Delivery = "SENT"
	exec(b.db, "UPDATE outbound_messages SET payload=? WHERE sequence=?", jsonText(entry), sequence)
	return true
}
