package journal

import (
	"time"

	"ai-facilitator/internal/core"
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

func (j *Journal) Outbound(chat int64, cutoff time.Time, count int) []core.OutboundMessage {
	return Rows[core.OutboundMessage](j, `outbound_messages
        WHERE chat=? AND created_at>=? ORDER BY sequence DESC LIMIT ?`, chat, cutoff.Unix(), count)
}
