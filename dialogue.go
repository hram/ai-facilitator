package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

//go:embed prompts/dialogue-v1.txt
var dialoguePrompt string

type messageEntity struct {
	Type   string
	Offset int
	Length int
}

type dialogueRequest struct {
	event      Event
	messageID  int64
	question   string
	linkPrefix string
	summary    bool
	mode       string
}

type dialogueAnswer struct {
	Answer      string
	Sources     []string
	Diagnostics []string
}

func (m message) mention(username string) (string, bool) {
	if username == "" || len(m.Entities) == 0 {
		return "", false
	}
	units := utf16.Encode([]rune(m.Text))
	entities := slices.Clone(m.Entities)
	slices.SortFunc(entities, func(a, b messageEntity) int {
		if a.Offset < b.Offset {
			return -1
		}
		if a.Offset > b.Offset {
			return 1
		}
		return 0
	})
	var question strings.Builder
	end := 0
	for _, entity := range entities {
		if entity.Type != "mention" || entity.Offset < end ||
			entity.Offset > len(units) || entity.Length <= 0 ||
			entity.Length > len(units)-entity.Offset {
			continue
		}
		next := entity.Offset + entity.Length
		if !strings.EqualFold(string(utf16.Decode(units[entity.Offset:next])), "@"+username) {
			continue
		}
		question.WriteString(string(utf16.Decode(units[end:entity.Offset])))
		question.WriteByte(' ')
		end = next
	}
	if end == 0 {
		return "", false
	}
	question.WriteString(string(utf16.Decode(units[end:])))
	return trim(question.String()), true
}

func (m message) linkPrefix() string {
	if m.Chat.Type != "supergroup" {
		return ""
	}
	if m.Chat.Username != "" {
		if !telegramUsernamePattern.MatchString(m.Chat.Username) {
			return ""
		}
		return "https://t.me/" + m.Chat.Username + "/"
	}
	id, ok := strings.CutPrefix(strconv.FormatInt(m.Chat.Id, 10), "-100")
	if !ok || id == "" {
		return ""
	}
	return "https://t.me/c/" + id + "/"
}

func (b *bot) cancelRequest(id int64) {
	b.requests = slices.DeleteFunc(b.requests, func(r dialogueRequest) bool {
		return r.messageID == id
	})
}

func (b *bot) dialogueHistory(r dialogueRequest) []Event {
	cutoff := plus(b.now(), -86400*b.days)
	var history []Event
	if r.groupScope() {
		history = b.db.groupHistory(r.event.Chat)
	} else {
		history = b.db.history(r.event.Chat, r.event.Topic)
	}
	slices.SortStableFunc(history, func(a, b Event) int { return instant(a.At).Compare(instant(b.At)) })
	history = slices.DeleteFunc(history, func(e Event) bool {
		return instant(e.At).Before(cutoff)
	})
	return namesFromTopic(history)
}

func (b *bot) draftAnswer(r dialogueRequest, goal Event, history []Event) dialogueAnswer {
	mode := r.modeName()
	if r.question == "" {
		r.question = defaultFacilitationRequest(mode)
	}
	now := b.now()
	period, info := dialoguePeriod(r.question, now, b.z)
	if info != "" {
		return dialogueAnswer{Answer: info}
	}
	if period != nil {
		history = slices.DeleteFunc(slices.Clone(history), func(e Event) bool { return !inPeriod(instant(e.At), *period) })
	}
	if len(history) == 0 {
		if period != nil && period.From.Before(plus(now, -86400*b.days)) {
			return dialogueAnswer{Answer: fmt.Sprintf("За запрошенный период нет доступных сообщений. История хранится %d дней.", b.days)}
		}
		switch r.scopeLabel() {
		case "группа":
			return dialogueAnswer{Answer: "В доступной истории группы за этот период нет сообщений."}
		default:
			return dialogueAnswer{Answer: "В доступной истории этой темы за этот период нет сообщений."}
		}
	}
	in := Input{
		Mode:               mode,
		Scope:              r.scopeLabel(),
		Period:             period,
		Request:            r.question,
		Memory:             b.requestMemory(r, goal.Id, history),
		TimeZone:           b.z.String(),
		Goal:               goal.Text,
		Criterion:          goal.Criterion,
		Deadline:           goal.Deadline,
		Now:                stamp(now),
		OpenQuestions:      []string{},
		ConfirmedDecisions: []string{},
	}
	if b.compact {
		if period == nil && !r.groupScope() {
			in.Progress = b.contextSteps(r.event.key(), goal.Id)
		}
		in = in.compactHistory(history)
	} else {
		in.Messages = in.recentHistory(history)
	}
	if period != nil && period.From.Before(plus(now, -86400*b.days)) {
		in.ContextTruncated = true
	}
	if len(in.Messages) == 0 {
		return dialogueAnswer{Answer: "Доступный фрагмент истории не помещается в запрос."}
	}

	var diagnostics []string
	for attempt := 0; attempt < 2; attempt++ {
		result := b.dialogue(in)
		if result.failure != "" {
			diagnostics = append(diagnostics, result.failure)
			if !result.retryable {
				break
			}
			in.ResponseCorrection = "Верни короткий ответ в одном JSON-объекте с полями answer и sources."
			continue
		}
		reply, ok := parseDialogueAnswer(result.text)
		if !ok {
			diagnostics = append(diagnostics, "dialogue_schema")
			in.ResponseCorrection = "Предыдущий ответ не разобран. Верни только JSON с непустым answer и массивом sources из ID входных сообщений."
			continue
		}
		if !dialogueEvidence(reply.Sources, in) {
			return dialogueAnswer{
				Answer:      "В доступном фрагменте переписки недостаточно данных для ответа.",
				Diagnostics: append(diagnostics, "dialogue_insufficient_sources"),
			}
		}
		reply.Answer = withoutSourceNumbers(reply.Answer, reply.Sources)
		reply.Sources = reply.Sources[:min(5, len(reply.Sources))]
		reply.Diagnostics = diagnostics
		return reply
	}
	text := "Не удалось получить ответ от модели. Попробуйте ещё раз."
	if len(diagnostics) > 0 && diagnostics[len(diagnostics)-1] == "dialogue_schema" {
		text = "Модель вернула ответ в неверном формате. Попробуйте переформулировать вопрос."
	}
	return dialogueAnswer{Answer: text, Diagnostics: diagnostics}
}

