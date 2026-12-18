package main

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
)

//go:embed prompts/facilitator-v1.txt
var facilitatorPrompt string

//go:embed skills/*.md
var skillFiles embed.FS

const (
	modeFacilitate = "facilitate"
	modeAnalyze    = "analyze"
	modeCoach      = "coach"
	modeRetro      = "retro"
	modeAgreements = "agreements"
)

func facilitationMethodCatalog() string {
	entries, err := fs.Glob(skillFiles, "skills/*.md")
	check(err)
	sort.Strings(entries)
	var b strings.Builder
	b.WriteString("# Методики фасилитации\n\n")
	b.WriteString("Выбери одну основную методику под текущую ситуацию. Не перечисляй весь каталог в ответе.\n")
	for _, name := range entries {
		raw, err := skillFiles.ReadFile(name)
		check(err)
		b.WriteString("\n")
		b.Write(raw)
		b.WriteString("\n")
	}
	return b.String()
}

var (
	facilitatorOnce sync.Once
	facilitatorText string
)

func facilitatorSystemPrompt() string {
	facilitatorOnce.Do(func() {
		facilitatorText = facilitatorPrompt + "\n" + facilitationMethodCatalog()
	})
	return facilitatorText
}

func facilitationArgs(text, username string) (mode, args string, ok bool) {
	text = trim(text)
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", "", false
	}
	head := fields[0]
	cmd, addressed, explicit := strings.Cut(head, "@")
	if explicit && !strings.EqualFold(addressed, username) {
		return "", "", false
	}
	switch strings.ToLower(cmd) {
	case "/facilitate":
		mode = modeFacilitate
	case "/analyze":
		mode = modeAnalyze
	case "/coach":
		mode = modeCoach
	case "/retro":
		mode = modeRetro
	case "/agreements":
		mode = modeAgreements
	default:
		return "", "", false
	}
	return mode, trim(text[len(head):]), true
}

func (r dialogueRequest) modeName() string {
	if r.mode == "" {
		return modeFacilitate
	}
	return r.mode
}

func (r dialogueRequest) outboundKind() string {
	if r.summary {
		return "summary"
	}
	switch r.modeName() {
	case modeFacilitate:
		return "dialogue"
	case modeAnalyze, modeCoach, modeRetro, modeAgreements:
		return r.modeName()
	default:
		return "dialogue"
	}
}

func defaultFacilitationRequest(mode string) string {
	switch mode {
	case modeAnalyze:
		return "Какие проблемы и противоречия есть в обсуждении и почему?"
	case modeCoach:
		return "Как команде развивать совместную работу?"
	case modeRetro:
		return "Проведи ретроспективу командной работы за доступный период."
	default:
		return "Помоги команде продвинуться в текущем обсуждении."
	}
}

func (b *bot) draftAgreements(r dialogueRequest, goal Event, history []Event) dialogueAnswer {
	if goal.Id == "" {
		return dialogueAnswer{Answer: "Цель ещё не задана, поэтому договорённости не к чему привязать."}
	}
	group := r.groupScope()
	names := map[string]string{}
	available := map[string]bool{}
	for _, e := range history {
		available[e.Id] = true
		if e.Author != "" && e.AuthorName != "" {
			names[e.Author] = e.AuthorName
		}
	}
	labels := map[string]string{
		"OPEN": "открыта", "DONE": "есть результат", "BLOCKED": "заблокирована", "CANCELLED": "отменена", "REJECTED": "отклонена",
	}
	var lines []string
	var sources []string
	drafts := 0
	for _, s := range b.db.steps(r.event.Chat) {
		if s.Goal != goal.Id || !group && s.Topic != r.event.Topic {
			continue
		}
		if s.Confirmation == "" {
			if one(s.State, "DRAFT", "") {
				drafts++
			}
			continue
		}
		line := fmt.Sprintf("• %s · %s · %s", s.Id, labels[s.State], limit(s.Text, 300))
		if name := names[s.Owner]; name != "" {
			line += " · " + name
		}
		if s.Result != "" {
			line += " · результат: " + limit(s.Result, 200)
		}
		if s.Blocker != "" {
			line += " · препятствие: " + limit(s.Blocker, 200)
		}
		lines = append(lines, line)
		for _, id := range []string{s.Confirmation, s.ResultSource} {
			if id != "" && available[id] && !containsString(sources, id) && len(sources) < 5 {
				sources = append(sources, id)
			}
		}
	}
	if len(lines) == 0 {
		text := "Подтверждённых договорённостей по текущей цели пока нет."
		if drafts > 0 {
			text += fmt.Sprintf(" Черновиков без подтверждения: %d.", drafts)
		}
		return dialogueAnswer{Answer: text}
	}
	header := "Договорённости · " + limit(goal.Text, 200)
	if drafts > 0 {
		header += fmt.Sprintf(" · черновиков без подтверждения: %d", drafts)
	}
	return dialogueAnswer{Answer: header + "\n" + strings.Join(lines, "\n"), Sources: sources}
}

func containsString(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
