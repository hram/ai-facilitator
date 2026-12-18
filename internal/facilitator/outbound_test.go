package facilitator

import (
	"testing"
	"time"
)

func TestOutboundUnknownAndCleanup(t *testing.T) {
	h := setup(t)
	h.started = plus(h.clock, -60)
	h.send = func(_, _ int64, text string) int64 {
		logged := h.db.outbound(h.chat, h.started, 1)
		if len(logged) != 1 || logged[0].Delivery != "UNKNOWN" || logged[0].Text != text {
			t.Fatalf("attempt must be saved before send: %+v", logged)
		}
		return 0
	}
	u := h.msg(1, 21, "/help")
	h.ingest(u)
	h.ingest(u)
	logged := h.db.outbound(h.chat, h.started, 20)
	if len(logged) != 1 || logged[0].Kind != "command" || logged[0].Delivery != "UNKNOWN" ||
		logged[0].MessageID != 0 || logged[0].ReplyTo != 1 {
		t.Fatalf("outbound journal: %+v", logged)
	}

	if got := h.db.outbound(h.chat-1, h.started, 20); len(got) != 0 {
		t.Fatal(got)
	}
	h.db.clean(h.chat, plus(h.clock, 1))
	if got := h.db.outbound(h.chat, h.started, 20); len(got) != 0 {
		t.Fatal(got)
	}
	h.send = func(_, _ int64, _ string) int64 { return 12 }
	h.ingest(h.msg(2, 21, "/help"))
	h.db.clean(h.chat, time.Time{})
	if got := h.db.outbound(h.chat, h.started, 20); len(got) != 0 {
		t.Fatal(got)
	}
}
