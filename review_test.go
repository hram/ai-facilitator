package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func testDB(t *testing.T) journal {
	t.Helper()
	j := open("")
	t.Cleanup(func() { closeResource(j) })
	return j
}

func mustFail(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if _, ok := recover().(failure); !ok {
			t.Fatal("expected validation failure")
		}
	}()
	fn()
}

func contains(t *testing.T, s string, values ...string) {
	t.Helper()
	for _, v := range values {
		if !strings.Contains(s, v) {
			t.Fatalf("missing %q in %s", v, s)
		}
	}
}

func TestReplay(t *testing.T) {
	for _, v := range []struct {
		name, analyst, arbiter string
		latency                int
		want                   []string
	}{
		{"deadlock", "deadlock", "speak", 0, []string{"SPEAK", "SILENT OBSERVE"}},
		{"deadlock", "deadlock", "speak", 70, []string{"SILENT STALE", "SILENT OBSERVE"}},
		{"wait", "wait-analysis", "wait-review", 0, []string{"WAIT GIVE_TIME", "10:06:00", "SILENT DUPLICATE"}},
		{"self", "self", "speak", 0, []string{"10:05:45", "SILENT OBSERVE"}},
	} {
		t.Run(v.name, func(t *testing.T) {
			j := testDB(t)
			es := events("examples/" + v.name + ".jsonl")
			p := defaults()
			p.Latency = v.latency
			var output strings.Builder
			replay(j, es, models{
				modelFor("fixtures/"+v.analyst+".jsonl", false),
				modelFor("fixtures/"+v.arbiter+".jsonl", true),
			}, p, zone(), &output)
			contains(t, output.String(), v.want...)
			before := len(j.decisions(es[0].Chat))
			output.Reset()
			replay(j, es, models{}, p, zone(), &output)
			contains(t, output.String(), "Новых событий: 0")
			if len(j.decisions(es[0].Chat)) != before {
				t.Fatal("decision replayed")
			}
			conflict := es[0]
			conflict.Text = "changed"
			mustFail(t, func() { j.append(conflict) })
		})
	}
}

func TestIsolation(t *testing.T) {
	j := testDB(t)
	es := events("examples/deadlock.jsonl")
	e := es[1]
	j.append(es[0])
	j.append(e)
	other := e
	other.Chat++
	j.append(other)
	if len(j.history(e.Chat, e.Topic+1)) != 0 || j.goal(other.Chat).Id != "" || len(j.history(e.Chat, e.Topic)) != 1 {
		t.Fatal("cross-chat history")
	}
}

func constant(s string) model { return func(Input) (string, bool) { return s, true } }

func TestFailClosed(t *testing.T) {
	es := events("examples/telegram-replay.jsonl")
	a := trim(read("fixtures/telegram-analysis.jsonl"))
	r := trim(read("fixtures/telegram-review.jsonl"))
	for _, v := range []struct{ a, r, reason string }{
		{"", r, "ANALYST_EMPTY"},
		{"{", r, "ANALYST_ERROR"},
		{strings.Replace(a, "RELATED", "UNCERTAIN", 1), r, "OBSERVE"},
		{strings.Replace(a, "RELATED", "UNRELATED", 1), r, "OBSERVE"},
		{strings.Replace(a, "?", "??", 1), r, "ANALYST_ERROR"},
		{strings.Replace(a, "3", "999", 1), r, "ANALYST_ERROR"},
		{a, "", "ARBITER_EMPTY"},
		{a, "{", "ARBITER_ERROR"},
		{a, strings.Replace(r, "6", "8", 1), "ARBITER_ERROR"},
		{a, strings.Replace(r, "SPEAK", "SILENT", 1), "NO_EXAMPLE"},
	} {
		t.Run(v.reason, func(t *testing.T) {
			d, _ := (models{constant(v.a), constant(v.r)}).assess(es[0], es[1:7], es[7], nil)
			if d.Review.Reason != v.reason || d.Question != "" || d.Review.Verdict != "SILENT" {
				t.Fatal(d)
			}
		})
	}
	m := models{func(Input) (string, bool) { t.Fatal("unexpected call"); return "", false }, nil}
	m.assess(Event{}, es[1:7], es[7], nil)
	m.assess(es[0], nil, es[7], nil)
	es[6].Text = strings.Repeat("x", maxAnalystChars)
	m.assess(es[0], es[1:7], es[7], nil)
}