func parseDialogueAnswer(raw string) (dialogueAnswer, bool) {
	raw = trim(raw)
	for _, prefix := range []string{"```json", "```"} {
		if body, ok := strings.CutPrefix(raw, prefix); ok {
			if body, ok = strings.CutSuffix(body, "```"); ok {
				raw = trim(body)
			}
			break
		}
	}
	var fields struct {
		Answer  string
		Sources []json.RawMessage
	}
	if !strict(raw, &fields) || trim(fields.Answer) == "" || fields.Sources == nil {
		return dialogueAnswer{}, false
	}
	result := dialogueAnswer{Answer: fields.Answer}
	for _, source := range fields.Sources {
		var id string
		if err := json.Unmarshal(source, &id); err != nil {
			id = string(source)
		}
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			return dialogueAnswer{}, false
		}
		if !slices.Contains(result.Sources, id) {
			result.Sources = append(result.Sources, id)
		}
	}
	return result, true
}

func (b *bot) topicMemory(k thread, goal string, history []Event) []memoryEntry {
	return slices.DeleteFunc(b.db.memoryEntries(k, goal, memoryContextSize), func(entry memoryEntry) bool {
		return !evidence(entry.Sources, history)
	})
}

func dialogueEvidence(ids []string, in Input) bool {
	if len(ids) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return false
		}
		seen[id] = true
		if slices.ContainsFunc(in.Messages, func(m Event) bool { return m.Id == id }) {
			continue
		}
		if !slices.ContainsFunc(in.Memory, func(entry memoryEntry) bool { return slices.Contains(entry.Sources, id) }) {
			return false
		}
	}
	return true
}

func (b *bot) answerRequests() bool {
	for len(b.requests) > 0 {
		r := b.requests[0]
		if !b.eligible(r.event) {
			b.cancelRequest(r.messageID)
			continue
		}

		goal := b.db.goal(r.event.Chat)
		history := b.dialogueHistory(r)
		var reply dialogueAnswer
		switch {
		case r.summary:
			reply = b.draftSummary(r, goal, history)
		case r.modeName() == modeAgreements:
			reply = b.draftAgreements(r, goal, history)
		default:
			reply = b.draftAnswer(r, goal, history)
		}
		kind := r.outboundKind()
		// Check for edits and control commands that arrived during the model request.
		ok := b.receive(0)
		pending := slices.ContainsFunc(b.requests, func(next dialogueRequest) bool {
			return next.messageID == r.messageID
		})
		b.cancelRequest(r.messageID)
		if !ok {
			return false
		}
		if !pending || !b.eligible(r.event) || b.db.goal(r.event.Chat).Id != goal.Id {
			continue
		}
		if !sameSources(reply.Sources, history, b.dialogueHistory(r)) {
			continue
		}
		text := limit(trim(reply.Answer), 2800)
		if len(reply.Sources) != 0 {
			sources := make([]string, 0, len(reply.Sources))
			for i, id := range reply.Sources {
				prefix := ""
				if r.summary {
					prefix = fmt.Sprintf("[%d] ", i+1)
				}
				if index := slices.IndexFunc(history, func(e Event) bool { return e.Id == id }); index >= 0 {
					e := history[index]
					if e.AuthorName != "" {
						prefix += e.AuthorName + " · "
					}
					sources = append(sources, prefix+r.sourceLabel(e))
				}
			}
			text += "\n\nИсточники\n" + strings.Join(sources, "\n")
		}
		b.sendRecorded(kind, r.event.Topic, r.messageID, text, reply.Sources, reply.Diagnostics...)
	}
	return true
}

func sameSources(ids []string, original, current []Event) bool {
	for _, id := range ids {
		before := slices.IndexFunc(original, func(e Event) bool { return e.Id == id })
		after := slices.IndexFunc(current, func(e Event) bool { return e.Id == id })
		if before < 0 || after < 0 || original[before].UpdateId != current[after].UpdateId {
			return false
		}
	}
	return true
}
