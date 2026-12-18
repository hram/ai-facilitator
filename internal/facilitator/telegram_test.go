package facilitator

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type harness struct {
	*bot
	clock   time.Time
	queue   [][]update
	sent    []string
	replies []int64
	fail    bool
}

func setup(t *testing.T) *harness {
	t.Helper()
	g := events("examples/telegram-replay.jsonl")[0]
	z, err := time.LoadLocation("Europe/Moscow")
	check(err)
	h := &harness{clock: instant("2026-12-21T07:05:00Z")}
	h.bot = &bot{
		db:       testDB(t),
		id:       99,
		chat:     -101,
		days:     14,
		started:  instant(g.At),
		active:   true,
		z:        z,
		start:    "09:00",
		end:      "18:00",
		leaders:  map[string]bool{"11": true},
		username: "demo_bot",
		provider: "fixture",
		p:        defaults(),
		now:      func() time.Time { return h.clock },

		m: models{modelFor("fixtures/telegram-analysis.jsonl", false), modelFor("fixtures/telegram-review.jsonl", true)},
		poll: func(int64, int) ([]update, bool) {
			if len(h.queue) == 0 {
				return nil, true
			}
			v := h.queue[0]
			h.queue = h.queue[1:]
			return v, true
		},
		send: func(topic, reply int64, text string) int64 {
			if topic != 7 {
				t.Errorf("wrong topic %d", topic)
			}
			h.sent = append(h.sent, text)
			h.replies = append(h.replies, reply)
			if h.fail {
				return 0
			}
			return int64(1000 + len(h.sent))
		},
	}
	h.db.enable(h.chat, true)
	h.db.append(g)
	return h
}

func (h *harness) msg(id, author int64, text string) update {
	m := &message{Id: id, Topic: 7, Text: text, Date: h.clock.Unix()}
	m.Chat.Id = h.chat
	m.Chat.Type = "supergroup"
	m.Chat.IsForum = true
	m.From.Id = author
	return update{Id: &id, Message: m}
}

func (h *harness) say(author int64, text string) { h.ingest(h.msg(h.db.offset(h.id)+1, author, text)) }

func (h *harness) current() Step { return h.db.steps(h.chat)[0] }

func TestTelegramDelivery(t *testing.T) {
	for _, mode := range []string{"sent", "unknown", "shadow", "backlog", "edit", "pause", "goal", "disable", "hours", "foreign"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			batch := recorded("telegram")
			h.queue = [][]update{batch[:6]}
			switch mode {
			case "unknown":
				h.fail = true
			case "shadow":
				h.active = false
				h.send = nil
				h.db.enable(h.chat, false)
			case "backlog":
				h.started = h.clock
			case "edit":
				h.queue = append(h.queue, batch[9:])
			case "pause":
				h.queue = append(h.queue, []update{h.msg(106, 22, "/pause")})
			case "goal":
				h.queue = append(h.queue, []update{h.msg(106, 11, "/goal Новая цель | Метрика | 2027-01-01T10:00:00Z")})
			case "foreign":
				h.queue = [][]update{batch[6:8]}
			case "disable", "hours":
				old := h.m.Analyst
				h.m.Analyst = func(in Input) (string, bool) {
					if mode == "disable" {
						h.db.enable(h.chat, false)
					} else {
						h.clock = instant("2026-12-21T15:00:00Z")
					}
					return old(in)
				}
			}
			h.step(0)
			h.queue = [][]update{batch[:6]}
			h.step(0)
			ds := h.db.decisions(h.chat)
			switch mode {
			case "sent", "unknown":
				want := "SENT"
				if h.fail {
					want = "UNKNOWN"
				}
				if len(ds) != 1 || ds[0].Delivery != want || !slices.Equal(h.replies, []int64{6}) {
					t.Fatal(ds, h.replies)
				}
				h.say(22, "/status")
				h.say(22, "/help")
				contains(t, h.sent[2], "/pause")
				if !h.fail {
					contains(t, h.sent[1], h.sent[0])
				}
			case "goal":
				if len(h.sent) != 1 || len(h.db.goals(h.chat)) != 2 {
					t.Fatal(h.sent)
				}
			case "shadow":
				if len(ds) != 1 || ds[0].Delivery != "" {
					t.Fatal(ds)
				}
			default:
				if len(h.sent) != 0 {
					t.Fatal(h.sent)
				}
				if mode == "hours" && ds[0].Review.Reason != "OUTSIDE_HOURS" {
					t.Fatal(ds)
				}
				if mode == "edit" && (ds[0].Review.Reason != "STALE" ||
					!strings.Contains(h.db.history(h.chat, 7)[5].Text, "договорились")) {
					t.Fatal(ds)
				}
			}
		})
	}
}

func TestTelegramWait(t *testing.T) {
	h := setup(t)
	h.queue = [][]update{recorded("telegram")[:6]}
	h.m.Arbiter = constant(`{"verdict":"WAIT","reason":"WAIT","sources":["6"]}`)
	h.step(0)
	h.step(0)
	if len(h.db.decisions(h.chat)) != 1 {
		t.Fatal("retried early")
	}
	h.clock = plus(h.clock, 60)
	h.m.Analyst = modelFor("fixtures/telegram-analysis.jsonl", false)
	h.step(0)
	if h.db.decisions(h.chat)[1].Review.Reason != "WAIT_LIMIT" {
		t.Fatal("unbounded wait")
	}
}

