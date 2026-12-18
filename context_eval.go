package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

type comparisonMetrics struct {
	Requests       int   `json:"requests"`
	InputBytes     int   `json:"inputBytes"`
	UsageResponses int   `json:"usageResponses"`
	InputTokens    int   `json:"inputTokens"`
	OutputTokens   int   `json:"outputTokens"`
	Milliseconds   int64 `json:"milliseconds"`
}

func compareContexts(real bool) {
	mode := "fixture"
	if real {
		mode = env("LLM_MODEL", defaultModel)
	}
	check(os.MkdirAll("reports", 0o700))
	f, err := os.CreateTemp("reports", "context-comparison-*.jsonl")
	check(err)
	defer closeResource(f)
	answers := lines("fixtures/evaluation.jsonl")
	labels := decode[[]Label](read("evaluation/labels.json"))
	// Use a case that warrants a question and one where the team has already decided.
	for _, index := range []int{0, 5} {
		label := labels[index]
		es := events("evaluation/dialogues/" + label.Id + ".jsonl")
		g, tick := es[0], es[len(es)-1]
		history := contextComparisonHistory(es[1:len(es)-1], g)
		wantSource := history[len(history)-1].Id
		for _, compact := range []bool{false, true} {
			metrics := comparisonMetrics{}
			observe := func(u *modelUsage) {
				if u != nil && u.PromptTokens > 0 {
					metrics.UsageResponses++
					metrics.InputTokens += u.PromptTokens
					metrics.OutputTokens += u.CompletionTokens
				}
			}
			m := models{
				func(Input) (string, bool) { return answers[index], true },
				func(in Input) (string, bool) {
					return jsonText(Review{Verdict: "SPEAK", Reason: "FIXTURE", Sources: in.Candidate.Facts, Obstacle: "example"}), true
				},
			}
			if real {
				m = models{observedModel(analystPrompt, observe), observedModel(arbiterPrompt+"\n"+rulesPrompt, observe)}
			}
			var received []Event
			track := func(fn model) model {
				return func(in Input) (string, bool) {
					metrics.Requests++
					metrics.InputBytes += len(jsonText(in))
					return fn(in)
				}
			}
			analyst := m.analyst
			m.analyst = track(func(in Input) (string, bool) { received = in.Messages; return analyst(in) })
			m.arbiter = track(m.arbiter)
			var prepare func(Input, []Event) Input
			window := "baseline"
			if compact {
				window = "compact"
				prepare = func(in Input, h []Event) Input {
					in.Memory = []memoryEntry{{At: history[0].At, Confirmation: "model_inferred", memoryNote: memoryNote{
						Kind: "fact", Text: history[0].Text, Sources: []string{history[0].Id},
					}}}
					return in.compactHistory(h)
				}
			}
			now := time.Now()
			d, _ := m.assessContext(g, history, tick, nil, prepare)
			metrics.Milliseconds = time.Since(now).Milliseconds()
			want := "SILENT"
			if label.From != "" {
				want = "SPEAK"
			}
			var missing, uncited []string
			for _, id := range []string{"EVIDENCE", wantSource} {
				if !slices.ContainsFunc(received, func(e Event) bool { return e.Id == id }) {
					missing = append(missing, id)
				}
				if !slices.Contains(d.Review.Sources, id) {
					uncited = append(uncited, id)
				}
			}
			record := map[string]any{
				"scenario": label.Title, "model": mode, "window": window, "messages": len(received), "metrics": metrics,
				"want": want, "verdict": d.Review.Verdict, "reason": d.Review.Reason, "question": d.Question,
				"missingFacts": missing, "uncitedFacts": uncited, "sources": d.Review.Sources, "extraIntervention": want == "SILENT" && d.Review.Verdict == "SPEAK",
				"missedIntervention": want == "SPEAK" && d.Review.Verdict != "SPEAK",
			}
			line := jsonText(record)
			_, err = fmt.Fprintln(f, line)
			check(err)
			fmt.Println(line)
		}
	}
	fmt.Println("Отчёт", f.Name())
}

func contextComparisonHistory(messages []Event, g Event) []Event {
	initial := messages[0]
	initial.At = g.At
	initial.Id = "EVIDENCE"
	initial.Text = "На сравнении проверяем качество при прежнем ревью; контрольный замер пока не проведён."
	out := []Event{initial}
	for i := 1; i <= 180; i++ {
		e := initial
		e.Id = fmt.Sprint("OLDER_", i)
		e.Text = strings.Repeat("Отметка по внутренней рассылке: промежуточный текст готов. ", 3)
		out = append(out, e)
	}
	return append(out, messages...)
}
