package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

//go:embed prompts/analyst-v1.txt
var analystPrompt string

//go:embed prompts/arbiter-v1.txt
var arbiterPrompt string

//go:embed prompts/rules-v1.txt
var rulesPrompt string

const (
	defaultURL   = "https://opencode.ai/inference/go/openai/v1"
	defaultModel = "deepseek-v4.1-flash"
)

type (
	model  func(Input) (string, bool)
	models struct{ analyst, arbiter model }
)

func post(endpoint string, body any, headers map[string]string, seconds int, result any) int {
	status, _ := postDetailed(endpoint, body, headers, seconds, result)
	return status
}

func postDetailed(endpoint string, body any, headers map[string]string, seconds int, result any) (int, string) {
	req, err := http.NewRequest("POST", endpoint, strings.NewReader(jsonText(body)))
	if err != nil {
		return 0, "provider_request"
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := http.Client{
		Timeout:       time.Duration(seconds) * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, "provider_transport"
	}
	defer closeResource(res.Body)
	if res.StatusCode != 200 {
		return res.StatusCode, ""
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return 0, "provider_transport"
	}
	if json.Unmarshal(b, result) != nil {
		return 0, "provider_envelope"
	}
	return 200, ""
}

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

type modelUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func realModel(prompt string) model {
	return realModelWithLimit(prompt, 2048)
}

func realModelWithLimit(prompt string, maxTokens int) model {
	complete := completionModelWithLimit(prompt, 120, maxTokens, nil)
	return func(in Input) (string, bool) {
		result := complete(in)
		return result.text, result.failure == ""
	}
}

func observedModel(prompt string, observe func(*modelUsage)) model {
	complete := completionModel(prompt, 120, observe)
	return func(in Input) (string, bool) {
		result := complete(in)
		return result.text, result.failure == ""
	}
}

type modelCompletion struct {
	text      string
	failure   string
	retryable bool
}

type completion func(Input) modelCompletion

func completionModel(prompt string, timeoutSeconds int, observe func(*modelUsage)) completion {
	return completionModelWithLimit(prompt, timeoutSeconds, 2048, observe)
}

func completionModelWithLimit(prompt string, timeoutSeconds, maxTokens int, observe func(*modelUsage)) completion {
	base := env("LLM_BASE_URL", defaultURL)
	u, err := url.Parse(base)
	require(err == nil && u.User == nil && u.Hostname() != "" &&
		u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery, "Проверьте LLM_BASE_URL")
	local := one(u.Hostname(), "127.0.0.1", "::1", "localhost")
	localAllowed := local && one(u.Scheme, "https", "http")
	externalAllowed := u.Scheme == "https" && env("ALLOW_EXTERNAL_LLM", "") == "true"
	require(localAllowed || externalAllowed, "Внешняя модель требует HTTPS и ALLOW_EXTERNAL_LLM=true")
	token := trim(env("LLM_API_KEY", ""))
	opencode := strings.EqualFold(u.Hostname(), "opencode.ai")
	require(!opencode || token != "", "Для OpenCode Go задайте LLM_API_KEY")
	sessions := map[thread]string{}
	return func(in Input) modelCompletion {
		headers := map[string]string{}
		if token != "" {
			headers["Authorization"] = "Bearer " + token
		}
		if opencode && len(in.Messages) > 0 {
			k := in.Messages[len(in.Messages)-1].key()
			if sessions[k] == "" {
				sessions[k] = uuid.NewString()
			}
			headers["x-opencode-session"] = sessions[k]
		}
		name := env("LLM_MODEL", defaultModel)
		body := map[string]any{
			"model":           name,
			"temperature":     0,
			"max_tokens":      maxTokens,
			"response_format": map[string]string{"type": "json_object"},
			"messages": []map[string]string{
				{"role": "system", "content": prompt},
				{"role": "user", "content": jsonText(in)},
			},
		}
		if name == defaultModel {
			body["reasoning_effort"] = "low"
		}
		var reply struct {
			Usage   *modelUsage
			Choices []struct {
				Finish  string `json:"finish_reason"`
				Message struct{ Content string }
			}
		}
		status, reason := postDetailed(strings.TrimRight(base, "/")+"/chat/completions", body, headers, timeoutSeconds, &reply)
		if observe != nil {
			observe(reply.Usage)
		}
		switch {
		case status == 0:
			return modelCompletion{failure: reason, retryable: reason != "provider_request"}
		case status != 200:
			return modelCompletion{failure: fmt.Sprintf("provider_http_%d", status), retryable: status == 408 || status == 429 || status >= 500}
		case len(reply.Choices) == 0:
			return modelCompletion{failure: "provider_no_choice", retryable: true}
		case reply.Choices[0].Finish == "length":
			return modelCompletion{failure: "provider_truncated", retryable: true}
		case trim(reply.Choices[0].Message.Content) == "":
			return modelCompletion{failure: "provider_empty", retryable: true}
		default:
			return modelCompletion{text: reply.Choices[0].Message.Content}
		}
	}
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

const (
	maxHistoryMessages = 1000
	maxAnalystChars    = 400_000
)

// Keep a contiguous suffix. The empty array already accounts for both brackets.
// Measure serialized events so escaped characters consume their actual JSON space.
func (in Input) recentHistory(history []Event) []Event {
	history = last(history, maxHistoryMessages)
	in.Messages = []Event{}
	remaining := maxAnalystChars - utf8.RuneCountInString(jsonText(in))
	start := len(history)
	for start > 0 {
		size := utf8.RuneCountInString(jsonText(history[start-1]))
		if start < len(history) {
			size++ // comma between events
		}
		if size > remaining {
			break
		}
		remaining -= size
		start--
	}
	return history[start:]
}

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
		in.Messages = in.recentHistory(h)
	} else {
		in = prepare(in, h)
	}
	h = in.Messages
	if len(h) == 0 {
		return d, "Наблюдение: превышен размер контекста"
	}
	raw, ok := m.analyst(in)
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
	if m.arbiter == nil {
		return d, report + "Проект вопроса: " + q
	}
	in.Candidate = &a
	in.PreviousObstacles = previous
	raw, ok = m.arbiter(in)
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
