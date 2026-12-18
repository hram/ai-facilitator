package facilitator

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestTelegramGroupRequestUsesAllTopicsInPeriod(t *testing.T) {
	h := setup(t)
	h.chat = -1003805711686
	h.clock = instant("2026-12-21T06:50:00Z")
	h.started = plus(h.clock, -3600)
	h.db.enable(h.chat, true)
	var updates []update
	older := h.msg(245, 22, "Реплика до начала периода")
	older.Message.Topic = 0
	older.Message.Date = instant("2026-12-21T06:21:02Z").Unix()
	updates = append(updates, older)
	for i, at := range []string{"06:27:53", "06:33:05", "06:37:21", "06:39:58", "06:45:34", "06:46:17"} {
		u := h.msg(int64(255+i), 22, fmt.Sprint("Сообщение ", i+1))
		u.Message.Topic = 252
		if i >= 4 {
			u.Message.Topic = 261
		}
		u.Message.Date = instant("2026-12-21T" + at + "Z").Unix()
		updates = append(updates, u)
	}
	foreign := h.msg(261, 22, "Посторонняя группа")
	foreign.Message.Chat.Id = -999
	updates = append(updates, foreign)
	question := dialogueUpdate(h, 271, "💬 @demo_bot Проанализируй сообщения с 09:26")
	question.Message.Topic = 0
	updates = append(updates, question)
	h.queue = [][]update{updates}
	h.send = func(topic, reply int64, text string) int64 {
		if topic != 0 || reply != 271 {
			t.Fatalf("destination %d/%d", topic, reply)
		}
		h.sent = append(h.sent, text)
		return 272
	}
	h.compact = true
	var got []string
	h.dialogue = func(in Input) modelCompletion {
		for _, e := range in.Messages {
			got = append(got, e.Id)
		}
		if in.Scope != "группа" || in.Period == nil || stamp(in.Period.From) != "2026-12-21T06:26:00Z" {
			t.Fatalf("scope %q, period %+v", in.Scope, in.Period)
		}
		return modelCompletion{text: `{"answer":"За период обсуждали два вопроса в двух темах.","sources":["255","260"]}`}
	}
	if !h.step(0) || !slices.Equal(got, []string{"255", "256", "257", "258", "259", "260"}) ||
		len(h.sent) != 1 || !strings.Contains(h.sent[0], "https://t.me/c/3805711686/252/255") ||
		!strings.Contains(h.sent[0], "https://t.me/c/3805711686/261/260") {
		t.Fatalf("messages=%v sent=%v", got, h.sent)
	}
}

func TestDialogueExplicitPeriod(t *testing.T) {
	h := setup(t)
	now := instant("2026-12-18T06:50:00Z")
	for _, test := range []struct{ q, start string }{
		{"Что было с 9:26 до 09:49?", "2026-12-18T06:26:00Z"},
		{"Разбери за последние 20 минут", "2026-12-18T06:30:00Z"},
		{"Какие решения были вчера?", "2026-12-16T21:00:00Z"},
	} {
		p, info := dialoguePeriod(test.q, now, h.z)
		if info != "" || p == nil || stamp(p.From) != test.start {
			t.Fatal(test, p, info)
		}
	}
	if _, info := dialoguePeriod("Что было с 29:50?", now, h.z); info == "" {
		t.Fatal("invalid time accepted")
	}
}

func TestGroupSummaryExplicitScope(t *testing.T) {
	h := setup(t)
	q := dialogueRequest{event: Event{Chat: h.chat, Topic: 7}, summary: true, question: "group day"}
	if !q.groupScope() {
		t.Fatal("expected group summary")
	}
	q.question = "day"
	if q.groupScope() {
		t.Fatal("ordinary summary must remain in its topic")
	}
}
