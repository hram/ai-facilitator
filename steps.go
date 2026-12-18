package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var ready = regexp.MustCompile("(?i)(^|[.!;,]\\s*)(я\\s+)?(проверю|сравню|измерю|подготовлю|сделаю|возьму|" +
	"беру на себя|займусь|проведу|пришлю|соберу|реализую|протестирую)([^а-яё]|$)")

var outcome = regexp.MustCompile("(?i)(^|[^а-яё])(готово|завершил[аи]?|проверил[аи]?|сравнил[аи]?|" +
	"выполнил[аи]?|сделал[аи]?|тесты.{0,30}прошли|результат[: ])")

var (
	clockText   = regexp.MustCompile("[0-9]+:[0-9]+")
	namedDay    = regexp.MustCompile(`([0-9]+)\s+([а-я]+)(\s+([0-9]{4}))?`)
	approximate = regexp.MustCompile("[0-9][./-][0-9]|(^|[^а-яё])(или|следующ[а-яё]*|примерно|около)([^а-яё]|$)")
)

func parseTime(raw string, now time.Time, z *time.Location) string {
	raw = trim(raw)
	if exact, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		if exact.After(now) {
			return stamp(exact)
		}
		return ""
	}
	layout := "2006-01-02T15:04"
	if len(raw) == 19 && raw[10] == 'T' {
		layout += ":05"
	}
	if _, err := time.Parse(layout, raw); err != nil {
		s := strings.ToLower(raw)
		clocks := clockText.FindAllString(s, -1)
		if len(clocks) != 1 || approximate.MatchString(s) {
			return ""
		}
		clock := clocks[0]
		if len(clock) == 4 {
			clock = "0" + clock
		}
		today := now.In(z)
		days := []int{}
		words := strings.FieldsFunc(s, func(r rune) bool { return (r < 'а' || r > 'я') && r != 'ё' })
		if slices.Contains(words, "завтра") || slices.Contains(words, "завтрашним") {
			days = append(days, 1)
		}
		if slices.Contains(words, "сегодня") {
			days = append(days, 0)
		}
		for i, d := range strings.Fields("воскресенье понедельник вторник среду четверг пятницу субботу") {
			if slices.Contains(words, d) {
				days = append(days, (i-int(today.Weekday())+7)%7)
			}
		}
		if len(days) != 1 {
			return ""
		}
		date := today.AddDate(0, 0, days[0])
		months := strings.Fields("января февраля марта апреля мая июня июля августа сентября октября ноября декабря")
		seen := false
		for _, parts := range namedDay.FindAllStringSubmatch(s, -1) {
			i := slices.Index(months, parts[2])
			if i < 0 {
				continue
			}
			day, err := strconv.Atoi(parts[1])
			if err != nil || seen || int(date.Month()) != i+1 || day != date.Day() ||
				parts[4] != "" && parts[4] != date.Format("2006") {
				return ""
			}
			seen = true
		}
		raw = date.Format(time.DateOnly) + "T" + clock
		layout = "2006-01-02T15:04"
	}
	t, err := time.ParseInLocation(layout, raw, z)
	if err != nil || !t.After(now) || t.Format(layout) != raw {
		return ""
	}
	// A repeated wall time at a DST transition needs an explicit offset.
	_, off := t.Zone()
	for _, delta := range []int{-1, 1} {
		_, other := t.AddDate(0, 0, delta).Zone()
		if off != other && plus(t, off-other).Format(layout) == raw {
			return ""
		}
	}
	return stamp(t)
}

type change struct {
	reply      string
	step       *Step
	feedback   *Feedback
	goal       *Event
	pause      *bool
	agreements []Agreement
}

func say(s string) change { return change{reply: s} }

func (s Step) timerKey() string { return fmt.Sprintf("%d/%s/%d", s.Chat, s.Id, s.Version) }

func (s Step) describe(z *time.Location) string {
	local := func(v string) string {
		if v == "" {
			return "—"
		}
		return instant(v).In(z).Format("2006-01-02T15:04")
	}
	owner := s.Owner
	if owner == "" {
		owner = "не указан"
	}
	v := fmt.Sprintf("%s %s · %s · исполнитель %s · срок %s · напомнить %s (%s)",
		s.Id, s.State, s.Text, owner, local(s.Deadline), local(s.Reminder), z)
	if s.Question != "" {
		v += " · " + s.Question
	}
	if s.Result != "" {
		v += " · результат: " + s.Result
	}
	if s.Blocker != "" {
		v += " · препятствие: " + s.Blocker
	}
	if s.Pending != "" {
		v += " · результат на подтверждении"
	}
	return v
}

func split(s, sep string) (string, string) {
	a, b, _ := strings.Cut(s, sep)
	return trim(a), trim(b)
}

