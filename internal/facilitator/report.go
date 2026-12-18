package facilitator

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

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
