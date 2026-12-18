package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite"
)

type journal struct{ *sql.DB }

func open(path string) journal {
	if path == "" {
		path = ":memory:"
	} else {
		abs, err := filepath.Abs(path)
		check(err)
		path = (&url.URL{Scheme: "file", Path: abs, RawQuery: "_pragma=busy_timeout(5000)"}).String()
	}
	db, err := sql.Open("sqlite", path)
	check(err)
	db.SetMaxOpenConns(1)
	j := journal{db}
	exec(j, `
CREATE TABLE IF NOT EXISTS events (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    chat INTEGER NOT NULL,
    event_id TEXT NOT NULL,
    topic INTEGER,
    kind TEXT NOT NULL,
    payload TEXT NOT NULL,
    UNIQUE(chat,event_id)
);
CREATE TABLE IF NOT EXISTS decisions (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    chat INTEGER NOT NULL,
    spoken BOOLEAN NOT NULL,
    payload TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS step_records (
    chat INTEGER,
    record_id TEXT,
    updated_at INTEGER,
    payload TEXT,
    PRIMARY KEY(chat,record_id)
);
CREATE TABLE IF NOT EXISTS agreements (
    chat INTEGER NOT NULL,
    agreement_id TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    payload TEXT NOT NULL,
    PRIMARY KEY(chat,agreement_id)
);
CREATE TABLE IF NOT EXISTS polls (
    bot INTEGER PRIMARY KEY,
    next_update INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS controls (
    chat INTEGER PRIMARY KEY,
    paused BOOLEAN,
    enabled BOOLEAN,
    boundary INTEGER
);`)
	exec(j, memorySchema)
	exec(j, outboundSchema)
	return j
}

type connection interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

func exec(c connection, q string, a ...any) sql.Result {
	r, e := c.Exec(q, a...)
	check(e)
	return r
}

func scalar[T any](c connection, q string, a ...any) (v T) {
	err := c.QueryRow(q, a...).Scan(&v)
	if err != sql.ErrNoRows {
		check(err)
	}
	return
}

func rows[T any](j journal, q string, a ...any) (out []T) {
	r, e := j.Query("SELECT payload FROM "+q, a...)
	check(e)
	defer closeResource(r)
	for r.Next() {
		var raw string
		check(r.Scan(&raw))
		out = append(out, decode[T](raw))
	}
	check(r.Err())
	return
}

func (j journal) transaction(fn func(*sql.Tx)) {
	tx, e := j.Begin()
	check(e)
	defer func() {
		if err := tx.Rollback(); err != nil && err != sql.ErrTxDone {
			fmt.Fprintln(os.Stderr, "Ошибка отката транзакции:", err)
		}
	}()
	fn(tx)
	check(tx.Commit())
}

func (j journal) goals(chat int64) []Event {
	return rows[Event](j, "events WHERE chat=? AND kind='goal' ORDER BY sequence", chat)
}

func (j journal) goal(chat int64) Event {
	raw := scalar[string](j, "SELECT payload FROM events WHERE chat=? AND kind='goal' ORDER BY sequence DESC LIMIT 1", chat)
	if raw == "" {
		return Event{}
	}
	return decode[Event](raw)
}

func topicValue(t int64) any {
	if t == 0 {
		return nil
	}
	return t
}

func (j journal) history(chat, topic int64) []Event {
	h := rows[Event](j, "events WHERE chat=? AND topic IS ? AND kind='message' ORDER BY sequence", chat, topicValue(topic))
	sort.SliceStable(h, func(i, k int) bool { return h[i].UpdateId < h[k].UpdateId })
	return h
}

func (j journal) groupHistory(chat int64) []Event {
	return rows[Event](j, "events WHERE chat=? AND kind='message' ORDER BY sequence", chat)
}

