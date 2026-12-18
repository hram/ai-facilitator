package facilitator

import (
	"strings"
	"sync"

	"ai-facilitator/skills"
)

const (
	modeFacilitate = "facilitate"
	modeAnalyze    = "analyze"
	modeCoach      = "coach"
	modeRetro      = "retro"
)

func facilitationMethodCatalog() string { return skills.Catalog() }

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
	case modeAnalyze, modeCoach, modeRetro:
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
