package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"
)

type failure string

func require(ok bool, msg string) {
	if !ok {
		panic(failure(msg))
	}
}

func check(e error) {
	if e != nil {
		panic(failure(e.Error()))
	}
}

func env(k, d string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return d
}

func number(v string) int64 {
	n, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	require(e == nil, "Некорректное число")
	return n
}

func setting(k string, d, min, max int) int {
	n := number(env(k, fmt.Sprint(d)))
	require(n >= int64(min) && n <= int64(max), "Проверьте "+k)
	return int(n)
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func instant(s string) time.Time {
	t, e := time.Parse(time.RFC3339Nano, s)
	require(e == nil, "Некорректная дата")
	return t
}

func zone() *time.Location {
	z, e := time.LoadLocation(env("TEAM_ZONE", "Europe/Moscow"))
	check(e)
	return z
}

func jsonText(x any) string {
	b, e := json.Marshal(x)
	check(e)
	return string(b)
}

func decode[T any](s string) (v T) {
	check(json.Unmarshal([]byte(s), &v))
	return
}

func strict(s string, v any) bool {
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func read(path string) string {
	b, e := os.ReadFile(path)
	check(e)
	return string(b)
}

func lines(path string) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(read(path), "\r\n", "\n"), "\n"), "\n")
}

func trim(s string) string { return strings.TrimSpace(s) }

func stripJSONFence(raw string) string {
	raw = trim(raw)
	for _, prefix := range []string{"```json", "```"} {
		if body, ok := strings.CutPrefix(raw, prefix); ok {
			if body, ok = strings.CutSuffix(body, "```"); ok {
				return trim(body)
			}
		}
	}
	return raw
}

func limit(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

func last[T any](a []T, n int) []T { return a[max(0, len(a)-n):] }

func one(s string, choices ...string) bool {
	for _, c := range choices {
		if s == c {
			return true
		}
	}
	return false
}

func events(path string) (out []Event) {
	var prev time.Time
	for i, line := range lines(path) {
		msg := fmt.Sprintf("Некорректное событие или порядок времени, строка %d", i+1)
		var e Event
		require(strict(line, &e) && trim(e.Id) != "" && e.Chat != 0, msg)
		t, err := time.Parse(time.RFC3339Nano, e.At)
		require(err == nil && !t.Before(prev), msg)
		prev = t
		e.At = stamp(t)
		if e.Kind != "tick" {
			require(len(e.OpenQuestions)+len(e.ConfirmedDecisions) == 0, msg)
		}
		if e.Kind != "goal" {
			require(e.Criterion == "" && e.Deadline == "", msg)
		}
		if e.ReplyTo != "" {
			require(e.Kind == "message" && trim(e.ReplyTo) != "" && e.Id != e.ReplyTo, msg)
		}
		switch e.Kind {
		case "goal":
			due, err := time.Parse(time.RFC3339Nano, e.Deadline)
			require(err == nil && due.After(t) && e.Topic == 0 && trim(e.Text) != "" && trim(e.Criterion) != "", msg)
			e.Deadline = stamp(due)
		case "message":
			require(trim(e.Author) != "" && trim(e.Text) != "", msg)
		case "tick":
			require(e.Author == "" && e.Text == "", msg)
			for _, a := range [][]string{e.OpenQuestions, e.ConfirmedDecisions} {
				require(len(a) <= 10, msg)
				for _, v := range a {
					require(trim(v) != "" && len([]rune(v)) <= 500, msg)
				}
			}
		default:
			require(false, msg)
		}
		out = append(out, e)
	}
	return
}

func closeResource(c io.Closer) {
	if err := c.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка закрытия ресурса:", err)
	}
}

func main() {
	syscall.Umask(0o077)
	defer func() {
		if r := recover(); r != nil {
			if msg, ok := r.(failure); ok {
				fmt.Fprintln(os.Stderr, msg)
				os.Exit(1)
			}
			panic(r)
		}
	}()
	args := os.Args[1:]
	require(len(args) > 0, "facilitator replay | telegram | evaluate")
	switch args[0] {
	case "telegram":
		telegram(args[1:])
	case "evaluate":
		require(len(args) == 2 && one(args[1], "fixture", "real", "compare", "compare-real"), "evaluate fixture|real|compare|compare-real")
		if one(args[1], "compare", "compare-real") {
			compareContexts(args[1] == "compare-real")
		} else {
			evaluate(args[1] == "real", "reports")
		}
	case "replay":
		require(len(args) >= 2 && len(args)%2 == 0, "replay файл.jsonl [--db файл] [--analyst real|файл] [--arbiter real|файл]")
		opts := map[string]string{}
		for i := 2; i < len(args); i += 2 {
			k := args[i]
			require(one(k, "--db", "--analyst", "--arbiter") && opts[k] == "" && args[i+1] != "", "Проверьте параметры replay")
			opts[k] = args[i+1]
		}
		require(opts["--arbiter"] == "" || opts["--analyst"] != "", "Для --arbiter нужен --analyst")
		es := events(args[1])
		m := models{modelFor(opts["--analyst"], false), modelFor(opts["--arbiter"], true)}
		j := open(opts["--db"])
		defer closeResource(j)
		replay(j, es, m, policyEnv(), zone(), os.Stdout)
	default:
		require(false, "Неизвестная команда")
	}
}