func (j journal) steps(chat int64) []Step {
	ss := rows[Step](j, "step_records WHERE chat=? AND record_id LIKE 'S%' ORDER BY updated_at,rowid", chat)
	for i := range ss {
		if ss[i].State == "" {
			ss[i].State = "DRAFT"
		}
		if ss[i].Version == 0 {
			ss[i].Version = 1
		}
		if ss[i].Owner != "" && ss[i].OwnerName == "" {
			ss[i].OwnerName = scalar[string](j, `SELECT json_extract(payload,'$.authorName') FROM events
WHERE chat=? AND kind='message' AND json_extract(payload,'$.author')=?
AND coalesce(json_extract(payload,'$.authorName'),'')<>'' ORDER BY sequence DESC LIMIT 1`, chat, ss[i].Owner)
		}
	}
	return ss
}

func (j journal) feedback(chat int64) []Feedback {
	return rows[Feedback](j, "step_records WHERE chat=? AND record_id LIKE 'F%'", chat)
}

func (j journal) agreements(chat int64) []Agreement {
	return rows[Agreement](j, "agreements WHERE chat=? ORDER BY updated_at,rowid", chat)
}

func (j journal) decisions(chat int64) []Decision {
	return rows[Decision](j, "decisions WHERE chat=? ORDER BY sequence", chat)
}

func (j journal) record(d Decision) int64 {
	id, e := exec(j, "INSERT INTO decisions(chat,spoken,payload) VALUES(?,?,?)",
		d.Chat, d.Review.Verdict == "SPEAK", jsonText(d)).LastInsertId()
	check(e)
	return id
}

func put(c connection, e Event, edit bool) {
	q := "INSERT INTO events(chat,event_id,topic,kind,payload) VALUES(?,?,?,?,?) ON CONFLICT(chat,event_id) DO "
	if edit {
		q += "UPDATE SET payload=excluded.payload WHERE events.kind='message' AND events.topic IS excluded.topic"
	} else {
		q += "NOTHING"
	}
	exec(c, q, e.Chat, e.Id, topicValue(e.Topic), e.Kind, jsonText(e))
}

func (j journal) append(e Event) bool {
	raw := scalar[string](j, "SELECT payload FROM events WHERE chat=? AND event_id=?", e.Chat, e.Id)
	if raw != "" {
		require(jsonText(decode[Event](raw)) == jsonText(e), "Конфликт ID события в чате")
		return false
	}
	last := scalar[string](j, "SELECT payload FROM events WHERE chat=? ORDER BY sequence DESC LIMIT 1", e.Chat)
	require(last == "" || !instant(e.At).Before(instant(decode[Event](last).At)), "Событие раньше конца истории")
	put(j, e, false)
	return true
}

func (j journal) clean(chat int64, before time.Time) {
	j.transaction(func(tx *sql.Tx) {
		if before.IsZero() {
			for _, t := range []string{"events", "decisions", "controls", "step_records", "agreements", "discussion_memory", "memory_cursor", "outbound_messages"} {
				exec(tx, "DELETE FROM "+t+" WHERE chat=?", chat)
			}
			return
		}
		exec(tx, "DELETE FROM step_records WHERE chat=? AND updated_at<?", chat, before.Unix())
		exec(tx, "DELETE FROM agreements WHERE chat=? AND updated_at<?", chat, before.Unix())
		exec(tx, "DELETE FROM outbound_messages WHERE chat=? AND created_at<?", chat, before.Unix())
		for _, t := range []string{"events", "decisions"} {
			exec(tx, "DELETE FROM "+t+" WHERE chat=? AND julianday(json_extract(payload,'$.at'))<julianday(?)", chat, stamp(before))
		}
	})
}

func (j journal) enable(chat int64, on bool) {
	exec(j, "INSERT INTO controls(chat,enabled,paused,boundary) VALUES(?,?,false,-1)"+
		" ON CONFLICT(chat) DO UPDATE SET enabled=excluded.enabled", chat, on)
}

type control struct {
	enabled, paused bool
	boundary        int64
}

func (j journal) control(chat int64) (v control) {
	err := j.QueryRow("SELECT enabled,paused,boundary FROM controls WHERE chat=?", chat).Scan(&v.enabled, &v.paused, &v.boundary)
	if err != sql.ErrNoRows {
		check(err)
	}
	return
}

func (j journal) offset(bot int64) int64 {
	return scalar[int64](j, "SELECT next_update FROM polls WHERE bot=?", bot)
}
