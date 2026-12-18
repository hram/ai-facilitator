package journal

import "database/sql"

func (j *Journal) MergeReplyThreads(chat int64) {
	j.Transaction(func(tx *sql.Tx) {
		hasThreads := Scalar[int](tx, `SELECT EXISTS(SELECT 1 FROM events WHERE chat=? AND topic<>0)
			OR EXISTS(SELECT 1 FROM memory_cursor WHERE chat=? AND topic<>0)
			OR EXISTS(SELECT 1 FROM discussion_memory WHERE chat=? AND topic<>0)
			OR EXISTS(SELECT 1 FROM step_records WHERE chat=? AND json_extract(payload,'$.topic')<>0)
			OR EXISTS(SELECT 1 FROM decisions WHERE chat=? AND json_extract(payload,'$.topic')<>0)`, chat, chat, chat, chat, chat)
		if hasThreads == 0 {
			return
		}

		// Stop the merged cursor before the first unprocessed event in any old lane.
		Exec(tx, `WITH progress AS MATERIALIZED (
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
		Exec(tx, "DELETE FROM memory_cursor WHERE chat=? AND topic<>0", chat)
		// Move the memory first so the trigger only invalidates actual edits.
		Exec(tx, `UPDATE discussion_memory SET topic=0,payload=json_set(payload,'$.topic',0) WHERE chat=? AND topic<>0`, chat)
		Exec(tx, `UPDATE events SET topic=NULL,payload=json_remove(payload,'$.topic')
			WHERE chat=? AND kind='message' AND topic<>0`, chat)
		Exec(tx, `UPDATE step_records SET payload=json_set(payload,'$.topic',0)
			WHERE chat=? AND json_extract(payload,'$.topic')<>0`, chat)
		Exec(tx, `UPDATE decisions SET payload=json_set(payload,'$.topic',0)
			WHERE chat=? AND json_extract(payload,'$.topic')<>0`, chat)
	})
}
