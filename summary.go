package main

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"time"
)

//go:embed prompts/summary-v1.txt
var summaryPrompt string

const summaryHelp = "Команды: /summary discussion, /summary day, /summary week, /summary sprint ГГГГ-ММ-ДД ГГГГ-ММ-ДД. Для всей группы добавьте group, например /summary group day."

type summaryWindow struct {
	Kind  string    `json:"kind"`
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

type summaryLine struct {
	Section string   `json:"section"`
	Text    string   `json:"text"`
	Sources []string `json:"sources"`
}

func summaryArgs(text, username string) (string, bool) {
	text = trim(text)
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return "", false
	}
	head := parts[0]
	cmd, addressed, explicit := strings.Cut(head, "@")
	return trim(text[len(head):]), strings.EqualFold(cmd, "/summary") && (!explicit || strings.EqualFold(addressed, username))
}

func summaryPeriod(args string, history []Event, now time.Time, z *time.Location) (summaryWindow, string) {
	local := now.In(z)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, z)
	switch args {
	case "", "discussion":
		const gap = 30 * time.Minute
		var start, end time.Time
		var prevStart, prevEnd time.Time
		for _, e := range history {
			t := instant(e.At)
			if start.IsZero() || t.Sub(end) >= gap {
				prevStart, prevEnd = start, end
				start = t
			}
			end = t
		}
		if end.IsZero() {
			return summaryWindow{}, "В этой теме пока нет завершённого обсуждения."
		}
		if now.Sub(end) < gap {
			start, end = prevStart, prevEnd
		}
		if start.IsZero() {
			return summaryWindow{}, "Обсуждение ещё активно. Сводка завершённой дискуссии доступна после 30 минут тишины."
		}
		return summaryWindow{"discussion", start, end.Add(time.Nanosecond)}, ""
	case "day":
		return summaryWindow{"day", today, now}, ""
	case "week":
		daysSinceMonday := (int(today.Weekday()) + 6) % 7
		return summaryWindow{"week", today.AddDate(0, 0, -daysSinceMonday), now}, ""
	}
	fields := strings.Fields(args)
	if len(fields) != 3 || fields[0] != "sprint" {
		return summaryWindow{}, summaryHelp
	}
	from, errFrom := time.ParseInLocation(time.DateOnly, fields[1], z)
	lastDay, errLast := time.ParseInLocation(time.DateOnly, fields[2], z)
	if errFrom != nil || errLast != nil || lastDay.Before(from) || !from.Before(now) {
		return summaryWindow{}, summaryHelp
	}
	until := lastDay.AddDate(0, 0, 1)
	if until.After(now) {
		until = now
	}
	return summaryWindow{"sprint", from, until}, ""
}

func inPeriod(t time.Time, p summaryWindow) bool { return !t.Before(p.From) && t.Before(p.Until) }

func (b *bot) draftSummary(r dialogueRequest, goal Event, history []Event) dialogueAnswer {
	now := b.now()
	history = slices.Clone(history)
	slices.SortStableFunc(history, func(a, b Event) int { return instant(a.At).Compare(instant(b.At)) })
	args := strings.Fields(r.question)
	if r.groupScope() {
		args = args[1:]
	}
	period, info := summaryPeriod(strings.Join(args, " "), history, now, b.z)
	if info != "" {
		return dialogueAnswer{Answer: info}
	}
	history = slices.DeleteFunc(history, func(e Event) bool { return !inPeriod(instant(e.At), period) })
	if len(history) == 0 {
		return dialogueAnswer{Answer: "В выбранной области нет доступных сообщений за указанный период."}
	}
	in := Input{TimeZone: b.z.String(), Now: stamp(now), Period: &period, Request: "Сводка обсуждения", Scope: r.scopeLabel()}
	if goal.Id != "" && instant(goal.At).Before(period.Until) {
		in.Goal, in.Criterion, in.Deadline = goal.Text, goal.Criterion, goal.Deadline
	}
	in.Memory = b.requestMemory(r, goal.Id, history)
	in = in.compactHistory(history)
	if len(in.Messages) == 0 {
		return dialogueAnswer{Answer: "Не хватает доступной истории для сводки."}
	}
	partial := in.ContextTruncated || period.From.Before(plus(now, -b.days*86400))
	in.ContextTruncated = partial
	raw, ok := b.summaryModel(in)
	if !ok {
		return dialogueAnswer{
			Answer:      "Не удалось получить сводку от модели. Попробуйте ещё раз или сократите период.",
			Diagnostics: []string{"summary_model_error"},
		}
	}
	raw = stripJSONFence(raw)
	var result struct{ Items []summaryLine }
	if !strict(raw, &result) {
		return dialogueAnswer{
			Answer:      "Не удалось разобрать ответ модели для сводки. Попробуйте ещё раз или сократите период.",
			Diagnostics: []string{"summary_schema"},
		}
	}
	if len(result.Items) == 0 {
		return dialogueAnswer{
			Answer:      "Модель не нашла данных для сводки. Попробуйте ещё раз или сократите период.",
			Diagnostics: []string{"summary_empty"},
		}
	}
	if len(result.Items) > 5 {
		return dialogueAnswer{
			Answer:      "Не удалось составить сводку. Попробуйте ещё раз или сократите период.",
			Diagnostics: []string{"summary_too_many"},
		}
	}
	reply := dialogueAnswer{}
	parts := make([]string, 0, len(result.Items)+2)
	parts = append(parts, fmt.Sprintf("Сводка · %s · %s — %s (%s)", r.scopeLabel(), period.From.In(b.z).Format("02.01 15:04"), period.Until.In(b.z).Format("02.01 15:04"), b.z))
	if partial {
		parts = append(parts, "Сводка по доступным фрагментам истории.")
	}
	sections := map[string]string{"decision": "Решение", "result": "Результат", "disagreement": "Разногласие", "open": "Открытый вопрос", "next": "Следующий шаг"}
	for _, v := range result.Items {
		label := sections[v.Section]
		if label == "" || trim(v.Text) == "" || len([]rune(v.Text)) > 300 || len(v.Sources) > 3 || !dialogueEvidence(v.Sources, in) {
			return dialogueAnswer{
				Answer:      "Не удалось проверить источники сводки. Попробуйте ещё раз или сократите период.",
				Diagnostics: []string{"summary_sources"},
			}
		}
		var refs []string
		for _, id := range v.Sources {
			if !slices.Contains(reply.Sources, id) {
				reply.Sources = append(reply.Sources, id)
			}
			refs = append(refs, fmt.Sprint(slices.Index(reply.Sources, id)+1))
		}
		parts = append(parts, "• "+label+" — "+trim(withoutSourceNumbers(v.Text, v.Sources))+" ["+strings.Join(refs, ", ")+"]")
	}
	reply.Answer = strings.Join(parts, "\n")
	return reply
}
