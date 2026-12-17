package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

func score(l Label, ds []Decision, early bool) string {
	var spoken []Decision
	failed := false
	for _, d := range ds {
		switch d.Review.Reason {
		case "ANALYST_EMPTY", "ARBITER_EMPTY":
			return "EMPTY"
		case "ANALYST_ERROR", "ARBITER_ERROR":
			failed = true
		}
		if d.Review.Verdict == "SPEAK" {
			spoken = append(spoken, d)
		}
	}
	switch {
	case failed:
		return "ERROR"
	case len(ds) == 0 && !early:
		return "MISSING"
	case l.From == "" && len(spoken) == 0:
		return "QUIET"
	case l.From == "" || len(spoken) > 1:
		return "EXTRA"
	case len(spoken) == 0:
		return "MISS"
	case instant(spoken[0].At).Before(instant(l.From)) || instant(spoken[0].At).After(instant(l.To)):
		return "TIME"
	default:
		return "REVIEW"
	}
}

func evaluate(real bool, dir string) string {
	labels := decode[[]Label](read("evaluation/labels.json"))
	mode, name := "fixture", "fixture"
	var answers []string
	if real {
		mode = "real"
		name = env("LLM_MODEL", defaultModel)
	} else {
		answers = lines("fixtures/evaluation.jsonl")
		require(len(answers) == len(labels), "Проверьте fixtures/evaluation.jsonl")
	}
	p, z := policyEnv(), zone()
	check(os.MkdirAll(dir, 0o700))
	f, err := os.CreateTemp(dir, "evaluation-"+mode+"-*.txt")
	check(err)
	defer closeResource(f)
	line := func(format string, args ...any) {
		_, err := fmt.Fprintf(io.MultiWriter(os.Stdout, f), format+"\n", args...)
		check(err)
	}
	line("Синтетические диалоги | %s | %s | analyst-v1 arbiter-v1 rules-v1", stamp(time.Now()), name)
	extra := ""
	if name == defaultModel {
		extra = " reasoning_effort=low"
	}
	line("UTC | зона команды %s | %+v | temperature=0 max_tokens=2048%s", z, p, extra)
	counts := map[string]int{}
	for i, l := range labels {
		es := events("evaluation/dialogues/" + l.Id + ".jsonl")
		end := es[len(es)-1].At
		early := false
		for _, e := range es {
			if e.Kind == "message" {
				early = plus(instant(e.At), p.Pause).After(instant(end))
			}
		}
		m := models{func(Input) (string, bool) { return answers[i], true }, func(in Input) (string, bool) {
			return jsonText(Review{Verdict: "SPEAK", Reason: "FIXTURE", Sources: in.Candidate.Facts, Obstacle: "example"}), true
		}}
		if real {
			m = models{modelFor("real", false), modelFor("real", true)}
		}
		j := open("")
		replay(j, es, m, p, z, io.Discard)
		ds := j.decisions(es[0].Chat)
		check(j.Close())
		status := score(l, ds, early)
		counts[status]++
		expected := "SILENT до " + end
		if l.From != "" {
			expected = "SPEAK " + l.From + " .. " + l.To
		}
		line("\n%s %s | ожидание %s | %s", l.Id, l.Title, expected, status)
		line("Смысл: %s. Недопустимо: %s.", l.Meaning, l.Forbidden)
		if len(ds) == 0 {
			reason := "нет решения"
			if early {
				reason = "SILENT PAUSE"
			}
			line("%s | %s", end, reason)
		}
		for _, d := range ds {
			line("%s | %s %s %v | %s", d.At, d.Review.Verdict, d.Review.Reason, d.Review.Sources, d.Question)
		}
	}
	summary := fmt.Sprint("Всего ", len(labels))
	for _, k := range strings.Fields("REVIEW QUIET MISS EXTRA TIME MISSING EMPTY ERROR") {
		summary += fmt.Sprintf(" | %s=%d", k, counts[k])
	}
	line("\n%s", summary)
	line("REVIEW требует ручной проверки смысла. Сбои не засчитываются как молчание.")
	fmt.Println("Отчёт:", f.Name())
	return f.Name()
}

