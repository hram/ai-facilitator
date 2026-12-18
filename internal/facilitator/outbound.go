package facilitator

import (
	"fmt"
	"os"
)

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
