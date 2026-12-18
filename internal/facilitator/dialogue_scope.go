package facilitator

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	sinceClock   = regexp.MustCompile(`(?:^|[^\pL\pN])(?:с|после)\s+([0-9]{1,2})[:.]([0-9]{2})(?:\s*мск)?(?:\s*(?:до|по)\s+([0-9]{1,2})[:.]([0-9]{2}))?`)
	recentPeriod = regexp.MustCompile(`за\s+последни[\pL]*\s+([0-9]{1,4})\s*(минут[\pL]*|час[\pL]*|дн[\pL]*|ден[\pL]*|недел[\pL]*)`)
)

func dialoguePeriod(question string, now time.Time, z *time.Location) (*summaryWindow, string) {
	text := strings.ToLower(question)
	local := now.In(z)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, z)
	if match := sinceClock.FindStringSubmatch(text); match != nil {
		date := day
		if strings.Contains(text, "вчера") {
			date = day.AddDate(0, 0, -1)
		}
		parse := func(hour, minute string) (time.Time, bool) {
			h, _ := strconv.Atoi(hour)
			m, _ := strconv.Atoi(minute)
			return time.Date(date.Year(), date.Month(), date.Day(), h, m, 0, 0, z), h < 24 && m < 60
		}
		from, ok := parse(match[1], match[2])
		if !ok || from.After(now) {
			return nil, "Уточните дату и время начала периода."
		}
		until := now.Add(time.Nanosecond)
		if match[3] != "" {
			end, valid := parse(match[3], match[4])
			if !valid || !end.After(from) {
				return nil, "Уточните конец периода. Он должен быть позже начала."
			}
			if end.Before(until) {
				until = end
			}
		} else if date.Before(day) {
			until = day
		}
		return &summaryWindow{Kind: "requested", From: from, Until: until}, ""
	}
	if match := recentPeriod.FindStringSubmatch(text); match != nil {
		n, _ := strconv.Atoi(match[1])
		if n <= 0 {
			return nil, "Укажите положительную длительность периода."
		}
		var from time.Time
		switch unit := match[2]; {
		case strings.HasPrefix(unit, "минут"):
			from = now.Add(-time.Duration(n) * time.Minute)
		case strings.HasPrefix(unit, "час"):
			from = now.Add(-time.Duration(n) * time.Hour)
		case strings.HasPrefix(unit, "недел"):
			from = local.AddDate(0, 0, -7*n)
		default:
			from = local.AddDate(0, 0, -n)
		}
		return &summaryWindow{Kind: "requested", From: from, Until: now.Add(time.Nanosecond)}, ""
	}
	for _, word := range contextWords(text) {
		switch word {
		case "вчера":
			return &summaryWindow{Kind: "requested", From: day.AddDate(0, 0, -1), Until: day}, ""
		case "сегодня":
			return &summaryWindow{Kind: "requested", From: day, Until: now.Add(time.Nanosecond)}, ""
		}
	}
	return nil, ""
}

func (r dialogueRequest) groupScope() bool {
	if r.summary {
		args := strings.Fields(r.question)
		return len(args) > 0 && strings.EqualFold(args[0], "group")
	}
	if r.event.Topic == 0 {
		return true
	}
	text := strings.ToLower(r.question)
	for _, phrase := range []string{"по всей группе", "во всей группе", "по всем темам", "во всех темах", "по всему чату", "во всём чате", "во всем чате", "из всех тем", "в группе за"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func (r dialogueRequest) scopeLabel() string {
	if r.groupScope() {
		return "группа"
	}
	if r.event.Topic == 0 {
		return "общий поток"
	}
	return "текущая тема"
}

func (b *bot) requestMemory(r dialogueRequest, goal string, history []Event) []memoryEntry {
	if !r.groupScope() {
		return b.topicMemory(r.event.Key(), goal, history)
	}
	return slices.DeleteFunc(b.db.groupMemory(r.event.Chat, goal, memoryContextSize), func(entry memoryEntry) bool {
		return !evidence(entry.Sources, history)
	})
}

func (r dialogueRequest) sourceLabel(e Event) string {
	if r.linkPrefix == "" {
		return "№" + e.Id
	}
	if e.Topic != 0 && e.Topic != r.event.Topic {
		return fmt.Sprintf("%s%d/%s", r.linkPrefix, e.Topic, e.Id)
	}
	return r.linkPrefix + e.Id
}
