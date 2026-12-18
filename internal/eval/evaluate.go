package eval

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"ai-facilitator/internal/core"
	"ai-facilitator/internal/facilitator"
	"ai-facilitator/internal/journal"
	"ai-facilitator/internal/llm"
)

func score(l core.Label, ds []core.Decision, early bool) string {
	var spoken []core.Decision
	failed := false
	for _, d := range ds {
		switch d.Review.Reason {
		case "ANALYST_EMPTY", "ARBITER_EMPTY":
			return "EMPTY"
		case "ANALYST_ERROR", "ARBITER_ERROR":
			failed = true
		}
		if d.Review.Verdict == "SPEAK" {
			spoken = append(spoken, d)
		}
	}
	switch {
	case failed:
		return "ERROR"
	case len(ds) == 0 && !early:
		return "MISSING"
	case l.From == "" && len(spoken) == 0:
		return "QUIET"
	case l.From == "" || len(spoken) > 1:
		return "EXTRA"
	case len(spoken) == 0:
		return "MISS"
	case core.Instant(spoken[0].At).Before(core.Instant(l.From)) || core.Instant(spoken[0].At).After(core.Instant(l.To)):
		return "TIME"
	default:
		return "REVIEW"
	}
}

func Evaluate(real bool, dir string) string {
	labels := core.Decode[[]core.Label](core.Read("evaluation/labels.json"))
	mode, name := "fixture", "fixture"
	var answers []string
	if real {
		mode = "real"
		name = core.Env("LLM_MODEL", llm.DefaultModel)
	} else {
		answers = core.Lines("fixtures/evaluation.jsonl")
		core.Require(len(answers) == len(labels), "Проверьте fixtures/evaluation.jsonl")
	}
	p, z := facilitator.PolicyEnv(), core.Zone()
	core.Check(os.MkdirAll(dir, 0o700))
	f, err := os.CreateTemp(dir, "evaluation-"+mode+"-*.txt")
	core.Check(err)
	defer core.CloseResource(f)
	line := func(format string, args ...any) {
		_, err := fmt.Fprintf(io.MultiWriter(os.Stdout, f), format+"\n", args...)
		core.Check(err)
	}
	line("Синтетические диалоги | %s | %s | analyst-v1 arbiter-v1 rules-v1", core.Stamp(time.Now()), name)
	extra := ""
	if name == llm.DefaultModel {
		extra = " reasoning_effort=low"
	}
	line("UTC | зона команды %s | %+v | temperature=0 max_tokens=2048%s", z, p, extra)
	counts := map[string]int{}
	for i, l := range labels {
		es := core.Events("evaluation/dialogues/" + l.Id + ".jsonl")
		end := es[len(es)-1].At
		early := false
		for _, e := range es {
			if e.Kind == "message" {
				early = core.Plus(core.Instant(e.At), p.Pause).After(core.Instant(end))
			}
		}
		m := facilitator.NewModels(
			func(core.Input) (string, bool) { return answers[i], true },
			func(in core.Input) (string, bool) {
				return core.JSONText(core.Review{Verdict: "SPEAK", Reason: "FIXTURE", Sources: in.Candidate.Facts, Obstacle: "example"}), true
			},
		)
		if real {
			m = facilitator.NewModels(facilitator.ModelFor("real", false), facilitator.ModelFor("real", true))
		}
		j := journal.Open("")
		facilitator.Replay(j, es, m, p, z, io.Discard)
		ds := j.Decisions(es[0].Chat)
		core.Check(j.Close())
		status := score(l, ds, early)
		counts[status]++
		expected := "SILENT до " + end
		if l.From != "" {
			expected = "SPEAK " + l.From + " .. " + l.To
		}
		line("\n%s %s | ожидание %s | %s", l.Id, l.Title, expected, status)
		line("Смысл: %s. Недопустимо: %s.", l.Meaning, l.Forbidden)
		if len(ds) == 0 {
			reason := "нет решения"
			if early {
				reason = "SILENT PAUSE"
			}
			line("%s | %s", end, reason)
		}
		for _, d := range ds {
			line("%s | %s %s %v | %s", d.At, d.Review.Verdict, d.Review.Reason, d.Review.Sources, d.Question)
		}
	}
	summary := fmt.Sprint("Всего ", len(labels))
	for _, k := range strings.Fields("REVIEW QUIET MISS EXTRA TIME MISSING EMPTY ERROR") {
		summary += fmt.Sprintf(" | %s=%d", k, counts[k])
	}
	line("\n%s", summary)
	line("REVIEW требует ручной проверки смысла. Сбои не засчитываются как молчание.")
	fmt.Println("Отчёт:", f.Name())
	return f.Name()
}
