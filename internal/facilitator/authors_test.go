package facilitator

import "testing"

func TestNamesFromTopic(t *testing.T) {
	history := []Event{
		{Author: "7", Text: "Старое сообщение"},
		{Author: "7", AuthorName: "Анна"},
		{Author: "8"},
		{Author: "7", AuthorName: "Анна Смирнова"},
	}
	got := namesFromTopic(history)
	if got[0].AuthorName != "Анна Смирнова" || got[1].AuthorName != "Анна" || got[2].AuthorName != "" || history[0].AuthorName != "" {
		t.Fatal(got)
	}
}

func TestAuthorNameIgnoresSenderChatAndFiltersFormatting(t *testing.T) {
	var m message
	m.From.FirstName = "\u202e Анна\n"
	m.From.LastName = " Смирнова "
	if got := m.AuthorName(); got != "Анна Смирнова" {
		t.Fatal(got)
	}
	m.Sender = struct{}{}
	if got := m.AuthorName(); got != "" {
		t.Fatal(got)
	}
}

func TestWithoutSourceNumbersLeavesUnrelatedNumbers(t *testing.T) {
	text := "Анна предложила вариант (231), Борис подтвердил (232, 243). Цель (95) и план 5 из 5."
	got := withoutSourceNumbers(text, []string{"231", "232", "243"})
	want := "Анна предложила вариант, Борис подтвердил. Цель (95) и план 5 из 5."
	if got != want {
		t.Fatalf("got %q", got)
	}
}
