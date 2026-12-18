package facilitator

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

var telegramUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func TelegramCommand(args []string) { telegram(args) }

func telegram(args []string) {
	if len(args) == 0 {
		args = []string{"run"}
	}
	action := args[0]
	if one(action, "demo", "demo-active", "demo-steps", "demo-mvp") {
		demo(action, false)
		if action == "demo-mvp" {
			demo(action, true)
		}
		return
	}
	if action == "run" {
		mode := env("TELEGRAM_MODE", "OFF")
		if mode == "OFF" {
			fmt.Println("OFF — Telegram не читается")
			return
		}
		require(mode == "SHADOW", "Для ACTIVE используйте telegram active. TELEGRAM_MODE допускает OFF или SHADOW")
	}
	raw := trim(env("TELEGRAM_ALLOWED_CHATS", ""))
	require(regexp.MustCompile("^-[0-9]+$").MatchString(raw), "Для пилота укажите ID одной группы в TELEGRAM_ALLOWED_CHATS")
	chat := number(raw)
	require(chat < 0, "Нужен ID группы")
	days := setting("RETENTION_DAYS", 14, 1, 3650)
	path := env("TELEGRAM_DB", "shadow.db")
	require(path != "", "Проверьте TELEGRAM_DB")
	if action == "report" {
		f, err := os.Stat(path)
		require(err == nil && f.Mode().IsRegular(), "Не найдена база пилота")
	}
	j := open(path)
	defer closeResource(j)
	switch action {
	case "history":
		for _, g := range j.goals(chat) {
			fmt.Printf("%s %s | %s | %s | %s\n", g.At, g.Id, g.Text, g.Criterion, g.Deadline)
		}
	case "goal":
		require(len(args) == 4 && trim(args[1]) != "" && trim(args[2]) != "", "telegram goal цель критерий срок_ISO8601")
		now := time.Now()
		due := instant(args[3])
		require(due.After(now), "Срок должен быть в будущем")
		j.append(Event{
			Id:        "goal-" + uuid.NewString(),
			Chat:      chat,
			Kind:      "goal",
			At:        stamp(now),
			Text:      args[1],
			Criterion: args[2],
			Deadline:  stamp(due),
		})
		fmt.Println("Цель сохранена для", chat)
	case "disable":
		j.enable(chat, false)
	case "clear":
		require(len(args) == 2 && args[1] == fmt.Sprint(chat), "Для очистки укажите точный ID разрешённого чата")
		j.clean(chat, time.Time{})
		fmt.Println("Данные чата", chat, "удалены. Позиция чтения бота сохранена.")
	case "memory":
		require(len(args) == 1 || len(args) == 2, "telegram memory [тема]")
		var topic int64
		if len(args) == 2 {
			topic = number(args[1])
			require(topic >= 0, "ID темы должен быть неотрицательным")
		}
		j.clean(chat, plus(time.Now(), -days*86400))
		goal := j.goal(chat)
		for _, entry := range j.memoryEntries(thread{Chat: chat, Topic: topic}, goal.Id, -1) {
			fmt.Println(jsonText(entry))
		}
	case "outbound":
		require(len(args) <= 2, "telegram outbound [количество]")
		count := int64(20)
		if len(args) == 2 {
			count = number(args[1])
			require(count >= 1 && count <= 100, "Укажите количество от 1 до 100")
		}
		for _, message := range j.outbound(chat, plus(time.Now(), -days*86400), int(count)) {
			fmt.Println(jsonText(message))
		}
	case "steps", "decisions":
		j.clean(chat, plus(time.Now(), -days*86400))
		if action == "steps" {
			for _, s := range j.steps(chat) {
				fmt.Println(jsonText(s))
			}
			for _, f := range j.feedback(chat) {
				fmt.Println(jsonText(f))
			}
			return
		}
		ds := j.decisions(chat)
		for _, d := range ds {
			fmt.Printf("%s чат=%d тема=%s %s %s %v %s %s%s\n",
				d.At, chat, topicName(d.Topic), d.Review.Verdict, d.Review.Reason,
				d.Review.Sources, d.Delivery, d.Question, d.RetryAt)
		}
		fmt.Println("Решений:", len(ds))
	case "report":
		require(len(args) == 3 || len(args) == 4, "telegram report от_UTC до_UTC [разметка.jsonl]")
		var labels []Independent
		if len(args) == 4 {
			for _, line := range lines(args[3]) {
				if trim(line) != "" {
					labels = append(labels, decode[Independent](line))
				}
			}
		}
		fmt.Print(report(j, chat, instant(args[1]), instant(args[2]), labels))
	case "run", "active":
		serve(j, chat, days, action == "active")
	default:
		require(false, "Неизвестная команда telegram")
	}
}

