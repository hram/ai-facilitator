package facilitator

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestDialogueRetriesMalformedResponseAndRecordsReason(t *testing.T) {
	h := setup(t)
	h.started = plus(h.clock, -60)
	history := h.msg(1, 21, "Первый вариант отложили.")
	q := dialogueUpdate(h, 2, "💬 @demo_bot Почему отказались?")
	calls := 0
	h.dialogue = func(in Input) modelCompletion {
		calls++
		if calls == 1 {
			return modelCompletion{text: `{"answer":"broken","sources":7}`}
		}
		if in.ResponseCorrection == "" {
			t.Fatal("missing response correction")
		}
		return modelCompletion{text: "```json\n{\"answer\":\"Решение отложили.\",\"sources\":[1,\"1\"]}\n```"}
	}
	h.queue = [][]update{{history, q}}
	if !h.step(0) || calls != 2 || len(h.sent) != 1 || !strings.Contains(h.sent[0], "Решение отложили.") {
		t.Fatalf("calls=%d, messages=%v", calls, h.sent)
	}
	out := h.db.outbound(h.chat, h.started, 1)
	if len(out) != 1 || !slices.Equal(out[0].Diagnostics, []string{"dialogue_schema"}) ||
		!slices.Equal(out[0].Sources, []string{"1"}) || out[0].Delivery != "SENT" {
		t.Fatal(out)
	}
}

func TestCompletionFailureDiagnostics(t *testing.T) {
	for _, test := range []struct {
		status       int
		body, reason string
		retry        bool
	}{
		{401, `{}`, "provider_http_401", false},
		{429, `{}`, "provider_http_429", true},
		{502, `{}`, "provider_http_502", true},
		{200, `{"choices":[{"finish_reason":"length"}]}`, "provider_truncated", true},
		{200, `{"choices":[{"message":{"content":""}}]}`, "provider_empty", true},
		{200, `{}`, "provider_no_choice", true},
		{200, `{bad JSON}`, "provider_envelope", true},
	} {
		t.Run(test.reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				if _, err := fmt.Fprint(w, test.body); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			t.Setenv("LLM_BASE_URL", server.URL)
			result := completionModel(dialoguePrompt, 1, nil)(Input{})
			if result.failure != test.reason || result.retryable != test.retry {
				t.Fatalf("completion: %+v", result)
			}
		})
	}
}
