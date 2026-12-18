package facilitator

import (
	"slices"
	"testing"
)

func TestTelegramLinearChatUsesRepliesForAddressing(t *testing.T) {
	h := setup(t)
	root := h.msg(1, 21, "Первое сообщение")
	reply := h.msg(2, 22, "Ответ автору")
	last := h.msg(3, 23, "Продолжение разговора")
	for _, u := range []update{root, reply, last} {
		u.Message.Chat.IsForum = false
	}
	root.Message.Topic = 0
	reply.Message.Topic = 1
	reply.Message.Reply.Id = 1
	last.Message.Topic = 2
	last.Message.Reply.Id = 2
	h.started = plus(h.clock, -60)
	h.send = func(topic, reply int64, text string) int64 {
		if topic != 0 || reply != 4 {
			t.Fatalf("destination %d/%d", topic, reply)
		}
		h.sent = append(h.sent, text)
		return 5
	}
	q := dialogueUpdate(h, 4, "💬 @demo_bot Проверь обсуждение")
	q.Message.Chat.IsForum = false
	q.Message.Topic = 2
	q.Message.Reply.Id = 2
	h.dialogue = func(in Input) modelCompletion {
		if len(in.Messages) != 3 || in.Messages[0].Topic != 0 || in.Messages[1].Topic != 0 ||
			in.Messages[2].Topic != 0 || in.Messages[1].ReplyTo != "1" || in.Messages[2].ReplyTo != "2" {
			t.Fatalf("linear history: %+v", in.Messages)
		}
		return modelCompletion{text: `{"answer":"Обсуждение продолжается.","sources":["3"]}`}
	}
	h.queue = [][]update{{root, reply, last, q}}
	if !h.step(0) || len(h.sent) != 1 {
		t.Fatal(h.sent)
	}
}

func TestMergeLegacyReplyThreads(t *testing.T) {
	h := setup(t)
	g := h.db.goal(h.chat)
	first := Event{Id: "1", Chat: h.chat, Topic: 17, At: stamp(h.clock), Kind: "message", Text: "Предложение", UpdateId: 1}
	pending := Event{Id: "2", Chat: h.chat, Topic: 21, At: stamp(h.clock), Kind: "message", Text: "Автор ответил", ReplyTo: "1", UpdateId: 2}
	latest := Event{Id: "3", Chat: h.chat, Topic: 17, At: stamp(h.clock), Kind: "message", Text: "Обновление", UpdateId: 3}
	for _, e := range []Event{first, pending, latest} {
		put(h.db, e, false)
	}
	h.db.saveMemory(g, 17, 0, []Event{first, latest}, []memoryNote{{Kind: "fact", Text: "Есть предложение", Sources: []string{"1"}}})
	step := Step{Chat: h.chat, Topic: 17, Id: "S1", Goal: g.Id, Text: "Сверить", State: "OPEN"}
	exec(h.db, "INSERT INTO step_records(chat,record_id,updated_at,payload) VALUES(?,?,?,?)", h.chat, step.Id, h.clock.Unix(), jsonText(step))
	h.db.record(Decision{Chat: h.chat, Topic: 21, Goal: g.Id, At: pending.At, Review: Review{Verdict: "SILENT"}})
	other := latest
	other.Chat = -987
	put(h.db, other, false)

	h.db.mergeReplyThreads(h.chat)
	h.db.mergeReplyThreads(h.chat)
	var ids []string
	for _, e := range h.db.history(h.chat, 0) {
		ids = append(ids, e.Id)
	}
	if !slices.Equal(ids, []string{"1", "2", "3"}) || h.db.history(h.chat, 0)[1].ReplyTo != "1" {
		t.Fatal(ids)
	}
	mem := h.db.memoryEntries(thread{Chat: h.chat, Topic: 0}, g.Id, 10)
	if len(mem) != 1 || mem[0].Topic != 0 || h.db.memoryOffset(thread{Chat: h.chat, Topic: 0}, g.Id) != 1 {
		t.Fatalf("memory=%v cursor=%d", mem, h.db.memoryOffset(thread{Chat: h.chat, Topic: 0}, g.Id))
	}
	if h.db.steps(h.chat)[0].Topic != 0 || h.db.decisions(h.chat)[0].Topic != 0 || len(h.db.history(other.Chat, 17)) != 1 {
		t.Fatal("scoping or preserved records")
	}
	first.Topic = 0
	first.Text = "Отредактировано"
	first.UpdateId = 4
	put(h.db, first, true)
	if len(h.db.memoryEntries(thread{Chat: h.chat, Topic: 0}, g.Id, 10)) != 0 {
		t.Fatal("source edit did not invalidate moved memory")
	}
}
