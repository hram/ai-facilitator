package facilitator

import (
	"fmt"
	"slices"
	"strings"
)

var agreementStatus = map[string]string{
	"DRAFT":     "черновик",
	"ACTIVE":    "действует",
	"CANCELLED": "отменена",
	"REPLACED":  "заменена",
}

func agreementById(list []Agreement, id string) *Agreement {
	i := slices.IndexFunc(list, func(a Agreement) bool { return a.Id == id })
	if i < 0 {
		return nil
	}
	return &list[i]
}

func (b *bot) agreementSources(e Event, existing []string) []string {
	sources := slices.Clone(existing)
	if e.ReplyTo == "" || slices.Contains(sources, e.ReplyTo) {
		return sources
	}
	history := b.db.history(e.Chat, e.Topic)
	if slices.ContainsFunc(history, func(m Event) bool { return m.Id == e.ReplyTo }) {
		sources = append(sources, e.ReplyTo)
	}
	return sources
}

func agreementText(raw string) (string, bool) {
	text := trim(raw)
	if text == "" || len([]rune(text)) > 500 {
		return "", false
	}
	return text, true
}

func (b *bot) teamAgreementAction(e Event, leader bool, cmd, args string) change {
	switch cmd {
	case "/agreements":
		flag := strings.ToLower(trim(args))
		if flag != "" && flag != "all" {
			return say("Формат: /agreements или /agreements all.")
		}
		list := b.db.agreements(e.Chat)
		var lines []string
		for _, a := range list {
			if flag == "" && a.Status != "ACTIVE" {
				continue
			}
			line := fmt.Sprintf("• %s · %s · %s", a.Id, agreementStatus[a.Status], a.Text)
			switch a.Status {
			case "CANCELLED":
				if a.Reason != "" {
					line += " · причина: " + a.Reason
				}
			case "REPLACED":
				if a.ReplacedBy != "" {
					line += " · заменена на " + a.ReplacedBy
				}
			}
			lines = append(lines, line)
		}
		if len(lines) == 0 {
			if flag == "all" {
				return say("Договорённостей команды пока нет. Предложить: /agreement текст.")
			}
			return say("Активных договорённостей команды пока нет. Предложить: /agreement текст.")
		}
		header := "Договорённости команды:"
		if flag == "all" {
			header = "Договорённости команды (включая историю):"
		}
		return say(header + "\n" + strings.Join(lines, "\n"))
	case "/agreement":
		text, ok := agreementText(args)
		if !ok {
			return say("Напишите формулировку договорённости до 500 символов: /agreement текст.")
		}
		a := Agreement{
			Id:         "A" + e.Id,
			Chat:       e.Chat,
			Text:       text,
			Status:     "DRAFT",
			Sources:    b.agreementSources(e, nil),
			ProposedBy: e.Author,
			ProposedAt: e.At,
			Version:    1,
		}
		return change{
			reply:      fmt.Sprintf("Черновик %s: %s\nПодтвердить: /confirm %s. Отменить: /cancel %s причина.", a.Id, a.Text, a.Id, a.Id),
			agreements: []Agreement{a},
		}
	}
	id, rest := split(args, " ")
	id = strings.ToUpper(id)
	list := b.db.agreements(e.Chat)
	a := agreementById(list, id)
	if a == nil {
		if cmd == "/confirm" || cmd == "/cancel" {
			return say("Укажите ID договорённости из /agreements all.")
		}
		return say("Укажите ID договорённости из /agreements.")
	}
	switch cmd {
	case "/confirm":
		if !leader {
			return say("Подтвердить договорённость может только ведущий.")
		}
		if a.Status != "DRAFT" {
			return say("Подтвердить можно только черновик. Текущий статус: " + agreementStatus[a.Status] + ".")
		}
		a.Status = "ACTIVE"
		a.ConfirmedBy = e.Author
		a.Confirmation = e.Id
		a.ConfirmedAt = e.At
		return change{reply: "Договорённость " + a.Id + " действует: " + a.Text, agreements: []Agreement{*a}}
	case "/cancel":
		ok := leader || a.Status == "DRAFT" && a.ProposedBy == e.Author
		if !ok {
			return say("Отменить активную договорённость может только ведущий.")
		}
		if !one(a.Status, "DRAFT", "ACTIVE") {
			return say("Договорённость уже " + agreementStatus[a.Status] + ".")
		}
		a.Status = "CANCELLED"
		a.CancelledBy = e.Author
		a.Cancellation = e.Id
		a.CancelledAt = e.At
		a.Reason = trim(rest)
		reply := "Договорённость " + a.Id + " отменена."
		if a.Reason != "" {
			reply += " Причина: " + a.Reason
		}
		return change{reply: reply, agreements: []Agreement{*a}}
	case "/replace":
		if !leader {
			return say("Заменить договорённость может только ведущий.")
		}
		if a.Status != "ACTIVE" {
			return say("Заменить можно только действующую договорённость. Текущий статус: " + agreementStatus[a.Status] + ".")
		}
		text, ok := agreementText(rest)
		if !ok {
			return say("Напишите новую формулировку до 500 символов: /replace A3 новый текст.")
		}
		next := Agreement{
			Id:           "A" + e.Id,
			Chat:         e.Chat,
			Text:         text,
			Status:       "ACTIVE",
			Sources:      b.agreementSources(e, a.Sources),
			ProposedBy:   e.Author,
			ProposedAt:   e.At,
			ConfirmedBy:  e.Author,
			Confirmation: e.Id,
			ConfirmedAt:  e.At,
			Replaces:     a.Id,
			Version:      a.Version + 1,
		}
		if next.Version == 1 {
			next.Version = 2
		}
		a.Status = "REPLACED"
		a.ReplacedBy = next.Id
		return change{
			reply:      fmt.Sprintf("Договорённость %s заменена на %s: %s", a.Id, next.Id, next.Text),
			agreements: []Agreement{*a, next},
		}
	}
	return say("Неизвестная команда договорённостей.")
}
