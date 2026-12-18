package core

import (
	"fmt"
	"time"
)

type Thread struct {
	Chat, Topic int64
}

func (e Event) Key() Thread { return Thread{e.Chat, e.Topic} }

func (s Step) TimerKey() string { return fmt.Sprintf("%d/%s/%d", s.Chat, s.Id, s.Version) }

func (s Step) Describe(z *time.Location) string {
	local := func(v string) string {
		if v == "" {
			return "—"
		}
		return Instant(v).In(z).Format("2006-01-02T15:04")
	}
	owner := s.OwnerName
	if s.Owner == "" {
		owner = "не указан"
	} else if owner == "" {
		owner = "участник"
	}
	v := fmt.Sprintf("%s %s · %s · исполнитель %s", s.Id, s.State, s.Text, owner)
	if s.Deadline != "" {
		v += " · срок " + local(s.Deadline)
	}
	if s.Reminder != "" {
		v += " · напомнить " + local(s.Reminder) + " (" + z.String() + ")"
	}
	if s.Question != "" {
		v += " · " + s.Question
	}
	if s.Result != "" {
		v += " · результат: " + s.Result
	}
	if s.Blocker != "" {
		v += " · препятствие: " + s.Blocker
	}
	if s.Pending != "" {
		v += " · результат на подтверждении"
	}
	return v
}

func (s Step) ReminderDue(now time.Time) bool {
	return s.State == "OPEN" && s.Pending == "" &&
		s.Reminder != "" && s.Consent != "" && s.Confirmation != "" &&
		s.Claimed != s.TimerKey() && !Instant(s.Reminder).After(now)
}

func (d *Decision) Deny(reason string) {
	d.Review.Verdict = "SILENT"
	d.Review.Reason = reason
	d.Question = ""
	d.RetryAt = ""
}
