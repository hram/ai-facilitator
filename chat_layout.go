package main

import "database/sql"

func (b *bot) detectChatLayout(endpoint string) {
	var response struct {
		Ok     bool
		Result struct {
			ID      int64
			Type    string
			IsForum bool `json:"is_forum"`
		}
	}
	if post(endpoint+"getChat", map[string]int64{"chat_id": b.chat}, nil, 8, &response) == 200 &&
		response.Ok && response.Result.ID == b.chat && one(response.Result.Type, "group", "supergroup") {
		b.applyChatLayout(response.Result.IsForum)
	}
}

func (b *bot) applyChatLayout(isForum bool) {
	if b.chatLayoutKnown && b.forum == isForum {
		return
	}
	if !isForum {
		b.db.mergeReplyThreads(b.chat)
	}
	b.chatLayoutKnown = true
	b.forum = isForum
}

func (j journal) mergeReplyThreads(chat int64) {
	j.transaction(func(tx *sql.Tx) {
		hasThreads := scalar[int](tx, `SELECT EXISTS(SELECT 1 FROM events WHERE chat=? AND topic<>0)
			OR EXISTS(SELECT 1 FROM memory_cursor WHERE chat=? AND topic<>0)
			OR EXISTS(SELECT 1 FROM discussion_memory WHERE chat=? AND topic<>0)
			OR EXISTS(SELECT 1 FROM step_records WHERE chat=? AND json_extract(payload,'$.topic')<>0)
			OR EXISTS(SELECT 1 FROM decisions WHERE chat=? AND json_extract(payload,'$.topic')<>0)`, chat, chat, chat, chat, chat)
		if hasThreads == 0 {
			return
		}

		// Stop the merged cursor before the first unprocessed event in any old lane.
		exec(tx, `WITH progress AS MATERIALIZED (
			SELECT g.event_id goal,
			       MIN(CASE WHEN json_extract(e.payload,'$.updateId')>coalesce(mc.update_id,0)
			           THEN json_extract(e.payload,'$.updateId') END) first_pending,
			       MAX(json_extract(e.payload,'$.updateId')) newest
			FROM events g
			JOIN events e ON e.chat=g.chat AND e.kind='message'
			  AND julianday(json_extract(e.payload,'$.at'))>=julianday(json_extract(g.payload,'$.at'))
			  AND json_extract(e.payload,'$.updateId')>coalesce(json_extract(g.payload,'$.updateId'),0)
			LEFT JOIN memory_cursor mc ON mc.chat=g.chat AND mc.goal=g.event_id AND mc.topic=coalesce(e.topic,0)
			WHERE g.chat=? AND g.kind='goal'
			GROUP BY g.event_id
		)
		INSERT INTO memory_cursor(chat,topic,goal,update_id)
		SELECT ?,0,goal,coalesce(first_pending-1,newest) FROM progress WHERE newest IS NOT NULL
		ON CONFLICT(chat,topic,goal) DO UPDATE SET update_id=excluded.update_id`, chat, chat)
		exec(tx, "DELETE FROM memory_cursor WHERE chat=? AND topic<>0", chat)
		// Move the memory first so the trigger only invalidates actual edits.
		exec(tx, `UPDATE discussion_memory SET topic=0,payload=json_set(payload,'$.topic',0) WHERE chat=? AND topic<>0`, chat)
		exec(tx, `UPDATE events SET topic=NULL,payload=json_remove(payload,'$.topic')
			WHERE chat=? AND kind='message' AND topic<>0`, chat)
		exec(tx, `UPDATE step_records SET payload=json_set(payload,'$.topic',0)
			WHERE chat=? AND json_extract(payload,'$.topic')<>0`, chat)
		exec(tx, `UPDATE decisions SET payload=json_set(payload,'$.topic',0)
			WHERE chat=? AND json_extract(payload,'$.topic')<>0`, chat)
	})
}
