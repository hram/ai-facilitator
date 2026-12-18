package telegram

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"ai-facilitator/internal/core"
)

var UsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

type Entity struct {
	Type   string
	Offset int
	Length int
}

type Message struct {
	Id    int64 `json:"message_id"`
	Topic int64 `json:"message_thread_id"`
	Chat  struct {
		Id       int64
		Type     string
		Username string
		IsForum  bool `json:"is_forum"`
	}
	From struct {
		Id        int64
		Bot       bool   `json:"is_bot"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	Sender   any `json:"sender_chat"`
	Entities []Entity
	Date     int64
	Edited   int64 `json:"edit_date"`
	Text     string
	Reply    struct {
		Id int64 `json:"message_id"`
	} `json:"reply_to_message"`
}

type Update struct {
	Id      *int64 `json:"update_id"`
	Message *Message
	Edit    *Message `json:"edited_message"`
}

func (m Message) AuthorName() string {
	if m.Sender != nil {
		return ""
	}
	name := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, m.From.FirstName+" "+m.From.LastName)
	return core.Limit(strings.Join(strings.Fields(name), " "), 96)
}

func (m Message) Mention(username string) (string, bool) {
	if username == "" || len(m.Entities) == 0 {
		return "", false
	}
	units := utf16.Encode([]rune(m.Text))
	entities := slices.Clone(m.Entities)
	slices.SortFunc(entities, func(a, b Entity) int {
		if a.Offset < b.Offset {
			return -1
		}
		if a.Offset > b.Offset {
			return 1
		}
		return 0
	})
	var question strings.Builder
	end := 0
	for _, entity := range entities {
		if entity.Type != "mention" || entity.Offset < end ||
			entity.Offset > len(units) || entity.Length <= 0 ||
			entity.Length > len(units)-entity.Offset {
			continue
		}
		next := entity.Offset + entity.Length
		if !strings.EqualFold(string(utf16.Decode(units[entity.Offset:next])), "@"+username) {
			continue
		}
		question.WriteString(string(utf16.Decode(units[end:entity.Offset])))
		question.WriteByte(' ')
		end = next
	}
	if end == 0 {
		return "", false
	}
	question.WriteString(string(utf16.Decode(units[end:])))
	return core.Trim(question.String()), true
}

func (m Message) LinkPrefix() string {
	if m.Chat.Type != "supergroup" {
		return ""
	}
	if m.Chat.Username != "" {
		if !UsernamePattern.MatchString(m.Chat.Username) {
			return ""
		}
		return "https://t.me/" + m.Chat.Username + "/"
	}
	id, ok := strings.CutPrefix(strconv.FormatInt(m.Chat.Id, 10), "-100")
	if !ok || id == "" {
		return ""
	}
	return "https://t.me/c/" + id + "/"
}
