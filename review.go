package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

type thread struct{ chat, topic int64 }

func (e Event) key() thread { return thread{e.Chat, e.Topic} }

type policy struct{ Pause, Interval, Daily, Obstacle, Retry, Retries, Latency int }

func defaults() policy { return policy{60, 1800, 3, 1, 60, 1, 0} }

func policyEnv() policy {
	p := defaults()
	for _, v := range []struct {
		k        string
		ptr      *int
		min, max int
	}{
		{"PAUSE_SECONDS", &p.Pause, 1, 1e9},
		{"INTERVAL_SECONDS", &p.Interval, 0, 1e9},
		{"DAILY_LIMIT", &p.Daily, 1, 1e9},
		{"OBSTACLE_LIMIT", &p.Obstacle, 1, 1e9},
		{"RETRY_SECONDS", &p.Retry, 1, 1e9},
		{"MAX_RETRIES", &p.Retries, 0, 100},
		{"REPLAY_LATENCY_SECONDS", &p.Latency, 0, 1e9},
	} {
		*v.ptr = setting(v.k, *v.ptr, v.min, v.max)
	}
	return p
}

func plus(t time.Time, n int) time.Time { return t.Add(time.Duration(n) * time.Second) }

func (d *Decision) deny(reason string) {
	d.Review.Verdict = "SILENT"
	d.Review.Reason = reason
	d.Question = ""
	d.RetryAt = ""
}

func (p policy) restrict(d *Decision, h []Event, past []Decision, z *time.Location) {
	now := instant(d.At)
	today, same := 0, 0
	recent := false
	var prev time.Time
	for _, v := range past {
		t := instant(v.At)
		if t.In(z).Format(time.DateOnly) == now.In(z).Format(time.DateOnly) {
			today++
		}
		if plus(t, p.Interval).After(now) {
			recent = true
		}
		if v.Goal == d.Goal && v.Review.Obstacle == d.Review.Obstacle {
			if v.Review.Change != "" {
				same = 0
			}
			same++
			prev = t
		}
	}
	changed := !prev.IsZero() && slices.ContainsFunc(h, func(e Event) bool { return e.Id == d.Review.Change && instant(e.At).After(prev) })
	if !changed {
		d.Review.Change = ""
	}
	switch {
	case today >= p.Daily:
		d.deny("DAILY_LIMIT")
	case recent:
		d.deny("INTERVAL")
	case !changed && same >= p.Obstacle:
		d.deny("DUPLICATE")
	}
}

func (j journal) past(chat int64, active bool) (a []Decision) {
	for _, v := range j.decisions(chat) {
		if v.Review.Verdict == "SPEAK" && (!active || v.Delivery != "") {
			a = append(a, v)
		}
	}
	return
}

func propose(m models, g Event, h []Event, e Event, now time.Time, past []Decision) Decision {
	return proposeContext(m, g, h, e, now, past, nil)
}

func proposeContext(m models, g Event, h []Event, e Event, now time.Time, past []Decision, prepare func(Input, []Event) Input) Decision {
	var prev []string
	for _, v := range past {
		if v.Goal == g.Id && !slices.Contains(prev, v.Review.Obstacle) {
			prev = append(prev, v.Review.Obstacle)
		}
	}
	e.At = stamp(now)
	d, _ := m.assessContext(g, h, e, prev, prepare)
	d.At = e.At
	d.Chat = e.Chat
	d.Topic = e.Topic
	d.Goal = g.Id
	d.UpdateId = e.UpdateId
	return d
}

func (p policy) finish(d *Decision, attempt int, h []Event, past []Decision, z *time.Location) {
	d.Attempt = attempt
	switch d.Review.Verdict {
	case "WAIT":
		if attempt >= p.Retries {
			d.deny("WAIT_LIMIT")
		} else {
			d.RetryAt = stamp(plus(instant(d.At), p.Retry))
		}
	case "SPEAK":
		p.restrict(d, h, past, z)
	}
}

func topicName(t int64) string {
	if t == 0 {
		return "—"
	}
	return fmt.Sprint(t)
}

