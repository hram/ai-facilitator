package eval

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"ai-facilitator/internal/core"
	"ai-facilitator/internal/facilitator"
	"ai-facilitator/internal/llm"
	"ai-facilitator/prompts"
)

type comparisonMetrics struct {
	Requests       int   `json:"requests"`
	InputBytes     int   `json:"inputBytes"`
	UsageResponses int   `json:"usageResponses"`
	InputTokens    int   `json:"inputTokens"`
	OutputTokens   int   `json:"outputTokens"`
	Milliseconds   int64 `json:"milliseconds"`
}

func CompareContexts(real bool) {
	mode := "fixture"
	if real {
		mode = core.Env("LLM_MODEL", llm.DefaultModel)
	}
	core.Check(os.MkdirAll("reports", 0o700))
	f, err := os.CreateTemp("reports", "context-comparison-*.jsonl")
	core.Check(err)
	defer core.CloseResource(f)
	answers := core.Lines("fixtures/evaluation.jsonl")
	labels := core.Decode[[]core.Label](core.Read("evaluation/labels.json"))
	// Use a case that warrants a question and one where the team has already decided.
	for _, index := range []int{0, 5} {
		label := labels[index]
		es := core.Events("evaluation/dialogues/" + label.Id + ".jsonl")
		g, tick := es[0], es[len(es)-1]
		history := contextComparisonHistory(es[1:len(es)-1], g)
		wantSource := history[len(history)-1].Id
		for _, compact := range []bool{false, true} {
			metrics := comparisonMetrics{}
			observe := func(u *llm.Usage) {
				if u != nil && u.PromptTokens > 0 {
					metrics.UsageResponses++
					metrics.InputTokens += u.PromptTokens
					metrics.OutputTokens += u.CompletionTokens
				}
			}
			m := facilitator.NewModels(
				func(core.Input) (string, bool) { return answers[index], true },
				func(in core.Input) (string, bool) {
					return core.JSONText(core.Review{Verdict: "SPEAK", Reason: "FIXTURE", Sources: in.Candidate.Facts, Obstacle: "example"}), true
				},
			)
			if real {
				m = facilitator.NewModels(
					llm.ObservedModel(prompts.Read("analyst-v1.txt"), observe),
					llm.ObservedModel(prompts.Read("arbiter-v1.txt")+"\n"+prompts.Read("rules-v1.txt"), observe),
				)
			}
			var received []core.Event
			track := func(fn llm.Model) llm.Model {
				return func(in core.Input) (string, bool) {
					metrics.Requests++
					metrics.InputBytes += len(core.JSONText(in))
					return fn(in)
				}
			}
			analyst := m.Analyst
			m.Analyst = track(func(in core.Input) (string, bool) { received = in.Messages; return analyst(in) })
			m.Arbiter = track(m.Arbiter)
			var prepare func(core.Input, []core.Event) core.Input
			window := "baseline"
			if compact {
				window = "compact"
				prepare = func(in core.Input, h []core.Event) core.Input {
					in.Memory = []core.MemoryEntry{{
						At: history[0].At, Confirmation: "model_inferred",
						Kind: "fact", Text: history[0].Text, Sources: []string{history[0].Id},
					}}
					return in.CompactHistory(h)
				}
			}
			now := time.Now()
			d, _ := m.AssessContext(g, history, tick, nil, prepare)
			metrics.Milliseconds = time.Since(now).Milliseconds()
			want := "SILENT"
			if label.From != "" {
				want = "SPEAK"
			}
			var missing, uncited []string
			for _, id := range []string{"EVIDENCE", wantSource} {
				if !slices.ContainsFunc(received, func(e core.Event) bool { return e.Id == id }) {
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
			line := core.JSONText(record)
			_, err = fmt.Fprintln(f, line)
			core.Check(err)
			fmt.Println(line)
		}
	}
	fmt.Println("Отчёт", f.Name())
}

func contextComparisonHistory(messages []core.Event, g core.Event) []core.Event {
	initial := messages[0]
	initial.At = g.At
	initial.Id = "EVIDENCE"
	initial.Text = "На сравнении проверяем качество при прежнем ревью; контрольный замер пока не проведён."
	out := []core.Event{initial}
	for i := 1; i <= 180; i++ {
		e := initial
		e.Id = fmt.Sprint("OLDER_", i)
		e.Text = strings.Repeat("Отметка по внутренней рассылке: промежуточный текст готов. ", 3)
		out = append(out, e)
	}
	return append(out, messages...)
}
