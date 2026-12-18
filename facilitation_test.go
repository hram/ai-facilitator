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
		{"/agreements group", modeAgreements, "group"},
	} {
		mode, args, ok := facilitationArgs(tc.text, "demo_bot")
		if !ok || mode != tc.mode || args != tc.args {
			t.Fatalf("%q -> %q %q %v", tc.text, mode, args, ok)
		}
	}
	if _, _, ok := facilitationArgs("/analyze@other_bot вопрос", "demo_bot"); ok {
		t.Fatal("foreign bot accepted")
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

func TestAgreementsMode(t *testing.T) {
	h := setup(t)
	h.say(22, "/step Проверить DTO")
	s := h.current()
	h.say(22, "/confirm "+s.Id)
	h.sent = nil
	h.say(22, "/agreements")
	if !h.step(0) || len(h.sent) != 1 {
		t.Fatalf("sent=%v", h.sent)
	}
	if !strings.Contains(h.sent[0], "Договорённости") || !strings.Contains(h.sent[0], "Проверить DTO") ||
		!strings.Contains(h.sent[0], "открыта") {
		t.Fatal(h.sent[0])
	}
	var agreements int
	for _, entry := range h.db.outbound(h.chat, h.started, 10) {
		if entry.Kind == "agreements" {
			agreements++
		}
	}
	if agreements != 1 {
		t.Fatal("agreements outbound not recorded")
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
