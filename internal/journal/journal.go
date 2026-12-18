package journal

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	"ai-facilitator/internal/core"

	_ "modernc.org/sqlite"
)

type Journal struct{ *sql.DB }

func Open(path string) *Journal {
	if path == "" {
		path = ":memory:"
	} else {
		abs, err := filepath.Abs(path)
		core.Check(err)
		path = (&url.URL{Scheme: "file", Path: abs, RawQuery: "_pragma=busy_timeout(5000)"}).String()
	}
	db, err := sql.Open("sqlite", path)
	core.Check(err)
	db.SetMaxOpenConns(1)
	j := &Journal{db}
	Exec(j, `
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
	Exec(j, memorySchema)
	Exec(j, outboundSchema)
	return j
}

type Connection interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

type Queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

func Exec(c Connection, q string, a ...any) sql.Result {
	r, e := c.Exec(q, a...)
	core.Check(e)
	return r
}

func Scalar[T any](c Connection, q string, a ...any) (v T) {
	err := c.QueryRow(q, a...).Scan(&v)
	if err != sql.ErrNoRows {
		core.Check(err)
	}
	return
}

func Rows[T any](j Queryer, q string, a ...any) (out []T) {
	r, e := j.Query("SELECT payload FROM "+q, a...)
	core.Check(e)
	defer core.CloseResource(r)
	for r.Next() {
		var raw string
		core.Check(r.Scan(&raw))
		out = append(out, core.Decode[T](raw))
	}
	core.Check(r.Err())
	return
}

func Put(c Connection, e core.Event, edit bool) {
	q := "INSERT INTO events(chat,event_id,topic,kind,payload) VALUES(?,?,?,?,?) ON CONFLICT(chat,event_id) DO "
	if edit {
		q += "UPDATE SET payload=excluded.payload WHERE events.kind='message' AND events.topic IS excluded.topic"
	} else {
		q += "NOTHING"
	}
	Exec(c, q, e.Chat, e.Id, TopicValue(e.Topic), e.Kind, core.JSONText(e))
}

func (j *Journal) Transaction(fn func(*sql.Tx)) {
	tx, e := j.Begin()
	core.Check(e)
	defer func() {
		if err := tx.Rollback(); err != nil && err != sql.ErrTxDone {
			fmt.Fprintln(os.Stderr, "Ошибка отката транзакции:", err)
		}
	}()
	fn(tx)
	core.Check(tx.Commit())
}

func (j *Journal) Goals(chat int64) []core.Event {
	return Rows[core.Event](j, "events WHERE chat=? AND kind='goal' ORDER BY sequence", chat)
}

func (j *Journal) Goal(chat int64) core.Event {
	raw := Scalar[string](j, "SELECT payload FROM events WHERE chat=? AND kind='goal' ORDER BY sequence DESC LIMIT 1", chat)
	if raw == "" {
		return core.Event{}
	}
	return core.Decode[core.Event](raw)
}

func TopicValue(t int64) any {
	if t == 0 {
		return nil
	}
	return t
}

func (j *Journal) History(chat, topic int64) []core.Event {
	h := Rows[core.Event](j, "events WHERE chat=? AND topic IS ? AND kind='message' ORDER BY sequence", chat, TopicValue(topic))
	sort.SliceStable(h, func(i, k int) bool { return h[i].UpdateId < h[k].UpdateId })
	return h
}

func (j *Journal) GroupHistory(chat int64) []core.Event {
	return Rows[core.Event](j, "events WHERE chat=? AND kind='message' ORDER BY sequence", chat)
}

func (j *Journal) Steps(chat int64) []core.Step {
	ss := Rows[core.Step](j, "step_records WHERE chat=? AND record_id LIKE 'S%' ORDER BY updated_at,rowid", chat)
	for i := range ss {
		if ss[i].State == "" {
			ss[i].State = "DRAFT"
		}
		if ss[i].Version == 0 {
			ss[i].Version = 1
		}
		if ss[i].Owner != "" && ss[i].OwnerName == "" {
			ss[i].OwnerName = Scalar[string](j, `SELECT json_extract(payload,'$.authorName') FROM events
WHERE chat=? AND kind='message' AND json_extract(payload,'$.author')=?
AND coalesce(json_extract(payload,'$.authorName'),'')<>'' ORDER BY sequence DESC LIMIT 1`, chat, ss[i].Owner)
		}
	}
	return ss
}

func (j *Journal) Feedback(chat int64) []core.Feedback {
	return Rows[core.Feedback](j, "step_records WHERE chat=? AND record_id LIKE 'F%'", chat)
}

func (j *Journal) Agreements(chat int64) []core.Agreement {
	return Rows[core.Agreement](j, "agreements WHERE chat=? ORDER BY updated_at,rowid", chat)
}

func (j *Journal) Decisions(chat int64) []core.Decision {
	return Rows[core.Decision](j, "decisions WHERE chat=? ORDER BY sequence", chat)
}

func (j *Journal) Record(d core.Decision) int64 {
	id, e := Exec(j, "INSERT INTO decisions(chat,spoken,payload) VALUES(?,?,?)",
		d.Chat, d.Review.Verdict == "SPEAK", core.JSONText(d)).LastInsertId()
	core.Check(e)
	return id
}

func (j *Journal) Append(e core.Event) bool {
	raw := Scalar[string](j, "SELECT payload FROM events WHERE chat=? AND event_id=?", e.Chat, e.Id)
	if raw != "" {
		core.Require(core.JSONText(core.Decode[core.Event](raw)) == core.JSONText(e), "Конфликт ID события в чате")
		return false
	}
	last := Scalar[string](j, "SELECT payload FROM events WHERE chat=? ORDER BY sequence DESC LIMIT 1", e.Chat)
	core.Require(last == "" || !core.Instant(e.At).Before(core.Instant(core.Decode[core.Event](last).At)), "Событие раньше конца истории")
	Put(j, e, false)
	return true
}

func (j *Journal) Clean(chat int64, before time.Time) {
	j.Transaction(func(tx *sql.Tx) {
		if before.IsZero() {
			for _, t := range []string{"events", "decisions", "controls", "step_records", "agreements", "discussion_memory", "memory_cursor", "outbound_messages"} {
				Exec(tx, "DELETE FROM "+t+" WHERE chat=?", chat)
			}
			return
		}
		Exec(tx, "DELETE FROM step_records WHERE chat=? AND updated_at<?", chat, before.Unix())
		Exec(tx, "DELETE FROM agreements WHERE chat=? AND updated_at<?", chat, before.Unix())
		Exec(tx, "DELETE FROM outbound_messages WHERE chat=? AND created_at<?", chat, before.Unix())
		for _, t := range []string{"events", "decisions"} {
			Exec(tx, "DELETE FROM "+t+" WHERE chat=? AND julianday(json_extract(payload,'$.at'))<julianday(?)", chat, core.Stamp(before))
		}
	})
}

func (j *Journal) Enable(chat int64, on bool) {
	Exec(j, "INSERT INTO controls(chat,enabled,paused,boundary) VALUES(?,?,false,-1)"+
		" ON CONFLICT(chat) DO UPDATE SET enabled=excluded.enabled", chat, on)
}

type Control struct {
	Enabled, Paused bool
	Boundary        int64
}

func (j *Journal) Control(chat int64) (v Control) {
	err := j.QueryRow("SELECT enabled,paused,boundary FROM controls WHERE chat=?", chat).Scan(&v.Enabled, &v.Paused, &v.Boundary)
	if err != sql.ErrNoRows {
		core.Check(err)
	}
	return
}

func (j *Journal) Offset(bot int64) int64 {
	return Scalar[int64](j, "SELECT next_update FROM polls WHERE bot=?", bot)
}
