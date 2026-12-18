package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCompactContextKeepsSourcesAndRecentBlock(t *testing.T) {
	h := make([]Event, 200)
	for i := range h {
		h[i] = Event{Id: fmt.Sprint(i), Text: "Текст рассылки"}
	}
	h[2].Text = "Для сравнения нужен контрольный замер качества."
	h[197].Text = "Нужны данные по качеству."
	h[198].Text = "Уточним сроки эксперимента."
	h[199].Text = "Кто проведёт контрольный замер?"
	in := Input{Goal: "Сравнить качество", Memory: []memoryEntry{{memoryNote: memoryNote{Text: "Нужен замер", Sources: []string{"2"}}}}}
	got := in.compactHistory(h)
	if len(got.Messages) != 41 || got.Messages[0].Id != "2" || got.Messages[1].Id != "160" ||
		got.Messages[40].Id != "199" || !got.ContextTruncated {
		t.Fatalf("unexpected selection: %v", got.Messages)
	}
	for i := range h {
		h[i].Text = strings.Repeat("ё<>", 3000)
	}
	got = in.compactHistory(h)
	if len(got.Messages) == 0 || got.Messages[len(got.Messages)-1].Id != "199" ||
		utf8.RuneCountInString(jsonText(got)) > maxAnalystChars {
		t.Fatal("serialization budget or latest message lost")
	}
}

func TestSummaryPeriods(t *testing.T) {
	z, err := time.LoadLocation("Europe/Moscow")
	check(err)
	now := instant("2026-12-18T08:30:00Z")
	h := []Event{{At: "2026-12-18T07:00:00Z"}, {At: "2026-12-18T07:07:00Z"}, {At: "2026-12-18T08:20:00Z"}}
	for _, tc := range []struct{ args, from, until string }{
		{"discussion", h[0].At, "2026-12-18T07:07:00.000000001Z"},
		{"day", "2026-12-17T21:00:00Z", stamp(now)},
		{"week", "2026-12-13T21:00:00Z", stamp(now)},
		{"sprint 2026-12-15 2026-12-16", "2026-12-14T21:00:00Z", "2026-12-16T21:00:00Z"},
	} {
		p, info := summaryPeriod(tc.args, h, now, z)
		if info != "" || stamp(p.From) != tc.from || stamp(p.Until) != tc.until {
			t.Fatal(tc, p, info)
		}
	}
	if _, info := summaryPeriod("sprint 2026-12-22 2026-12-21", h, now, z); info != summaryHelp {
		t.Fatal(info)
	}
}

func TestTelegramSummary(t *testing.T) {
	h := setup(t)
	h.started = plus(h.clock, -60)
	old := h.msg(1, 21, "Договорились сравнить первый вариант.")
	old.Message.Date -= 10
	old.Message.From.FirstName = "Анна"
	other := h.msg(2, 21, "Другая тема")
	other.Message.Topic = 8
	cmd := h.msg(3, 22, "/summary@demo_bot day")
	h.queue = [][]update{{old, other, cmd}}
	h.summaryModel = func(in Input) (string, bool) {
		if in.Period == nil || in.Period.Kind != "day" || len(in.Messages) != 1 || in.Messages[0].Id != "1" || in.Messages[0].AuthorName != "Анна" {
			t.Fatalf("summary input %+v", in)
		}
		return `{"items":[{"section":"decision","text":"Анна предложила сравнить первый вариант (1)","sources":["1"]}]}`, true
	}
	if !h.step(0) || !slices.Equal(h.replies, []int64{3}) ||
		!strings.Contains(h.sent[0], "Анна предложила сравнить первый вариант [1]") ||
		!strings.Contains(h.sent[0], "[1] Анна · №1") {
		t.Fatal(h.sent)
	}
	if got := h.db.outbound(h.chat, h.started, 1); len(got) != 1 || got[0].Kind != "summary" {
		t.Fatal(got)
	}
	r := dialogueRequest{event: Event{Chat: h.chat, Topic: 7}, question: "day", summary: true}
	h.summaryModel = constant(`{"items":[{"section":"decision","text":"Чужие данные","sources":["2"]}]}`)
	if got := h.draftSummary(r, h.db.goal(h.chat), h.dialogueHistory(r)); len(got.Sources) != 0 || !strings.Contains(got.Answer, "проверить источники") {
		t.Fatal(got)
	}
	h.summaryModel = constant("```json\n{\"items\":[{\"section\":\"decision\",\"text\":\"Сравнили первый вариант\",\"sources\":[\"1\"]}]}\n```")
	if got := h.draftSummary(r, h.db.goal(h.chat), h.dialogueHistory(r)); !strings.Contains(got.Answer, "Сравнили первый вариант") || len(got.Diagnostics) != 0 {
		t.Fatal(got)
	}
	h.summaryModel = constant(`{"items":[],"extra":1}`)
	if got := h.draftSummary(r, h.db.goal(h.chat), h.dialogueHistory(r)); len(got.Diagnostics) != 1 || got.Diagnostics[0] != "summary_schema" {
		t.Fatal(got)
	}
	t.Log(h.sent[0])
}