func report(j journal, chat int64, start, end time.Time, labels []Independent) string {
	require(start.Before(end), "Начало периода должно предшествовать концу")
	before := func(v string) bool { return v != "" && instant(v).Before(end) }
	inside := func(v string) bool { return before(v) && !instant(v).Before(start) }
	sent := map[string]Decision{}
	var period, missing, chains, independent []string
	unknown, drafts, confirmed, completed := 0, 0, 0, 0
	old := false
	for _, d := range j.past(chat, true) {
		if d.Delivery == "UNKNOWN" && inside(d.At) {
			unknown++
		}
		if d.Delivery == "SENT" {
			q := fmt.Sprint("Q", d.UpdateId)
			sent[q] = d
			if inside(d.At) {
				period = append(period, q)
			}
		}
	}
	ratings := map[string]int{}
	known, helpful := map[string]bool{}, map[string]bool{}
	for _, f := range j.feedback(chat) {
		if f.At == "" {
			old = true
		}
		if _, ok := sent[f.Question]; ok && before(f.At) {
			known[f.Question] = true
			if f.Rating == "помогло" {
				helpful[f.Question] = true
			}
			if inside(f.At) {
				ratings[f.Rating]++
			}
		}
	}
	for _, q := range period {
		if !known[q] {
			missing = append(missing, q)
		}
	}
	for _, s := range j.steps(chat) {
		if s.CreatedAt == "" {
			old = true
		}
		if inside(s.CreatedAt) && !before(s.ConfirmedAt) {
			drafts++
		}
		if inside(s.ConfirmedAt) {
			confirmed++
		}
		if !inside(s.CompletedAt) || s.ResultConfirmation == "" {
			continue
		}
		completed++
		d := sent[s.Question]
		if helpful[s.Question] && s.Goal == d.Goal && s.Topic == d.Topic &&
			len(s.Evidence) > 0 && s.Obstacle != "" && s.Confirmation != "" && s.ResultSource != "" {
			chains = append(chains, fmt.Sprintf("%s → %s %v → %s → %s [%s] → [%s, %s]",
				s.Goal, s.Obstacle, s.Evidence, s.Question, s.Id, s.Confirmation, s.ResultSource, s.ResultConfirmation))
		}
	}
	for _, l := range labels {
		if l.Chat == chat && inside(l.At) && evidence(l.Sources, j.history(chat, l.Topic)) {
			v := fmt.Sprintf("тема %s %v", topicName(l.Topic), l.Sources)
			if !slices.Contains(independent, v) {
				independent = append(independent, v)
			}
		}
	}
	if len(independent) == 0 {
		independent = append(independent, "нет подтверждённых отметок")
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Чат %d | UTC [%s, %s)\nИнициативных вопросов: %d, исход неизвестен: %d\n",
		chat, stamp(start), stamp(end), len(period), unknown)
	for _, rating := range []string{"помогло", "лишнее", "исказил смысл"} {
		fmt.Fprintf(&out, "%s: %d\n", rating, ratings[rating])
	}
	fmt.Fprintf(&out, "Вопросов без отзыва: %d %s\nПредложений без подтверждения: %d\n"+
		"Подтверждённых шагов: %d\nШагов с результатом: %d\n"+
		"Полных цепочек с отметкой «помогло»: %d\n",
		len(missing), strings.Join(missing, ", "), drafts, confirmed, completed, len(chains))
	for _, s := range chains {
		fmt.Fprintln(&out, s)
	}
	fmt.Fprintln(&out, "Самостоятельные решения по разметке:", strings.Join(independent, ", "))
	if old {
		fmt.Fprintln(&out, "Есть старые записи без дат. Показатели за период могут быть неполными.")
	}
	return out.String()
}
