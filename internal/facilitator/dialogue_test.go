package facilitator

import (
	"slices"
	"strings"
	"testing"
)

func dialogueUpdate(h *harness, id int64, text string) update {
	u := h.msg(id, 22, text)
	u.Message.Chat.Id = h.chat
	u.Message.Entities = []messageEntity{{Type: "mention", Offset: 3, Length: 9}}
	return u
}

func TestDialogue(t *testing.T) {
	h := setup(t)
	h.chat = -1001234567890
	h.db.enable(h.chat, true)
	h.started = plus(h.clock, -60)
	history := h.msg(1, 21, "Первый вариант отклонили: он требует платной лицензии.")
	history.Message.Date -= 10
	history.Message.From.FirstName = "Анна"
	history.Message.From.LastName = "Смирнова"
	otherTopic := h.msg(2, 21, "Данные другой темы")
	otherTopic.Message.Topic = 8
	question := dialogueUpdate(h, 3, "💬 @demo_bot Почему мы отказались от первого варианта?")
	calls := 0
	h.dialogue = func(in Input) modelCompletion {
		calls++
		if in.Request != "💬   Почему мы отказались от первого варианта?" {
			t.Fatalf("question: %q", in.Request)
		}
		if len(in.Messages) != 1 || in.Messages[0].Id != "1" || in.Messages[0].AuthorName != "Анна Смирнова" {
			t.Fatalf("history: %v", in.Messages)
		}
		return modelCompletion{text: `{"answer":"Анна Смирнова уточнила, что первый вариант требовал платной лицензии (1).","sources":["1"]}`}
	}

	h.queue = [][]update{{history, otherTopic, question}}
	if !h.step(0) || calls != 1 || !slices.Equal(h.replies, []int64{3}) {
		t.Fatalf("calls=%d, replies=%v", calls, h.replies)
	}
	if !strings.Contains(h.sent[0], "Анна Смирнова уточнила, что первый вариант требовал платной лицензии.") ||
		!strings.Contains(h.sent[0], "Анна Смирнова · https://t.me/c/1234567890/1") || strings.Contains(h.sent[0], "(1)") {
		t.Fatal(h.sent[0])
	}
	logged := h.db.outbound(h.chat, h.started, 20)
	if len(logged) != 1 || logged[0].Kind != "dialogue" || logged[0].Text != h.sent[0] ||
		logged[0].Topic != 7 || logged[0].ReplyTo != 3 || logged[0].MessageID != 1001 ||
		logged[0].Delivery != "SENT" || !slices.Equal(logged[0].Sources, []string{"1"}) {
		t.Fatalf("outbound journal: %+v", logged)
	}
	t.Log(h.sent[0])

	h.queue = [][]update{{question}}
	if !h.step(0) || calls != 1 || len(h.sent) != 1 {
		t.Fatal("duplicate response")
	}
}

func TestDialogueBoundaries(t *testing.T) {
	for _, scenario := range []string{"shadow", "other chat", "other bot", "bot sender", "pause", "edit", "missing evidence"} {
		t.Run(scenario, func(t *testing.T) {
			h := setup(t)
			h.started = plus(h.clock, -60)
			q := dialogueUpdate(h, 2, "💬 @demo_bot Почему отказались?")
			history := h.msg(1, 21, "Первый вариант отложили.")
			calls := 0
			h.dialogue = func(in Input) modelCompletion {
				calls++
				if scenario == "pause" {
					h.queue = append(h.queue, []update{h.msg(3, 21, "/pause")})
				}
				if scenario == "edit" {
					edit := h.msg(3, 22, "Другой текст.")
					edit.Message.Id = q.Message.Id
					edit.Edit, edit.Message = edit.Message, nil
					h.queue = append(h.queue, []update{edit})
				}
				return modelCompletion{text: `{"answer":"Ответ без надёжных источников.","sources":["999"]}`}
			}
			switch scenario {
			case "shadow":
				h.active = false
				h.db.enable(h.chat, false)
			case "other chat":
				q.Message.Chat.Id--
			case "other bot":
				q.Message.Text = "💬 @some_bot Почему отказались?"
			case "bot sender":
				q.Message.From.Bot = true
			}
			h.queue = [][]update{{history, q}}
			if !h.step(0) {
				t.Fatal("poll failed")
			}
			switch scenario {
			case "missing evidence":
				if calls != 1 || len(h.sent) != 1 || !strings.Contains(h.sent[0], "недостаточно данных") {
					t.Fatalf("calls=%d, messages=%v", calls, h.sent)
				}
			case "pause", "edit":
				if calls != 1 || len(h.sent) != 0 {
					t.Fatalf("calls=%d, messages=%v", calls, h.sent)
				}
			default:
				if calls != 0 || len(h.sent) != 0 {
					t.Fatalf("calls=%d, messages=%v", calls, h.sent)
				}
			}
		})
	}
}