func (b *bot) agreement(e Event, leader bool, cmd, args string) change {
	if id, _ := split(args, " "); (cmd == "/confirm" || cmd == "/cancel") &&
		strings.HasPrefix(strings.ToUpper(id), "A") {
		return b.teamAgreementAction(e, leader, cmd, args)
	}
	g := b.db.goal(e.Chat)
	natural := cmd == ""
	if g.Id == "" || instant(e.At).Before(instant(g.At)) {
		if natural {
			return change{}
		}
		return say("Сначала задайте цель.")
	}
	ss := slices.DeleteFunc(b.db.steps(e.Chat), func(s Step) bool { return s.Goal != g.Id || s.Topic != e.Topic })
	if cmd == "/steps" {
		var list []string
		for _, s := range ss {
			list = append(list, s.describe(b.z))
		}
		if len(list) == 0 {
			return say("Шагов нет.")
		}
		return say(strings.Join(list, "\n"))
	}
	if cmd == "/commitments" {
		var list []string
		drafts := 0
		for _, s := range ss {
			if s.Confirmation == "" {
				if one(s.State, "DRAFT", "") {
					drafts++
				}
				continue
			}
			list = append(list, s.describe(b.z))
		}
		if len(list) == 0 {
			text := "Подтверждённых обязательств по текущей цели нет."
			if drafts > 0 {
				text += fmt.Sprintf(" Черновиков без подтверждения: %d.", drafts)
			}
			return say(text)
		}
		if drafts > 0 {
			list = append(list, fmt.Sprintf("Черновиков без подтверждения: %d.", drafts))
		}
		return say(strings.Join(list, "\n"))
	}
	questions := func() []Decision {
		return slices.DeleteFunc(b.db.past(e.Chat, true), func(d Decision) bool {
			return d.Topic != e.Topic || d.Goal != g.Id || d.Delivery != "SENT"
		})
	}
	id, rest := split(args, " ")
	id = strings.ToUpper(id)
	if cmd == "/feedback" {
		rating := strings.ToLower(rest)
		for _, d := range questions() {
			if fmt.Sprint("Q", d.UpdateId) == id && one(rating, "помогло", "лишнее", "исказил смысл") {
				return change{reply: "Отзыв о " + id + " сохранён.", feedback: &Feedback{e.Chat, id, e.Author, e.Id, rating, e.At}}
			}
		}
		return say("Укажите ID вопроса из /status и оценку: помогло, лишнее или исказил смысл.")
	}
	allowed := func(s Step) bool { return s.Owner == e.Author || s.Owner == "" && leader }
	save := func(s Step, msg string) change {
		if !slices.Contains(s.Sources, e.Id) {
			s.Sources = append(s.Sources, e.Id)
		}
		return change{reply: msg, step: &s}
	}
	parse := func(v string) string { return parseTime(v, b.now(), b.z) }
	clarify := say("Уточните дату и время, например 2026-12-22T15:00 (" + b.z.String() + "). Напоминание не изменено.")
	draft := func(s Step, ambiguous bool) change {
		hint := ""
		if ambiguous {
			hint = "Уточните срок через /edit. "
		}
		return save(s, fmt.Sprintf("Черновик: %s\n%s/confirm %s [| время напоминания], /edit %s текст [| срок], /reject %s",
			s.describe(b.z), hint, s.Id, s.Id, s.Id))
	}
	confirm := func(s Step, when string) change {
		if when != "" {
			s.Reminder = parse(when)
			if s.Reminder == "" {
				return clarify
			}
			s.Consent = e.Id
		}
		s.State = "OPEN"
		s.ConfirmedBy = e.Author
		s.Confirmation = e.Id
		s.ConfirmedAt = e.At
		return save(s, "Подтверждено: "+s.describe(b.z))
	}
	complete := func(s Step, value, source string) change {
		s.State = "DONE"
		s.Result = value
		s.ResultSource = source
		s.ResultConfirmation = e.Id
		s.CompletedAt = e.At
		s.Pending = ""
		return save(s, s.Id+": результат сохранён. Цель остаётся открытой.")
	}
	text := trim(e.Text)
	lower := strings.ToLower(text)
	if natural {
		if strings.ContainsAny(text, "?") || strings.Contains(lower, "если ") || strings.Contains(lower, " не ") {
			return change{}
		}
		confirming := strings.HasPrefix(lower, "подтверждаю")
		if confirming || outcome.MatchString(text) {
			var choices, matches []Step
			for _, s := range ss {
				if !allowed(s) {
					continue
				}
				if confirming && (s.State == "DRAFT" || s.Pending != "") || !confirming && one(s.State, "OPEN", "BLOCKED") {
					choices = append(choices, s)
					if slices.Contains(s.Sources, e.ReplyTo) {
						matches = append(matches, s)
					}
				}
			}
			if len(matches) == 1 {
				choices = matches
			}
			if len(choices) > 1 || len(choices) == 1 && confirming && e.ReplyTo != "" && len(matches) == 0 {
				return say("Укажите номер шага из /steps.")
			}
			if len(choices) == 1 {
				s := choices[0]
				if !confirming {
					s.Pending = text
					s.ResultSource = e.Id
					return save(s, fmt.Sprintf("Результат для %s: %s\nПодтвердите /accept %s или отклоните /discard %s.",
						s.Id, text, s.Id, s.Id))
				}
				if s.Pending != "" && strings.HasPrefix(lower, "подтверждаю результат") &&
					(e.ReplyTo == s.ResultSource || lower == "подтверждаю результат") {
					return complete(s, s.Pending, s.ResultSource)
				}
				if s.State == "DRAFT" && !strings.Contains(lower, "результат") &&
					(len(matches) == 1 || lower == "подтверждаю" || strings.HasPrefix(lower, "подтверждаю запись")) {
					when := ""
					if i := strings.Index(lower, "напомни"); i >= 0 {
						when = lower[i:]
					}
					return confirm(s, when)
				}
			}
		}
		if !ready.MatchString(text) {
			return change{}
		}
	}
	if natural || one(cmd, "/step", "/teamstep") {
		if cmd == "/teamstep" && !leader {
			return say("Шаг без исполнителя фиксирует ведущий.")
		}
		body, date := split(args, "|")
		if natural {
			body = text
			date = text
		}
		if body == "" {
			return say("Укажите формулировку шага.")
		}
		due := parse(date)
		if !natural && date != "" && due == "" {
			return clarify
		}
		s := Step{
			Id:        "S" + e.Id,
			Chat:      e.Chat,
			Topic:     e.Topic,
			Goal:      g.Id,
			GoalText:  g.Text,
			Text:      body,
			Owner:     e.Author,
			Deadline:  due,
			CreatedAt: e.At,
			State:     "DRAFT",
			Version:   1,
			Evidence:  []string{},
		}
		if cmd == "/teamstep" {
			s.Owner = ""
		}
		h := b.db.history(e.Chat, e.Topic)
		var proposal Event
		for i, v := range h {
			if instant(v.At).Before(instant(g.At)) {
				continue
			}
			if v.Id == e.ReplyTo {
				proposal = v
				break
			}
			if i >= len(h)-3 && strings.HasPrefix(strings.ToLower(v.Text), "предлагаю") {
				proposal = v
			}
		}
		if proposal.Id != "" {
			s.Sources = []string{proposal.Id}
		}
		for _, d := range questions() {
			for _, src := range d.Review.Sources {
				if src == e.ReplyTo || src == proposal.ReplyTo {
					s.Obstacle = d.Review.Obstacle
					s.Evidence = d.Review.Sources
					s.Question = fmt.Sprint("Q", d.UpdateId)
				}
			}
		}
		mentionsTime := strings.ContainsAny(lower, "0123456789") ||
			strings.Contains(lower, "завтра") || strings.Contains(lower, "сегодня")
		return draft(s, natural && due == "" && mentionsTime)
	}
	i := slices.IndexFunc(ss, func(s Step) bool { return s.Id == id })
	if i < 0 {
		return say("Укажите ID шага из /steps.")
	}
	s := ss[i]
	if !allowed(s) {
		return say("Нужен сам исполнитель или ведущий для шага без исполнителя.")
	}
	body, when := split(rest, "|")
	invalid := say("Проверьте состояние шага и аргументы команды.")
	if s.State == "DRAFT" {
		switch cmd {
		case "/confirm":
			if rest == "|" {
				return clarify
			}
			return confirm(s, trim(strings.TrimPrefix(rest, "|")))
		case "/reject":
			s.State = "REJECTED"
			return save(s, id+" отклонён.")
		case "/edit":
			if body == "" {
				return invalid
			}
			s.Text = body
			s.Deadline = parse(when)
			if when != "" && s.Deadline == "" {
				return clarify
			}
			return draft(s, false)
		}
		return invalid
	}
	if !one(s.State, "OPEN", "BLOCKED") {
		return invalid
	}
	switch cmd {
	case "/result":
		if rest != "" {
			return complete(s, rest, e.Id)
		}
	case "/accept":
		if s.Pending != "" {
			return complete(s, s.Pending, s.ResultSource)
		}
	case "/discard":
		s.Pending = ""
		s.ResultSource = ""
		return save(s, "Черновик результата снят.")
	case "/cancel":
		s.Pending = ""
		s.State = "CANCELLED"
		return save(s, id+" отменён.")
	case "/block":
		if rest != "" {
			s.State = "BLOCKED"
			s.Pending = ""
			s.Blocker = rest
			return save(s, id+" заблокирован. Какой следующий шаг поможет снять препятствие?")
		}
	case "/move":
		s.Deadline = parse(body)
		s.Reminder = parse(when)
		if s.Deadline == "" || when != "" && s.Reminder == "" {
			return clarify
		}
		s.Consent = ""
		if s.Reminder != "" {
			s.Consent = e.Id
		}
		s.State = "OPEN"
		s.Version++
		s.Pending = ""
		s.Blocker = ""
		return save(s, s.describe(b.z))
	}
	return invalid
}