func TestHistoryWindow(t *testing.T) {
	es := events("examples/telegram-replay.jsonl")
	h := make([]Event, 1001)
	for i := range h {
		h[i] = es[1]
		h[i].Id = strconv.Itoa(i)
	}
	checkWindow := func(in Input) {
		if len(in.Messages) != 1000 || in.Messages[0].Id != "1" || in.Messages[999].Id != "1000" {
			t.Fatalf("unexpected window of %d messages", len(in.Messages))
		}
	}
	m := models{
		analyst: func(in Input) (string, bool) {
			checkWindow(in)
			return trim(read("fixtures/telegram-analysis.jsonl")), true
		},
		arbiter: func(in Input) (string, bool) {
			checkWindow(in)
			return trim(read("fixtures/telegram-review.jsonl")), true
		},
	}
	d, _ := m.assess(es[0], h, es[7], nil)
	if d.Review.Verdict != "SPEAK" {
		t.Fatal(d)
	}
	m.analyst = constant(strings.Replace(trim(read("fixtures/telegram-analysis.jsonl")), `"3"`, `"0"`, 1))
	d, _ = m.assess(es[0], h, es[7], nil)
	if d.Review.Reason != "ANALYST_ERROR" {
		t.Fatal("accepted excluded evidence")
	}
}

func TestHistoryBudget(t *testing.T) {
	h := []Event{{Id: "old", Text: "привет"}, {Id: "latest", Text: "текст <&>"}}
	in := Input{Goal: "цель", Messages: h}
	h[0].Text += strings.Repeat("я", maxAnalystChars-utf8.RuneCountInString(jsonText(in)))
	if len(in.recentHistory(h)) != 2 {
		t.Fatal("exact fit rejected")
	}
	h[0].Text += "!"
	got := in.recentHistory(h)
	if len(got) != 1 || got[0].Id != "latest" {
		t.Fatal("latest message lost")
	}
}

func TestLimits(t *testing.T) {
	es := events("examples/telegram-replay.jsonl")
	now := instant(es[7].At)
	for _, v := range []struct {
		age, count   int
		change, want string
	}{
		{1799, 1, "", "INTERVAL"},
		{3600, 3, "", "DAILY_LIMIT"},
		{3600, 1, "", "DUPLICATE"},
		{3600, 1, "6", "ASK"},
		{86400, 1, "", "DUPLICATE"},
	} {
		d := Decision{Goal: "G", At: stamp(now), Review: Review{Verdict: "SPEAK", Reason: "ASK", Obstacle: "a", Change: v.change}}
		old := d
		old.At = stamp(plus(now, -v.age))
		old.Review.Change = ""
		var past []Decision
		for range v.count {
			past = append(past, old)
		}
		defaults().restrict(&d, es[1:7], past, time.UTC)
		if d.Review.Reason != v.want {
			t.Fatal(d)
		}
	}
	d := Decision{At: stamp(now), Review: Review{Verdict: "WAIT"}}
	defaults().finish(&d, 1, nil, nil, time.UTC)
	if d.Review.Reason != "WAIT_LIMIT" {
		t.Fatal(d)
	}
}

func TestModelEndpoint(t *testing.T) {
	t.Setenv("ALLOW_EXTERNAL_LLM", "")
	t.Setenv("LLM_API_KEY", "")
	for _, u := range []string{"http://example.org", "https://example.org", "http://user@localhost", "http://localhost?x"} {
		t.Setenv("LLM_BASE_URL", u)
		mustFail(t, func() { modelFor("real", false) })
	}
	t.Setenv("ALLOW_EXTERNAL_LLM", "true")
	t.Setenv("LLM_BASE_URL", defaultURL)
	mustFail(t, func() { modelFor("real", false) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if r.URL.Path != "/chat/completions" || json.NewDecoder(r.Body).Decode(&payload) != nil ||
			payload["temperature"] != float64(0) {
			t.Error("bad request")
		}
		if _, err := io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	t.Setenv("LLM_BASE_URL", server.URL)
	if v, ok := modelFor("real", false)(Input{}); !ok || v != "ok" {
		t.Fatal(v)
	}
}

func TestPilot(t *testing.T) {
	t.Setenv("TEAM_ZONE", "Europe/Moscow")
	t.Setenv("PAUSE_SECONDS", "60")
	s := read(evaluate(false, filepath.Join(t.TempDir(), "reports")))
	contains(t, s, "Всего 12 | REVIEW=4 | QUIET=8", "NO_GOAL", "SILENT PAUSE")
	demo("demo-mvp", false)
	demo("demo-mvp", true)
}
