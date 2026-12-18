package facilitator

import (
	"fmt"
	"os"
	"time"
)

func recorded(name string) (out []update) {
	for _, v := range lines("fixtures/" + name + ".jsonl") {
		out = append(out, decode[update](v))
	}
	return
}

func demo(action string, self bool) {
	es := events("examples/telegram-replay.jsonl")
	goal := es[0]
	z, err := time.LoadLocation("Europe/Moscow")
	check(err)
	f, err := os.CreateTemp("", "facilitator-demo-*.db")
	check(err)
	check(f.Close())
	defer func() {
		if err := os.Remove(f.Name()); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	j := open(f.Name())
	defer func() { closeResource(j) }()
	active := action != "demo"
	j.enable(goal.Chat, active)
	j.append(goal)
	now := instant(goal.At)
	batch := recorded("telegram")[:6]
	calls, total := 0, 0
	replies := map[int64]int{}
	runner := func() *bot {
		return &bot{
			db:       j,
			id:       99,
			chat:     goal.Chat,
			days:     14,
			started:  now,
			active:   active,
			z:        z,
			start:    "09:00",
			end:      "18:00",
			leaders:  map[string]bool{"11": true},
			username: "demo_bot",
			provider: "fixture",
			p:        defaults(),
			now:      func() time.Time { return now },

			m: models{modelFor("fixtures/telegram-analysis.jsonl", false), modelFor("fixtures/telegram-review.jsonl", true)},
			poll: func(int64, int) ([]update, bool) {
				calls++
				items := batch
				batch = nil
				return items, true
			},
			send: func(topic, reply int64, text string) int64 {
				total++
				replies[reply]++
				fmt.Printf("Тестовый транспорт: чат=%d тема=%d ответ=%d %s %s\n",
					goal.Chat, topic, reply, now.In(z).Format("2006-01-02T15:04"), text)
				return int64(1000 + total)
			},
		}
	}
	b := runner()
	now = instant(es[len(es)-1].At)
	if self {
		now = plus(now, -60)
		fmt.Println("Команда выбирает пример до конца паузы")
	} else {
		fmt.Println("Обсуждение зашло в тупик")
	}
	b.step(0)
	if one(action, "demo", "demo-active") {
		ds := j.decisions(goal.Chat)
		require(len(ds) == 1, "Нет решения")
		d := ds[0]
		mode := "SHADOW"
		if active {
			mode = "ACTIVE"
		}
		fmt.Printf("Синтетический %s | %s тема=%d %s %s %v\n%s\ngetUpdates: %d | Исходящих действий: %d\n",
			mode, d.At, d.Topic, d.Review.Verdict, d.Review.Reason,
			d.Review.Sources, d.Question, calls, total)
		return
	}
	name := "steps"
	if self {
		name = "steps-self"
	}
	for i, u := range recorded(name) {
		if i == 3 {
			fmt.Println("Перезапуск и переход на вторник")
			replies[9] = 0 // Only count reminders after the restart.
			check(j.Close())
			j = open(f.Name())
			b = runner()
			now = instant("2026-12-22T12:00:00Z")
			b.step(0)
			b.step(0)
		}
		now = time.Unix(u.Message.Date, 0)
		batch = []update{u}
		b.step(0)
	}
	ss := j.steps(goal.Chat)
	require(len(ss) == 1, "Ожидался один шаг")
	s := ss[0]
	link := fmt.Sprintf("%s %v → %s", s.Obstacle, s.Evidence, s.Question)
	expected := 1
	var labels []Independent
	if self {
		expected = 0
		link = "самостоятельное решение [7, 8]"
		labels = []Independent{{Chat: goal.Chat, Topic: 7, At: s.ConfirmedAt, Sources: []string{"7", "8"}}}
	}
	fmt.Printf("Цель %s открыта → %s → %s подтверждение %s → %s %s/%s\n",
		j.goal(goal.Chat).Id, link, s.Id, s.Confirmation, s.State, s.ResultSource, s.ResultConfirmation)
	feedback := j.feedback(goal.Chat)
	questionsOK := len(j.past(goal.Chat, true)) == expected && replies[6] == expected
	reminderOK := replies[9] == 1 && s.Claimed == s.TimerKey()
	resultOK := s.State == "DONE" && s.ResultConfirmation != ""
	feedbackOK := self || (len(feedback) == 1 && feedback[0].Rating == "помогло")
	require(questionsOK && reminderOK && resultOK && feedbackOK, "Нарушена цепочка демонстрации")
	fmt.Print(report(j, goal.Chat, instant(goal.At), plus(now, 1), labels))
}