func replay(j journal, es []Event, m models, p policy, z *time.Location, w io.Writer) {
	writef := func(format string, args ...any) {
		_, err := fmt.Fprintf(w, format, args...)
		check(err)
	}
	writeLine := func(args ...any) {
		_, err := fmt.Fprintln(w, args...)
		check(err)
	}

	local := func(s string) string { return instant(s).In(z).Format(time.RFC3339Nano) }
	goal := func(g Event) string {
		if g.Id == "" {
			return "не задана"
		}
		return g.Id + " " + g.Text + " | Критерий: " + g.Criterion + " | Срок: " + local(g.Deadline)
	}
	log := func(d Decision) {
		j.record(d)
		detail := ""
		if d.Question != "" {
			detail = " | " + d.Question
		}
		if d.RetryAt != "" {
			detail = " | повтор " + local(d.RetryAt)
		}
		writef("%s чат=%d тема=%s %s %s [%s]%s\n",
			local(d.At), d.Chat, topicName(d.Topic), d.Review.Verdict, d.Review.Reason, strings.Join(d.Review.Sources, ", "), detail)
	}
	type job struct {
		e       Event
		due     time.Time
		attempt int
		pending *Decision
	}
	var jobs []*job
	advance := func(end time.Time, inclusive bool) {
		for len(jobs) > 0 {
			i := 0
			for k, b := range jobs {
				if b.due.Before(jobs[i].due) {
					i = k
				}
			}
			b := jobs[i]
			if b.due.After(end) || !inclusive && b.due.Equal(end) {
				return
			}
			jobs = slices.Delete(jobs, i, i+1)
			e := b.e
			g := j.goal(e.Chat)
			h := j.history(e.Chat, e.Topic)
			past := j.past(e.Chat, false)
			if e.UpdateId != 0 && (len(h) == 0 || h[len(h)-1].UpdateId != e.UpdateId) {
				continue
			}
			if b.pending == nil {
				d := propose(m, g, h, e, b.due, past)
				b.pending = &d
				if p.Latency > 0 {
					b.due = plus(b.due, p.Latency)
					jobs = append(jobs, b)
					continue
				}
			}
			d := *b.pending
			d.At = stamp(b.due)
			p.finish(&d, b.attempt, h, past, z)
			log(d)
			if d.RetryAt != "" {
				jobs = append(jobs, &job{e: e, due: instant(d.RetryAt), attempt: b.attempt + 1})
			}
		}
	}
	var topics []thread
	added := 0
	for _, e := range es {
		now := instant(e.At)
		advance(now, false)
		if e.Kind != "goal" && !slices.Contains(topics, e.key()) {
			topics = append(topics, e.key())
		}
		writef("%s чат=%d тема=%s ", local(e.At), e.Chat, topicName(e.Topic))
		if !j.append(e) {
			writeLine("повтор", e.Id, "пропущен")
			continue
		}
		added++
		switch e.Kind {
		case "goal":
			writeLine("Цель", goal(e))
			jobs = slices.DeleteFunc(jobs, func(b *job) bool { return b.e.Chat == e.Chat })
		case "message":
			reply := ""
			if e.ReplyTo != "" {
				reply = " → " + e.ReplyTo
			}
			writef("%s %s%s: %s\n", e.Id, e.Author, reply, e.Text)
			if m.arbiter != nil {
				jobs = slices.DeleteFunc(jobs, func(b *job) bool {
					if b.e.key() != e.key() {
						return false
					}
					if b.pending != nil {
						log(Decision{
							Chat:   e.Chat,
							Topic:  e.Topic,
							At:     e.At,
							Goal:   j.goal(e.Chat).Id,
							Review: Review{Verdict: "SILENT", Reason: "STALE", Sources: []string{b.e.Id, e.Id}},
						})
					}
					return true
				})
				jobs = append(jobs, &job{e: e, due: plus(now, p.Pause)})
			}
		case "tick":
			writeLine(e.Id, "ход часов")
			for _, b := range jobs {
				if b.e.key() == e.key() {
					b.e.OpenQuestions = e.OpenQuestions
					b.e.ConfirmedDecisions = e.ConfirmedDecisions
				}
			}
			if m.analyst != nil && m.arbiter == nil {
				_, s := m.assess(j.goal(e.Chat), j.history(e.Chat, e.Topic), e, nil)
				writeLine(s)
			}
		}
	}
	advance(instant(es[len(es)-1].At), true)
	for _, e := range es {
		if !slices.ContainsFunc(topics, func(k thread) bool { return k.chat == e.Chat }) {
			topics = append(topics, e.key())
		}
	}
	for _, k := range topics {
		var ids []string
		for _, e := range j.history(k.chat, k.topic) {
			ids = append(ids, e.Id)
		}
		writef("Итог чат=%d тема=%s | Цель: %s\nСообщений: %d | История: %s\n",
			k.chat, topicName(k.topic), goal(j.goal(k.chat)), len(ids), strings.Join(ids, ", "))
	}
	writef("Новых событий: %d | Повторов: %d | Наблюдение, отправлено: 0\n", added, len(es)-added)
}
