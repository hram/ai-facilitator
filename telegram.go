package main

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
)

type message struct {
	Id    int64 `json:"message_id"`
	Topic int64 `json:"message_thread_id"`
	Chat  struct {
		Id       int64
		Type     string
		Username string
		IsForum  bool `json:"is_forum"`
	}
	From struct {
		Id        int64
		Bot       bool   `json:"is_bot"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	Sender   any `json:"sender_chat"`
	Entities []messageEntity
	Date     int64
	Edited   int64 `json:"edit_date"`
	Text     string
	Reply    struct {
		Id int64 `json:"message_id"`
	} `json:"reply_to_message"`
}
type update struct {
	Id      *int64 `json:"update_id"`
	Message *message
	Edit    *message `json:"edited_message"`
}
type bot struct {
	db                             journal
	id, chat                       int64
	active                         bool
	leaders                        map[string]bool
	username, provider, start, end string
	now                            func() time.Time
	started, cleanup               time.Time
	days                           int
	z                              *time.Location
	p                              policy
	m                              models
	memoryModel                    model
	memoryRetry                    map[int64]time.Time
	dialogue                       completion
	summaryModel                   model
	compact                        bool
	chatLayoutKnown                bool
	forum                          bool
	requests                       []dialogueRequest
	poll                           func(int64, int) ([]update, bool)
	send                           func(int64, int64, string) int64
}

func (b *bot) recent(e Event) bool { return !instant(e.At).Before(b.started) }

func (b *bot) eligible(e Event) bool {
	c := b.db.control(b.chat)
	return c.enabled && !c.paused && b.recent(e) && e.UpdateId > c.boundary
}

func (b *bot) command(e Event, human bool) change {
	text := trim(e.Text)
	leader := human && b.leaders[e.Author]
	if !strings.HasPrefix(text, "/") {
		if human {
			c := b.agreement(e, leader, "", "")
			if b.recent(e) || c.step != nil && one(c.step.State, "OPEN", "DONE", "BLOCKED") {
				return c
			}
		}
		return change{}
	}
	head := strings.Fields(text)[0]
	args := trim(text[len(head):])
	verb, to, has := strings.Cut(head, "@")
	verb = strings.ToLower(verb)
	if has && !strings.EqualFold(to, b.username) {
		return change{}
	}
	if verb == "/pause" {
		return change{pause: new(true)}
	}
	if !b.recent(e) && !one(verb, "/cancel", "/result", "/block", "/move", "/accept") {
		return change{}
	}
	g := b.db.goal(b.chat)
	switch verb {
	case "/resume":
		if leader {
			return change{pause: new(false)}
		}
		return say("Возобновить работу может только ведущий.")
	case "/goal":
		if args == "" {
			if g.Id == "" {
				return say("Цель ещё не задана.")
			}
			return say(fmt.Sprintf("Цель: %s\nКритерий: %s\nСрок: %s", g.Text, g.Criterion, instant(g.Deadline).In(b.z)))
		}
		if !leader {
			return say("Изменить цель может только ведущий.")
		}
		parts := strings.Split(args, "|")
		for i := range parts {
			parts[i] = trim(parts[i])
		}
		if len(parts) == 3 && parts[0] != "" && parts[1] != "" {
			due, err := time.Parse(time.RFC3339Nano, parts[2])
			if err == nil && due.After(b.now()) && due.After(instant(e.At)) {
				return change{
					reply: "Сохранена новая версия цели.",
					goal: &Event{
						Id: fmt.Sprint("goal-tg-",
							e.UpdateId), Chat: e.Chat, At: e.At, Kind: "goal",
						Author: e.Author, Text: parts[0], Criterion: parts[1], Deadline: stamp(due), UpdateId: e.UpdateId,
					},
				}
			}
		}
		return say("Формат: /goal цель | критерий | будущий срок ISO 8601 с часовым поясом")
	case "/status":
		state := "работаю"
		if b.db.control(b.chat).paused {
			state = "пауза"
		}
		var a []string
		ss := b.db.steps(e.Chat)
		for _, d := range b.db.past(e.Chat, true) {
			if d.Goal == g.Id && d.Topic == e.Topic && d.Delivery == "SENT" {
				q := fmt.Sprint("Q", d.UpdateId)
				label := "открыт"
				for _, s := range ss {
					if s.Question == q && s.State == "DONE" {
						label = "шаг завершён"
					}
				}
				a = append(a, q+" ("+label+") "+d.Question)
			}
		}
		slices.Reverse(a)
		for _, s := range ss {
			if s.Goal == g.Id && s.Topic == e.Topic && s.State == "BLOCKED" {
				a = append(a, s.Id+": "+s.Blocker)
			}
		}
		if len(a) == 0 {
			a = append(a, "нет")
		}
		return say("ACTIVE, " + state + ". Открытые вопросы по препятствиям: " + strings.Join(a, "\n"))
	case "/agreements", "/agreement", "/replace":
		if human {
			return b.teamAgreementAction(e, leader, verb, args)
		}
	case "/help":
		return say(fmt.Sprintf("Помогаю команде договариваться и двигаться к цели. "+
			"/pause останавливает вопросы и напоминания, "+
			"/resume доступна ведущему. "+
			"/goal — цель, /status — состояние. "+
			"Режимы по упоминанию: обычное обращение — фасилитация, "+
			"/analyze — проблемы и причины, /summary — сводка, /coach — развитие команды, "+
			"/retro — ретроспектива, /facilitate — помощь команде. "+
			"Договорённости команды: /agreement текст — предложить правило, "+
			"/agreements — активные правила, /agreements all — история. "+
			"/steps — шаги, /commitments — подтверждённые шаги, /step текст — черновик, "+
			"/edit S8 текст [| срок] — правка текста или срока, /due S8 срок — задать срок, "+
			"/feedback Qномер помогло|лишнее|исказил смысл — отзыв. "+
			"Сообщения хранятся локально %d дн., фрагменты получает %s. "+
			"Об ошибке сообщите ведущему со ссылкой на сообщение.", b.days, b.provider))
	case "/step", "/teamstep", "/steps", "/commitments", "/edit", "/due", "/confirm", "/reject", "/result",
		"/accept", "/discard", "/block", "/move", "/cancel", "/feedback":
		if human {
			return b.agreement(e, leader, verb, args)
		}
	}
	return change{}
}

func (b *bot) ingest(u update) {
	require(u.Id != nil, "Отсутствует update_id")
	id := *u.Id
	if id < b.db.offset(b.id) {
		return
	}
	m := u.Message
	if u.Edit != nil {
		m = u.Edit
	}
	var e Event
	var c change
	command := false
	if m != nil && m.Chat.Id == b.chat && one(m.Chat.Type, "group", "supergroup") &&
		m.From.Id != 0 && m.From.Id != b.id && m.Id > 0 && trim(m.Text) != "" {
		if !b.chatLayoutKnown || m.Chat.IsForum {
			b.applyChatLayout(m.Chat.IsForum)
		}
		topic := int64(0)
		if b.forum {
			topic = m.Topic
		}
		date := m.Date
		if m.Edited != 0 {
			date = m.Edited
		}
		at := time.Unix(date, 0)
		if !at.Before(plus(b.now(), -86400*b.days)) {
			e = Event{
				Id:         fmt.Sprint(m.Id),
				Chat:       b.chat,
				Topic:      topic,
				Author:     fmt.Sprint(m.From.Id),
				AuthorName: m.authorName(),
				Kind:       "message",
				At:         stamp(at),
				Text:       m.Text,
				UpdateId:   id,
			}
			if m.Reply.Id != 0 {
				e.ReplyTo = fmt.Sprint(m.Reply.Id)
			}
			if u.Edit != nil {
				b.cancelRequest(m.Id)
			}
			question, mentioned := m.mention(b.username)
			args, summary := summaryArgs(e.Text, b.username)
			facMode, facArgs, facMatched := facilitationArgs(e.Text, b.username)
			switch {
			case summary && b.active && b.summaryModel != nil:
				command = true
				if u.Edit != nil {
					e.Text = "[сообщение заменено командой]"
					command = false
				} else if m.Sender == nil && !m.From.Bot && b.eligible(e) {
					b.requests = append(b.requests, dialogueRequest{event: e, messageID: m.Id, question: args, linkPrefix: m.linkPrefix(), summary: true})
				}
			case facMatched && b.active && b.dialogue != nil:
				command = true
				if u.Edit != nil {
					e.Text = "[сообщение заменено командой]"
					command = false
				} else if m.Sender == nil && !m.From.Bot && b.eligible(e) {
					b.requests = append(b.requests, dialogueRequest{event: e, messageID: m.Id, question: facArgs, linkPrefix: m.linkPrefix(), mode: facMode})
				}
			case mentioned && !strings.HasPrefix(trim(e.Text), "/"):
				command = true
				if u.Edit != nil {
					e.Text = "[сообщение заменено обращением к боту]"
					command = false
				} else if b.active && b.dialogue != nil && m.Sender == nil && !m.From.Bot && b.eligible(e) {
					b.requests = append(b.requests, dialogueRequest{event: e, messageID: m.Id, question: question, linkPrefix: m.linkPrefix()})
				}
			case b.active:
				command = strings.HasPrefix(trim(e.Text), "/")
				if u.Edit == nil {
					c = b.command(e, m.Sender == nil && !m.From.Bot)
				} else if command {
					e.Text = "[сообщение заменено командой]"
					command = false
				}
			}
		}
	}
	// The cursor and every change it acknowledges must survive a restart together.
	b.db.transaction(func(tx *sql.Tx) {
		if e.Id != "" && !command {
			put(tx, e, u.Edit != nil)
		}
		if c.goal != nil {
			put(tx, *c.goal, false)
		}
		if c.pause != nil {
			exec(tx, "UPDATE controls SET paused=?,boundary=? WHERE chat=?", *c.pause, id, b.chat)
		}
		save := func(key string, value any) {
			exec(tx, "INSERT OR REPLACE INTO step_records(chat,record_id,updated_at,payload) VALUES(?,?,?,?)",
				b.chat, key, b.now().Unix(), jsonText(value))
		}
		if s := c.step; s != nil {
			save(s.Id, s)
		}
		if f := c.feedback; f != nil {
			save("F-"+f.Question+"-"+f.Author, f)
		}
		for _, a := range c.agreements {
			exec(tx, `INSERT INTO agreements(chat,agreement_id,updated_at,payload) VALUES(?,?,?,?)
ON CONFLICT(chat,agreement_id) DO UPDATE SET updated_at=excluded.updated_at,payload=excluded.payload`,
				b.chat, a.Id, b.now().Unix(), jsonText(a))
		}
		exec(tx, "INSERT OR REPLACE INTO polls(bot,next_update) VALUES(?,?)", b.id, id+1)
	})
	if c.reply != "" && b.recent(e) {
		ctrl := b.db.control(b.chat)
		if ctrl.enabled && (command || !ctrl.paused) {
			kind := "agreement"
			if command {
				kind = "command"
			}
			b.sendRecorded(kind, e.Topic, m.Id, limit(c.reply, 4000), nil)
		}
	}
}

func (b *bot) receive(timeout int) bool {
	for {
		batch, ok := b.poll(b.db.offset(b.id), timeout)
		if !ok {
			return false
		}
		for _, u := range batch {
			b.ingest(u)
		}
		if len(batch) < 100 {
			return true
		}
		timeout = 0
	}
}

func (s Step) reminderDue(now time.Time) bool {
	return s.State == "OPEN" && s.Pending == "" &&
		s.Reminder != "" && s.Consent != "" && s.Confirmation != "" &&
		s.Claimed != s.timerKey() && !instant(s.Reminder).After(now)
}

func (b *bot) reminders() {
	now := b.now()
	g := b.db.goal(b.chat)
	if g.Id == "" || !instant(g.Deadline).After(now) {
		return
	}
	for _, s := range b.db.steps(b.chat) {
		if s.Goal != g.Id || !s.reminderDue(now) {
			continue
		}
		claimed := false
		b.db.transaction(func(tx *sql.Tx) {
			raw := scalar[string](tx, "SELECT payload FROM step_records WHERE chat=? AND record_id=?", b.chat, s.Id)
			if raw == "" {
				return
			}
			current := decode[Step](raw)
			if current.Version == 0 {
				current.Version = 1
			}
			if jsonText(current) != jsonText(s) {
				return
			}
			s.Claimed = s.timerKey()
			n, err := exec(tx, `UPDATE step_records SET payload=? WHERE chat=? AND record_id=? AND payload=?
AND EXISTS(SELECT 1 FROM controls WHERE chat=? AND enabled AND NOT paused)
AND (SELECT event_id FROM events WHERE chat=? AND kind='goal' ORDER BY sequence DESC LIMIT 1)=?`,
				jsonText(s), b.chat, s.Id, raw, b.chat, b.chat, g.Id).RowsAffected()
			check(err)
			claimed = n == 1
		})
		if claimed {
			b.sendRecorded("reminder", s.Topic, number(s.Confirmation), s.Id+": какой результат по шагу «"+limit(s.Text, 300)+"»?", nil)
		}
	}
}

func (b *bot) step(timeout int) bool {
	if !b.receive(timeout) {
		return false
	}
	now := b.now()
	if !now.Before(b.cleanup) {
		b.db.clean(b.chat, plus(now, -86400*b.days))
		b.cleanup = plus(now, 3600)
	}
	if b.active {
		if !b.answerRequests() {
			return false
		}
		now = b.now()
		b.reminders()
	}
	latest := rows[Event](b.db, `(
        SELECT payload, sequence, row_number() OVER (
            PARTITION BY topic ORDER BY json_extract(payload,'$.updateId') DESC, sequence DESC
        ) AS position
        FROM events WHERE chat=? AND kind='message' AND json_extract(payload,'$.updateId') IS NOT NULL
    ) WHERE position=1 ORDER BY sequence`, b.chat)
	lastDecision := map[int64]Decision{}
	for _, d := range rows[Decision](b.db, `decisions WHERE sequence IN (
        SELECT max(sequence) FROM decisions WHERE chat=? GROUP BY json_extract(payload,'$.topic')
    )`, b.chat) {
		lastDecision[d.Topic] = d
	}
	for _, e := range latest {
		g := b.db.goal(b.chat)
		beforeGoal := g.Id != "" && (instant(e.At).Before(instant(g.At)) ||
			(g.UpdateId != 0 && e.UpdateId <= g.UpdateId))
		if beforeGoal || (b.active && !b.eligible(e)) {
			continue
		}
		attempt := 0
		due := plus(instant(e.At), b.p.Pause)
		if d, found := lastDecision[e.Topic]; found && d.UpdateId == e.UpdateId {
			if d.RetryAt == "" {
				continue
			}
			due = instant(d.RetryAt)
			attempt = d.Attempt + 1
		}
		if due.After(now) {
			continue
		}
		h := b.db.history(e.Chat, e.Topic)
		if len(h) == 0 || h[len(h)-1].UpdateId != e.UpdateId {
			continue
		}
		if b.active {
			skip := false
			for _, s := range b.db.steps(e.Chat) {
				if s.Goal != g.Id || s.Topic != e.Topic {
					continue
				}
				if slices.Contains(s.Sources, e.Id) {
					skip = true
				}
				if s.Confirmation != "" && s.State != "CANCELLED" {
					e.ConfirmedDecisions = append(e.ConfirmedDecisions, limit(s.Id+" "+s.State+" "+s.Text, 500))
				}
			}
			if skip {
				continue
			}
			e.ConfirmedDecisions = last(e.ConfirmedDecisions, 10)
			if g.Id != "" {
				h = slices.DeleteFunc(h, func(v Event) bool {
					if g.UpdateId != 0 {
						return v.UpdateId <= g.UpdateId
					}
					return instant(v.At).Before(instant(g.At))
				})
			}
		}
		past := b.db.past(e.Chat, b.active)
		var prepare func(Input, []Event) Input
		if b.compact {
			prepare = func(in Input, history []Event) Input {
				in.Memory = b.topicMemory(e.key(), g.Id, history)
				in.Progress = b.contextSteps(e.key(), g.Id)
				return in.compactHistory(history)
			}
		}
		d := proposeContext(b.m, g, h, e, now, past, prepare)
		// Telegram can accumulate edits, commands and replies during either LLM call.
		if !b.receive(0) {
			return false
		}
		current := b.db.history(e.Chat, e.Topic)
		if len(current) == 0 || current[len(current)-1].UpdateId != e.UpdateId ||
			b.db.goal(b.chat).Id != g.Id || b.active && !b.eligible(e) ||
			!sameSources(d.Review.Sources, h, current) && d.Review.Verdict == "SPEAK" {
			d.deny("STALE")
			d.Review.Sources = []string{e.Id}
			b.db.record(d)
			continue
		}
		b.p.finish(&d, attempt, h, past, b.z)
		if b.active && d.Review.Verdict == "SPEAK" {
			b.deliver(d, g, h)
		} else {
			b.db.record(d)
		}
	}
	b.refreshMemory(latest)
	return true
}

func (b *bot) deliver(d Decision, g Event, h []Event) {
	now := b.now()
	local := now.In(b.z)
	clock := local.Format("15:04")
	d.At = stamp(now)
	switch {
	case g.Deadline == "" || !instant(g.Deadline).After(now):
		d.deny("GOAL_CHANGED")
	case local.Weekday() == time.Sunday || local.Weekday() == time.Saturday || clock < b.start || clock >= b.end:
		d.deny("OUTSIDE_HOURS")
	default:
		b.p.restrict(&d, h, b.db.past(d.Chat, true), b.z)
	}
	if d.Review.Verdict != "SPEAK" {
		b.db.record(d)
		return
	}
	var reply int64
	for _, v := range h {
		if slices.Contains(d.Review.Sources, v.Id) {
			reply = number(v.Id)
		}
	}
	d.Delivery = "UNKNOWN"
	id := b.db.record(d)
	if b.sendRecorded("initiative", d.Topic, reply, d.Question, d.Review.Sources) {
		d.Delivery = "SENT"
		exec(b.db, "UPDATE decisions SET payload=? WHERE sequence=?", jsonText(d), id)
	}
}
