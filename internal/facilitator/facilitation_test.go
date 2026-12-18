package facilitator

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

func TestStepDeadlineHints(t *testing.T) {
	h := setup(t)
	h.say(22, "Я сделаю таску https://jira.kifr-ru.local/browse/TBLT-7012")
	ss := h.db.steps(h.chat)
	if len(ss) != 1 || ss[0].State != "DRAFT" || ss[0].Text != "Я сделаю таску https://jira.kifr-ru.local/browse/TBLT-7012" ||
		strings.Contains(h.sent[0], "Уточните срок") || !strings.Contains(h.sent[0], "/due "+ss[0].Id) {
		t.Fatalf("steps=%+v sent=%v", ss, h.sent)
	}
	id := ss[0].Id
	h.sent = nil
	h.say(22, "/edit "+id+" до 21.12.26")
	if h.current().Text != ss[0].Text || !strings.Contains(h.sent[0], "Похоже, вы хотите изменить срок") {
		t.Fatalf("text overwritten: %+v sent=%v", h.current(), h.sent)
	}
	h.say(22, "/due "+id+" 2026-12-21T18:00")
	if h.current().Deadline != "2026-12-21T15:00:00Z" {
		t.Fatalf("deadline=%q sent=%v", h.current().Deadline, h.sent)
	}
	h.say(22, "/edit "+id+" | 2026-12-21T19:00")
	if h.current().Deadline != "2026-12-21T16:00:00Z" || h.current().Text != ss[0].Text {
		t.Fatalf("edit with only deadline: %+v", h.current())
	}
	h.say(22, "/edit "+id+" Проверить TBLT-7012 | 2026-12-21T20:00")
	if got := h.current(); got.Text != "Проверить TBLT-7012" || got.Deadline != "2026-12-21T17:00:00Z" {
		t.Fatalf("edit text and date: %+v", got)
	}
	h.say(22, "/due "+id+" до 21.12.26")
	if got := h.current(); got.Deadline != "2026-12-21T20:59:00Z" || got.Text != "Проверить TBLT-7012" {
		t.Fatalf("dot date deadline: %+v", got)
	}

	h2 := setup(t)
	h2.say(22, "Я сделаю таску до 21.12.26")
	if len(h2.db.steps(h2.chat)) != 1 || !strings.Contains(h2.sent[0], "Уточните срок: /due ") {
		t.Fatalf("ambiguous date hint missing: %v", h2.sent)
	}
}

func TestStepOwnerName(t *testing.T) {
	h := setup(t)
	u := h.msg(1, 22, "Я сделаю таску TBLT-7012")
	u.Message.From.FirstName = "Иван"
	u.Message.From.LastName = "Петров"
	h.ingest(u)
	s := h.current()
	if s.OwnerName != "Иван Петров" || !strings.Contains(h.sent[0], "исполнитель Иван Петров") {
		t.Fatalf("step=%+v sent=%v", s, h.sent)
	}
	exec(h.db, "UPDATE step_records SET payload=json_remove(payload,'$.ownerName') WHERE record_id=?", s.Id)
	if got := h.current(); got.OwnerName != "Иван Петров" {
		t.Fatalf("legacy owner name not resolved: %+v", got)
	}
	h.sent = nil
	h.say(22, "/steps")
	if !strings.Contains(h.sent[0], "исполнитель Иван Петров") || strings.Contains(h.sent[0], "исполнитель 22") {
		t.Fatalf("steps output: %v", h.sent)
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
	for _, want := range []string{"Goal Alignment", "Conflict Resolution", "Experiment Design", "Psychological Safety", "facilitate", "Формат ответа", "абзаца"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q", want)
		}
	}
}

func TestReadableAnswerFormatting(t *testing.T) {
	short := "Короткий ответ без переносов."
	if got := formatReadableAnswer(short); got != short {
		t.Fatalf("short changed: %q", got)
	}
	withBreak := "Первый абзац.\n\nВторой абзац."
	if got := formatReadableAnswer(withBreak); got != withBreak {
		t.Fatalf("existing break changed: %q", got)
	}
	long := strings.Repeat("Мы видим повтор аргументов и не можем выбрать пример. ", 8)
	got := formatReadableAnswer(trim(long))
	if !strings.Contains(got, "\n\n") || strings.Contains(got, "  ") || !strings.Contains(got, "повтор аргументов") {
		t.Fatalf("long answer not split: %q", got)
	}
}
