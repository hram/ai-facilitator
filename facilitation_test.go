package main

import (
	"strings"
	"testing"
)

func TestFacilitationArgs(t *testing.T) {
	for _, tc := range []struct{ text, mode, args string }{
		{"/analyze Почему застряли?", modeAnalyze, "Почему застряли?"},
		{"/coach@demo_bot как развиваться", modeCoach, "как развиваться"},
		{"/retro неделя", modeRetro, "неделя"},
		{"/facilitate", modeFacilitate, ""},
	} {
		mode, args, ok := facilitationArgs(tc.text, "demo_bot")
		if !ok || mode != tc.mode || args != tc.args {
			t.Fatalf("%q -> %q %q %v", tc.text, mode, args, ok)
		}
	}
	if _, _, ok := facilitationArgs("/analyze@other_bot вопрос", "demo_bot"); ok {
		t.Fatal("foreign bot accepted")
	}
	if _, _, ok := facilitationArgs("/agreements", "demo_bot"); ok {
		t.Fatal("agreements parsed as facilitation")
	}
	if _, _, ok := facilitationArgs("/summary day", "demo_bot"); ok {
		t.Fatal("summary parsed as facilitation")
	}
}

func TestFacilitationModes(t *testing.T) {
	for _, mode := range []string{"", modeFacilitate, modeAnalyze, modeCoach, modeRetro} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			h.started = plus(h.clock, -60)
			history := h.msg(1, 21, "Мы второй раз обсуждаем один и тот же выбор.")
			history.Message.Date -= 10
			var updateText string
			switch mode {
			case "":
				updateText = "💬 @demo_bot Помоги договориться"
			case modeFacilitate:
				updateText = "/facilitate Помоги договориться"
			case modeAnalyze:
				updateText = "/analyze Что мешает?"
			case modeCoach:
				updateText = "/coach Что развивать?"
			case modeRetro:
				updateText = "/retro Что улучшить?"
			}
			q := dialogueUpdate(h, 2, updateText)
			gotMode := ""
			h.dialogue = func(in Input) modelCompletion {
				gotMode = in.Mode
				if in.Request == "" {
					t.Fatal("empty request")
				}
				return modelCompletion{text: `{"answer":"Предлагаю выбрать один пример и проверить его вместе.","sources":["1"]}`}
			}
			h.queue = [][]update{{history, q}}
			if !h.step(0) || len(h.sent) != 1 {
				t.Fatalf("sent=%v", h.sent)
			}
			want := mode
			if want == "" {
				want = modeFacilitate
			}
			if gotMode != want {
				t.Fatalf("mode=%q want %q", gotMode, want)
			}
			logged := h.db.outbound(h.chat, h.started, 10)
			kind := "dialogue"
			if mode != "" && mode != modeFacilitate {
				kind = mode
			}
			if len(logged) != 1 || logged[0].Kind != kind {
				t.Fatalf("outbound=%+v", logged)
			}
		})
	}
}

