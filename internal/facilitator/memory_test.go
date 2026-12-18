package facilitator

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMemoryRestartAndDialogue(t *testing.T) {
	h := setup(t)
	path := filepath.Join(t.TempDir(), "pilot.db")
	h.db = open(path)
	goal := events("examples/telegram-replay.jsonl")[0]
	h.db.append(goal)
	h.db.enable(h.chat, true)
	old := h.msg(1, 21, "Первый вариант отклонили: он требует платной лицензии.")
	old.Message.Date -= 120
	calls := 0
	h.memoryModel = func(in Input) (string, bool) {
		calls++
		if len(in.Messages) != 1 || in.Messages[0].Id != "1" {
			t.Fatalf("messages: %v", in.Messages)
		}
		return `{"items":[{"kind":"rejection","text":"Первый вариант требовал платной лицензии.","sources":["1"]}]}`, true
	}
	h.queue = [][]update{{old}}
	if !h.step(0) || calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
	check(h.db.Close())
	h.db = open(path)
	t.Cleanup(func() { closeResource(h.db) })
	k := thread{Chat: h.chat, Topic: 7}
	entries := h.db.memoryEntries(k, goal.Id, -1)
	if len(entries) != 1 || entries[0].Confirmation != "model_inferred" || h.db.memoryOffset(k, goal.Id) != 1 {
		t.Fatal(entries)
	}

	// Move the primary source beyond the raw history window.
	h.db.transaction(func(tx *sql.Tx) {
		for id := int64(2); id <= 1001; id++ {
			put(tx, Event{
				Id: fmt.Sprint(id), Chat: h.chat, Topic: 7, At: stamp(h.clock),
				Kind: "message", Text: "Новая реплика", UpdateId: id,
			}, false)
		}
	})
	h.dialogue = func(in Input) modelCompletion {
		if len(in.Memory) != 1 || in.Memory[0].Text != "Первый вариант требовал платной лицензии." ||
			slices.ContainsFunc(in.Messages, func(e Event) bool { return e.Id == "1" }) {
			t.Fatal("expected memory with original outside raw history")
		}
		return modelCompletion{text: `{"answer":"Первый вариант требовал платной лицензии.","sources":["1"]}`}
	}
	h.memoryModel = nil
	h.queue = [][]update{{dialogueUpdate(h, 1002, "💬 @demo_bot Почему отказались от первого варианта?")}}
	if !h.step(0) || len(h.sent) != 1 || !strings.Contains(h.sent[0], "№1") {
		t.Fatal(h.sent)
	}
	t.Log(h.sent[0])
}

func TestMemoryRevisionAndRetention(t *testing.T) {
	h := setup(t)
	g := h.db.goal(h.chat)
	k := thread{Chat: h.chat, Topic: 7}
	first := Event{Id: "1", Chat: h.chat, Topic: 7, Kind: "message", Text: "Отклонили из-за лицензии", At: stamp(h.clock), UpdateId: 1}
	put(h.db, first, false)
	h.db.saveMemory(g, 7, 0, []Event{first}, []memoryNote{{Kind: "rejection", Text: "Отклонили первый вариант", Sources: []string{"1"}}})
	old := h.db.memoryEntries(k, g.Id, -1)[0]
	revision := first
	revision.Id = "2"
	revision.UpdateId = 2
	revision.At = stamp(plus(h.clock, 60))
	revision.Text = "Лицензию получили, первый вариант принят"
	put(h.db, revision, false)
	h.db.saveMemory(g, 7, 1, []Event{revision}, []memoryNote{{Kind: "decision", Text: "Первый вариант принят", Sources: []string{"2"}, Supersedes: []int64{old.ID}}})
	if got := h.db.memoryEntries(k, g.Id, -1); len(got) != 1 || got[0].Kind != "decision" {
		t.Fatal(got)
	}
	if got := h.db.memoryEntries(thread{Chat: h.chat, Topic: 8}, g.Id, -1); len(got) != 0 {
		t.Fatal(got)
	}
	if got := h.db.memoryEntries(k, "other-goal", -1); len(got) != 0 {
		t.Fatal(got)
	}

	revision.UpdateId = 3
	revision.Text = "Лицензию пока не получили"
	put(h.db, revision, true)
	if got := h.db.memoryEntries(k, g.Id, -1); len(got) != 1 || got[0].ID != old.ID {
		t.Fatal(got)
	}
	// Simulate expiry of one source, with the goal still retained.
	exec(h.db, "UPDATE events SET payload=json_set(payload,'$.at',?) WHERE chat=? AND event_id=?", stamp(plus(h.clock, 100)), h.chat, g.Id)
	h.db.clean(h.chat, plus(h.clock, 30))
	if got := h.db.memoryEntries(k, g.Id, -1); len(got) != 0 {
		t.Fatal(got)
	}
	if h.db.goal(h.chat).Id != g.Id {
		t.Fatal("goal should still exist")
	}
	h.db.clean(h.chat, time.Time{})
	if h.db.memoryOffset(k, g.Id) != 0 {
		t.Fatal("cursor survived clear")
	}
}

func TestMemoryModelValidation(t *testing.T) {
	notes := []memoryEntry{{ID: 7}}
	messages := []Event{{Id: "12"}}
	for _, input := range []string{
		`{}`,
		`{"items":[{"kind":"decision","confirmation":"confirmed","text":"A","sources":["12"]}]}`,
		`{"items":[{"kind":"decision","text":"A","sources":["999"]}]}`,
		`{"items":[{"kind":"decision","text":"A","sources":["12","12"]}]}`,
		`{"items":[{"kind":"decision","text":"A","sources":["12"],"supersedes":[9]}]}`,
	} {
		if _, ok := memoryNotes(input, notes, messages); ok {
			t.Fatalf("accepted %s", input)
		}
	}
	if _, ok := memoryNotes(`{"items":[{"kind":"decision","text":"A","sources":["12"],"supersedes":[7]}]}`, notes, messages); !ok {
		t.Fatal("valid revision rejected")
	}
}
