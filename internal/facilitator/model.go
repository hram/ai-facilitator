package facilitator

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type models struct{ Analyst, Arbiter model }

type Models = models

func modelFor(name string, arbiter bool) model {
	if name == "" {
		return nil
	}
	if name != "real" {
		a := lines(name)
		return func(Input) (string, bool) {
			if len(a) == 0 {
				return "", false
			}
			v := a[0]
			a = a[1:]
			return v, true
		}
	}
	prompt := analystPrompt
	if arbiter {
		prompt = arbiterPrompt + "\n" + rulesPrompt
	}
	return realModel(prompt)
}

func ModelFor(name string, arbiter bool) model { return modelFor(name, arbiter) }

func NewModels(analyst, arbiter model) Models { return models{Analyst: analyst, Arbiter: arbiter} }

func (m models) AssessContext(g Event, h []Event, tick Event, previous []string, prepare func(Input, []Event) Input) (Decision, string) {
	return m.assessContext(g, h, tick, previous, prepare)
}

func evidence(ids []string, h []Event) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || !slices.ContainsFunc(h, func(e Event) bool { return e.Id == id }) {
			return false
		}
		seen[id] = true
	}
	return len(ids) > 0
}

var (
	reasonPattern   = regexp.MustCompile("^[A-Z_]{1,48}$")
	obstaclePattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
)

func (m models) assess(g Event, h []Event, tick Event, previous []string) (Decision, string) {
	return m.assessContext(g, h, tick, previous, nil)
}

func (m models) assessContext(g Event, h []Event, tick Event, previous []string, prepare func(Input, []Event) Input) (d Decision, report string) {
	d.Review = Review{Verdict: "SILENT", Reason: "ANALYST_ERROR", Sources: []string{tick.Id}}
	if g.Id == "" {
		d.Review.Reason = "NO_GOAL"
		return d, "Наблюдение: цель не задана"
	}
	if len(h) == 0 {
		return d, "Наблюдение: нет сообщений"
	}
	in := Input{
		Goal:               g.Text,
		Criterion:          g.Criterion,
		Deadline:           g.Deadline,
		Now:                tick.At,
		OpenQuestions:      append([]string{}, tick.OpenQuestions...),
		ConfirmedDecisions: append([]string{}, tick.ConfirmedDecisions...),
	}
	if prepare == nil {
		in.Messages = in.RecentHistory(h)
	} else {
		in = prepare(in, h)
	}
	h = in.Messages
	if len(h) == 0 {
		return d, "Наблюдение: превышен размер контекста"
	}
	raw, ok := m.Analyst(in)
	if !ok {
		return d, "Ошибка модели или сети. Наблюдение"
	}
	if trim(raw) == "" {
		d.Review.Reason = "ANALYST_EMPTY"
		return d, "Пустой ответ аналитика. Наблюдение"
	}
	var a Assessment
	var fields map[string]json.RawMessage
	if !strict(raw, &a) || json.Unmarshal([]byte(raw), &fields) != nil || len(fields) != 6 ||
		fields["missing"] == nil || string(fields["missing"]) == "null" || fields["question"] == nil ||
		!one(a.Relation, "RELATED", "UNCERTAIN", "UNRELATED") ||
		!one(a.Situation, "REPETITION", "INTERPRETATIONS", "BLOCKER", "PROPOSAL", "DISCUSSION", "OFF_TOPIC") ||
		!one(a.Action, "ASK", "OBSERVE") {
		return d, "Ошибка JSON или схемы. Наблюдение"
	}
	if !evidence(a.Facts, h) {
		return d, "Ошибка источников. Наблюдение"
	}
	q := ""
	if a.Question != nil {
		q = trim(*a.Question)
	}
	n := len([]rune(q))
	validQuestion := strings.HasSuffix(q, "?") && strings.Count(q, "?") == 1 &&
		n >= 3 && n <= 300 && trim(a.Missing) != ""
	if (a.Action == "ASK" && !validQuestion) || (a.Action == "OBSERVE" && a.Question != nil) {
		return d, "Ошибка схемы вопроса. Наблюдение"
	}
	facts := []string{}
	for _, id := range a.Facts {
		for _, e := range h {
			if e.Id == id {
				facts = append(facts, "["+id+"] "+e.Text)
			}
		}
	}
	report = fmt.Sprintf("Факты: %s\nГипотеза: %s, %s. Не хватает: %s\n",
		strings.Join(facts, " | "), a.Relation, a.Situation, a.Missing)
	d.Review.Sources = a.Facts
	if a.Action != "ASK" || a.Relation != "RELATED" || one(a.Situation, "DISCUSSION", "OFF_TOPIC") {
		d.Review.Reason = "OBSERVE"
		return d, report + "Наблюдение без вопроса"
	}
	if m.Arbiter == nil {
		return d, report + "Проект вопроса: " + q
	}
	in.Candidate = &a
	in.PreviousObstacles = previous
	raw, ok = m.Arbiter(in)
	d.Review.Reason = "ARBITER_ERROR"
	if !ok {
		return
	}
	if trim(raw) == "" {
		d.Review.Reason = "ARBITER_EMPTY"
		return
	}
	var r Review
	if !strict(raw, &r) ||
		!one(r.Verdict, "SPEAK", "SILENT", "WAIT") ||
		!reasonPattern.MatchString(r.Reason) ||
		!evidence(r.Sources, h) ||
		r.Change != "" && !slices.Contains(r.Sources, r.Change) ||
		r.Verdict == "SPEAK" && !obstaclePattern.MatchString(r.Obstacle) {
		return
	}
	d.Review = r
	if r.Verdict == "SPEAK" {
		d.Question = q
	}
	return
}