func TestTeamAgreements(t *testing.T) {
	h := setup(t)
	h.say(22, "/agreement Ревью остаётся обязательным перед мержем")
	as := h.db.agreements(h.chat)
	if len(as) != 1 || as[0].Status != "DRAFT" || as[0].ProposedBy != "22" || !strings.HasPrefix(as[0].Id, "A") ||
		!strings.Contains(h.sent[0], "Черновик "+as[0].Id) {
		t.Fatalf("agreements=%+v sent=%v", as, h.sent)
	}
	id := as[0].Id
	h.sent = nil
	h.say(22, "/agreements")
	if len(h.sent) != 1 || !strings.Contains(h.sent[0], "Активных договорённостей") {
		t.Fatalf("draft leaked into active list: %v", h.sent)
	}
	h.say(22, "/agreements all")
	if !strings.Contains(h.sent[len(h.sent)-1], "черновик") || !strings.Contains(h.sent[len(h.sent)-1], "Ревью остаётся") {
		t.Fatalf("draft missing from history: %v", h.sent)
	}
	h.say(22, "/confirm "+id)
	if h.db.agreements(h.chat)[0].Status != "DRAFT" || !strings.Contains(h.sent[len(h.sent)-1], "только ведущий") {
		t.Fatalf("non-leader confirmed: %v", h.sent)
	}
	h.say(11, "/confirm "+id)
	if got := h.db.agreements(h.chat)[0]; got.Status != "ACTIVE" || got.ConfirmedBy != "11" || got.Confirmation == "" {
		t.Fatalf("confirmed=%+v", got)
	}
	h.sent = nil
	h.say(22, "/agreements")
	if !strings.Contains(h.sent[0], "действует") || !strings.Contains(h.sent[0], "Ревью остаётся") {
		t.Fatalf("active missing: %v", h.sent)
	}
	h.say(11, "/replace "+id+" Ревью обязательно перед мержем и только в рабочее время")
	as = h.db.agreements(h.chat)
	if len(as) != 2 || as[0].Status != "REPLACED" || as[0].ReplacedBy == "" || as[1].Status != "ACTIVE" ||
		as[1].Replaces != id || as[1].Version != 2 || !strings.Contains(h.sent[len(h.sent)-1], "заменена на") {
		t.Fatalf("replacement=%+v sent=%v", as, h.sent)
	}
	h.sent = nil
	h.say(22, "/agreements")
	if len(h.sent) != 1 || !strings.Contains(h.sent[0], as[1].Id) || strings.Contains(h.sent[0], id+" · действует") {
		t.Fatalf("active after replace: %v", h.sent)
	}
	h.say(22, "/agreements all")
	if !strings.Contains(h.sent[len(h.sent)-1], "заменена на "+as[1].Id) {
		t.Fatalf("history after replace: %v", h.sent)
	}
	newID := as[1].Id
	h.say(22, "/cancel "+newID+" передумали")
	if h.db.agreements(h.chat)[1].Status != "ACTIVE" {
		t.Fatal("non-leader cancelled active agreement")
	}
	h.say(11, "/cancel "+newID+" передумали")
	if got := h.db.agreements(h.chat)[1]; got.Status != "CANCELLED" || got.Reason != "передумали" || got.CancelledBy != "11" {
		t.Fatalf("cancelled=%+v", got)
	}
	h.say(22, "/agreements all")
	if !strings.Contains(h.sent[len(h.sent)-1], "отменена") || !strings.Contains(h.sent[len(h.sent)-1], "причина: передумали") {
		t.Fatalf("history after cancel: %v", h.sent)
	}
}

func TestAgreementDraftCancelAndSources(t *testing.T) {
	h := setup(t)
	h.say(22, "/agreement Черновик правила")
	id := h.db.agreements(h.chat)[0].Id
	h.say(22, "/cancel "+id+" не нужно")
	got := h.db.agreements(h.chat)[0]
	if got.Status != "CANCELLED" || got.Reason != "не нужно" || got.CancelledBy != "22" {
		t.Fatalf("draft cancel=%+v", got)
	}
	h.say(22, "/agreements all")
	if !strings.Contains(h.sent[len(h.sent)-1], "отменена") {
		t.Fatal(h.sent)
	}
}

func TestCommitmentsCommand(t *testing.T) {
	h := setup(t)
	h.say(22, "/step Проверить DTO")
	s := h.current()
	h.say(22, "/confirm "+s.Id)
	h.say(22, "/step Второй черновик")
	h.sent = nil
	h.say(22, "/commitments")
	if len(h.sent) != 1 || !strings.Contains(h.sent[0], s.Id) || !strings.Contains(h.sent[0], "Проверить DTO") ||
		!strings.Contains(h.sent[0], "Черновиков без подтверждения: 1") {
		t.Fatalf("commitments=%v", h.sent)
	}
	h.sent = nil
	h.say(22, "/steps")
	if !strings.Contains(h.sent[0], "DRAFT") {
		t.Fatalf("steps lost drafts: %v", h.sent)
	}
}

func TestAgreementsHelp(t *testing.T) {
	h := setup(t)
	h.say(22, "/agreements group")
	if !strings.Contains(h.sent[0], "/agreements all") {
		t.Fatalf("unexpected group help: %v", h.sent)
	}
}

func TestFacilitationPromptHasMethods(t *testing.T) {
	prompt := facilitatorSystemPrompt()
	for _, want := range []string{"Goal Alignment", "Conflict Resolution", "Experiment Design", "Psychological Safety", "facilitate"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q", want)
		}
	}
}