func TestTelegramControls(t *testing.T) {
	h := setup(t)
	h.say(22, "/goal Новая | Критерий | 2027-01-01T00:00:00Z")
	contains(t, h.sent[0], "только ведущий")
	h.say(22, "/pause")
	h.say(22, "/resume")
	if !h.db.control(h.chat).paused {
		t.Fatal("unauthorized resume")
	}
	h.say(11, "/resume")
	h.say(11, "/goal Новая | Критерий | 2027-01-01T00:00:00Z")
	if h.db.control(h.chat).paused || len(h.db.goals(h.chat)) != 2 || len(h.db.history(h.chat, 7)) != 0 {
		t.Fatal("control leaked")
	}
}

func TestSteps(t *testing.T) {
	for _, action := range []string{
		"normal", "cancel", "queued", "early", "move",
		"pending", "block", "pause", "disable", "goal", "no consent", "rejected", "foreign", "team",
	} {
		t.Run(action, func(t *testing.T) {
			h := setup(t)
			h.say(22, "/step Проверить")
			if action == "rejected" {
				h.say(22, "/reject S1")
				if h.current().State != "REJECTED" {
					t.Fatal(h.current())
				}
				return
			}
			if action == "team" {
				h.say(22, "/teamstep Команда")
				if len(h.db.steps(h.chat)) != 1 {
					t.Fatal("unauthorized team step")
				}
				h.say(11, "/teamstep Команда")
				h.say(22, "/confirm S5")
				h.say(11, "/edit S5 Проверить тесты")
				h.say(11, "/confirm S5")
				ss := h.db.steps(h.chat)
				if len(ss) != 2 || ss[1].ConfirmedBy != "11" || ss[1].Text != "Проверить тесты" {
					t.Fatal(ss)
				}
				return
			}
			switch action {
			case "no consent":
				h.say(22, "/confirm S1")
			case "foreign":
				h.say(11, "/confirm S1 | завтра 15:00")
			default:
				h.say(22, "/confirm S1 | завтра 15:00")
			}
			switch action {
			case "cancel":
				h.say(22, "/cancel S1")
			case "queued":
				u := h.msg(111, 22, "/cancel S1")
				h.started = plus(h.clock, 5)
				h.queue = [][]update{{u}}
			case "early":
				h.say(22, "/result S1 Готово")
			case "move":
				h.say(22, "/move S1 2026-12-22T18:00 | 2026-12-22T18:00")
			case "pending":
				h.say(22, "Проверил контракт")
				h.say(11, "/accept S1")
			case "block":
				h.say(22, "/block S1 Нет доступа")
			case "pause":
				h.say(33, "/pause")
			case "disable":
				h.db.enable(h.chat, false)
			case "goal":
				h.say(11, "/goal Другая | Тест | 2027-01-01T00:00:00Z")
			}
			h.sent = nil
			h.clock = instant("2026-12-22T12:00:00Z")
			h.step(0)
			h.step(0)
			if action == "normal" {
				if len(h.sent) != 1 || h.current().Claimed != "-101/S1/1" {
					t.Fatal(h.sent, h.current())
				}
			} else if len(h.sent) > 0 {
				t.Fatal(h.sent)
			}
			if action == "move" {
				h.clock = plus(h.clock, 10800)
				h.reminders()
				if h.current().Claimed != "-101/S1/2" {
					t.Fatal(h.current())
				}
			}
			if action == "pending" {
				h.say(22, "/accept S1")
				if h.current().State != "DONE" {
					t.Fatal(h.current())
				}
			}
		})
	}
}

func TestAmbiguousTime(t *testing.T) {
	h := setup(t)
	for _, s := range []string{
		"завтра в 15:00 или 16:00", "во вторник 23 декабря в 15:00",
		"завтра около 12:00", "15:00", "вчера в 15:00",
	} {
		if parseTime(s, h.clock, h.z) != "" {
			t.Error(s)
		}
	}
	z, _ := time.LoadLocation("Europe/Berlin")
	for _, s := range []string{"2027-10-31T02:30", "2027-03-28T02:30"} {
		if parseTime(s, h.clock, z) != "" {
			t.Error(s)
		}
	}
}

func TestLegacyRecords(t *testing.T) {
	h := setup(t)
	raw := `{"id":"S1","chat":-101,"topic":7,"goal":"G1","goalText":"G","text":"T","owner":"22",
"sources":["1"],"deadline":null,"obstacle":null,"evidence":[],"question":null}`
	exec(h.db, "INSERT INTO step_records VALUES(?,?,?,?)", h.chat, "S1", h.clock.Unix(), raw)
	h.say(22, "/confirm S1 | завтра 15:00")
	if s := h.current(); s.State != "OPEN" || s.Version != 1 {
		t.Fatal(s)
	}
	offset := h.db.offset(h.id)
	h.db.clean(h.chat, plus(h.clock, 86400))
	if len(h.db.steps(h.chat)) != 0 || len(h.db.goals(h.chat)) != 0 {
		t.Fatal("retention")
	}
	h.db.clean(h.chat, time.Time{})
	if h.db.offset(h.id) != offset || h.db.control(h.chat).enabled {
		t.Fatal("clear")
	}
}

func TestReport(t *testing.T) {
	h := setup(t)
	for i := int64(1); i <= 3; i++ {
		h.db.record(Decision{
			Chat:     h.chat,
			Topic:    7,
			Goal:     "G1",
			At:       stamp(h.clock),
			Review:   Review{Verdict: "SPEAK", Sources: []string{"1"}, Obstacle: "example"},
			UpdateId: i,
			Delivery: "SENT",
		})
	}
	h.say(22, "/feedback Q1 помогло")
	out := report(h.db, h.chat, h.clock, plus(h.clock, 1), nil)
	contains(t, out, "Инициативных вопросов: 3", "без отзыва: 2 Q2, Q3", "помогло: 1")
	if strings.Contains(out, fmt.Sprint("автор ", 22)) {
		t.Fatal(out)
	}
}