func serve(j journal, chat int64, days int, active bool) {
	token := env("TELEGRAM_BOT_TOKEN", "")
	require(regexp.MustCompile("^[0-9]+:[A-Za-z0-9_-]+$").MatchString(token), "Проверьте TELEGRAM_BOT_TOKEN")
	base := env("LLM_BASE_URL", defaultURL)
	require(base != "" && base == env("SHADOW_ALLOWED_BASE_URL", ""), "Задайте SHADOW_ALLOWED_BASE_URL равным адресу провайдера")
	b := bot{
		db:          j,
		id:          number(strings.Split(token, ":")[0]),
		chat:        chat,
		days:        days,
		active:      active,
		z:           zone(),
		now:         time.Now,
		p:           policyEnv(),
		m:           models{modelFor("real", false), modelFor("real", true)},
		memoryModel: realModel(memoryPrompt),
		compact:     true,
	}
	lock, err := os.OpenFile(fmt.Sprintf("%s/facilitator-%d.lock",
		os.TempDir(), b.id), os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	check(err)
	defer closeResource(lock)
	require(syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil, "Бот уже запущен на этой машине")
	endpoint := "https://api.telegram.org/bot" + token + "/"
	b.detectChatLayout(endpoint)
	b.poll = func(offset int64, timeout int) ([]update, bool) {
		var result struct {
			Ok     bool
			Result []update
		}
		status := post(endpoint+"getUpdates", map[string]any{
			"offset":          offset,
			"timeout":         timeout,
			"allowed_updates": []string{"message", "edited_message"},
		}, nil, timeout+15, &result)
		require(status != 409, "Конфликт polling или webhook. Остановлено.")
		require(status < 400 || status >= 500 || status == 429, fmt.Sprintf("Telegram HTTP %d. Проверьте доступ.", status))
		return result.Result, status == 200 && result.Ok && result.Result != nil
	}
	b.username = env("TELEGRAM_USERNAME", "")
	mode := "SHADOW"
	if active {
		mode = "ACTIVE"
		b.leaders = map[string]bool{}
		for _, v := range strings.Split(env("TELEGRAM_LEADERS", ""), ",") {
			require(number(v) > 0, "Проверьте TELEGRAM_LEADERS")
			b.leaders[trim(v)] = true
		}
		require(telegramUsernamePattern.MatchString(b.username), "Задайте TELEGRAM_USERNAME без @")
		u, _ := url.Parse(base)
		b.provider = u.Hostname()
		b.dialogue = completionModel(facilitatorSystemPrompt(), 40, nil)
		b.summaryModel = realModelWithLimit(summaryPrompt, 4096)
		b.start = env("WORK_START", "09:00")
		b.end = env("WORK_END", "18:00")
		for _, s := range []string{b.start, b.end} {
			_, err := time.Parse("15:04", s)
			require(err == nil && len(s) == 5 && b.start < b.end, "Проверьте WORK_START и WORK_END")
		}
		b.send = func(topic, reply int64, text string) int64 {
			body := map[string]any{
				"chat_id":              chat,
				"reply_parameters":     map[string]int64{"message_id": reply},
				"link_preview_options": map[string]bool{"is_disabled": true},
				"text":                 text,
			}
			if topic != 0 {
				body["message_thread_id"] = topic
			}
			var response struct {
				Ok     bool
				Result struct {
					MessageID int64 `json:"message_id"`
				}
			}
			if post(endpoint+"sendMessage", body, nil, 15, &response) != 200 || !response.Ok {
				return 0
			}
			return response.Result.MessageID
		}
	}
	j.enable(chat, active)
	b.started = b.now()
	fmt.Printf("%s чат=%d\n", mode, chat)
	for !active || j.control(chat).enabled {
		if !b.step(10) {
			fmt.Fprintln(os.Stderr, "Ошибка чтения Telegram. Повтор через 30 секунд.")
			time.Sleep(30 * time.Second)
		}
	}
}
