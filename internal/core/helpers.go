package core

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type Failure string

func Require(ok bool, msg string) {
	if !ok {
		panic(Failure(msg))
	}
}

func Check(e error) {
	if e != nil {
		panic(Failure(e.Error()))
	}
}

func Fail(msg string) { panic(Failure(msg)) }

func Env(k, d string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return d
}

func Number(v string) int64 {
	n, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	Require(e == nil, "Некорректное число")
	return n
}

func Setting(k string, d, min, max int) int {
	n := Number(Env(k, fmt.Sprint(d)))
	Require(n >= int64(min) && n <= int64(max), "Проверьте "+k)
	return int(n)
}

func Stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func Instant(s string) time.Time {
	t, e := time.Parse(time.RFC3339Nano, s)
	Require(e == nil, "Некорректная дата")
	return t
}

func Zone() *time.Location {
	z, e := time.LoadLocation(Env("TEAM_ZONE", "Europe/Moscow"))
	Check(e)
	return z
}

func JSONText(x any) string {
	b, e := json.Marshal(x)
	Check(e)
	return string(b)
}

func Decode[T any](s string) (v T) {
	Check(json.Unmarshal([]byte(s), &v))
	return
}

func Strict(s string, v any) bool {
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func Read(path string) string {
	b, e := os.ReadFile(path)
	Check(e)
	return string(b)
}

func Lines(path string) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(Read(path), "\r\n", "\n"), "\n"), "\n")
}

func Trim(s string) string { return strings.TrimSpace(s) }

func StripJSONFence(raw string) string {
	raw = Trim(raw)
	for _, prefix := range []string{"```json", "```"} {
		if body, ok := strings.CutPrefix(raw, prefix); ok {
			if body, ok = strings.CutSuffix(body, "```"); ok {
				return Trim(body)
			}
		}
	}
	return raw
}

func Limit(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

func Last[T any](a []T, n int) []T { return a[max(0, len(a)-n):] }

func One(s string, choices ...string) bool {
	for _, c := range choices {
		if s == c {
			return true
		}
	}
	return false
}

func CloseResource(c io.Closer) {
	if err := c.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка закрытия ресурса:", err)
	}
}

func Plus(t time.Time, n int) time.Time { return t.Add(time.Duration(n) * time.Second) }

func Events(path string) (out []Event) {
	var prev time.Time
	for i, line := range Lines(path) {
		msg := fmt.Sprintf("Некорректное событие или порядок времени, строка %d", i+1)
		var e Event
		Require(Strict(line, &e) && Trim(e.Id) != "" && e.Chat != 0, msg)
		t, err := time.Parse(time.RFC3339Nano, e.At)
		Require(err == nil && !t.Before(prev), msg)
		prev = t
		e.At = Stamp(t)
		if e.Kind != "tick" {
			Require(len(e.OpenQuestions)+len(e.ConfirmedDecisions) == 0, msg)
		}
		if e.Kind != "goal" {
			Require(e.Criterion == "" && e.Deadline == "", msg)
		}
		if e.ReplyTo != "" {
			Require(e.Kind == "message" && Trim(e.ReplyTo) != "" && e.Id != e.ReplyTo, msg)
		}
		switch e.Kind {
		case "goal":
			due, err := time.Parse(time.RFC3339Nano, e.Deadline)
			Require(err == nil && due.After(t) && e.Topic == 0 && Trim(e.Text) != "" && Trim(e.Criterion) != "", msg)
			e.Deadline = Stamp(due)
		case "message":
			Require(Trim(e.Author) != "" && Trim(e.Text) != "", msg)
		case "tick":
			Require(e.Author == "" && e.Text == "", msg)
			for _, a := range [][]string{e.OpenQuestions, e.ConfirmedDecisions} {
				Require(len(a) <= 10, msg)
				for _, v := range a {
					Require(Trim(v) != "" && len([]rune(v)) <= 500, msg)
				}
			}
		default:
			Require(false, msg)
		}
		out = append(out, e)
	}
	return
}
