package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-facilitator/internal/core"

	"github.com/google/uuid"
)

const (
	DefaultURL   = "https://opencode.ai/inference/go/openai/v1"
	DefaultModel = "deepseek-v4.1-flash"
)

type Model func(core.Input) (string, bool)

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type CompletionResult struct {
	Text      string
	Failure   string
	Retryable bool
}

type Completion func(core.Input) CompletionResult

func Post(endpoint string, body any, headers map[string]string, seconds int, result any) int {
	status, _ := PostDetailed(endpoint, body, headers, seconds, result)
	return status
}

func PostDetailed(endpoint string, body any, headers map[string]string, seconds int, result any) (int, string) {
	req, err := http.NewRequest("POST", endpoint, strings.NewReader(core.JSONText(body)))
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
	defer core.CloseResource(res.Body)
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

func RealModel(prompt string) Model {
	return RealModelWithLimit(prompt, 2048)
}

func RealModelWithLimit(prompt string, maxTokens int) Model {
	complete := CompletionModelWithLimit(prompt, 120, maxTokens, nil)
	return func(in core.Input) (string, bool) {
		result := complete(in)
		return result.Text, result.Failure == ""
	}
}

func ObservedModel(prompt string, observe func(*Usage)) Model {
	complete := CompletionModel(prompt, 120, observe)
	return func(in core.Input) (string, bool) {
		result := complete(in)
		return result.Text, result.Failure == ""
	}
}

func CompletionModel(prompt string, timeoutSeconds int, observe func(*Usage)) Completion {
	return CompletionModelWithLimit(prompt, timeoutSeconds, 2048, observe)
}

func CompletionModelWithLimit(prompt string, timeoutSeconds, maxTokens int, observe func(*Usage)) Completion {
	base := core.Env("LLM_BASE_URL", DefaultURL)
	u, err := url.Parse(base)
	core.Require(err == nil && u.User == nil && u.Hostname() != "" &&
		u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery, "Проверьте LLM_BASE_URL")
	local := core.One(u.Hostname(), "127.0.0.1", "::1", "localhost")
	localAllowed := local && core.One(u.Scheme, "https", "http")
	externalAllowed := u.Scheme == "https" && core.Env("ALLOW_EXTERNAL_LLM", "") == "true"
	core.Require(localAllowed || externalAllowed, "Внешняя модель требует HTTPS и ALLOW_EXTERNAL_LLM=true")
	token := core.Trim(core.Env("LLM_API_KEY", ""))
	opencode := strings.EqualFold(u.Hostname(), "opencode.ai")
	core.Require(!opencode || token != "", "Для OpenCode Go задайте LLM_API_KEY")
	sessions := map[threadKey]string{}
	return func(in core.Input) CompletionResult {
		headers := map[string]string{}
		if token != "" {
			headers["Authorization"] = "Bearer " + token
		}
		if opencode && len(in.Messages) > 0 {
			k := threadKey{in.Messages[len(in.Messages)-1].Chat, in.Messages[len(in.Messages)-1].Topic}
			if sessions[k] == "" {
				sessions[k] = uuid.NewString()
			}
			headers["x-opencode-session"] = sessions[k]
		}
		name := core.Env("LLM_MODEL", DefaultModel)
		body := map[string]any{
			"model":           name,
			"temperature":     0,
			"max_tokens":      maxTokens,
			"response_format": map[string]string{"type": "json_object"},
			"messages": []map[string]string{
				{"role": "system", "content": prompt},
				{"role": "user", "content": core.JSONText(in)},
			},
		}
		if name == DefaultModel {
			body["reasoning_effort"] = "low"
		}
		var reply struct {
			Usage   *Usage
			Choices []struct {
				Finish  string `json:"finish_reason"`
				Message struct{ Content string }
			}
		}
		status, reason := PostDetailed(strings.TrimRight(base, "/")+"/chat/completions", body, headers, timeoutSeconds, &reply)
		if observe != nil {
			observe(reply.Usage)
		}
		switch {
		case status == 0:
			return CompletionResult{Failure: reason, Retryable: reason != "provider_request"}
		case status != 200:
			return CompletionResult{Failure: fmt.Sprintf("provider_http_%d", status), Retryable: status == 408 || status == 429 || status >= 500}
		case len(reply.Choices) == 0:
			return CompletionResult{Failure: "provider_no_choice", Retryable: true}
		case reply.Choices[0].Finish == "length":
			return CompletionResult{Failure: "provider_truncated", Retryable: true}
		case core.Trim(reply.Choices[0].Message.Content) == "":
			return CompletionResult{Failure: "provider_empty", Retryable: true}
		default:
			return CompletionResult{Text: reply.Choices[0].Message.Content}
		}
	}
}

type threadKey struct{ chat, topic int64 }
