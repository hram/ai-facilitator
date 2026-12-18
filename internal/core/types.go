package core

import "time"

type Event struct {
	Id                 string   `json:"id"`
	Chat               int64    `json:"chat"`
	At                 string   `json:"at"`
	Kind               string   `json:"kind"`
	Topic              int64    `json:"topic,omitempty"`
	Author             string   `json:"author,omitempty"`
	AuthorName         string   `json:"authorName,omitempty"`
	Text               string   `json:"text,omitempty"`
	ReplyTo            string   `json:"replyTo,omitempty"`
	Criterion          string   `json:"criterion,omitempty"`
	Deadline           string   `json:"deadline,omitempty"`
	OpenQuestions      []string `json:"openQuestions,omitempty"`
	ConfirmedDecisions []string `json:"confirmedDecisions,omitempty"`
	UpdateId           int64    `json:"updateId,omitempty"`
}

type Assessment struct {
	Relation  string   `json:"relation"`
	Situation string   `json:"situation"`
	Facts     []string `json:"facts"`
	Missing   string   `json:"missing"`
	Action    string   `json:"action"`
	Question  *string  `json:"question"`
}

type Review struct {
	Verdict  string   `json:"verdict"`
	Reason   string   `json:"reason"`
	Sources  []string `json:"sources"`
	Obstacle string   `json:"obstacle,omitempty"`
	Change   string   `json:"change,omitempty"`
}

type Decision struct {
	Chat     int64  `json:"chat"`
	Topic    int64  `json:"topic"`
	Goal     string `json:"goal"`
	At       string `json:"at"`
	Review   Review `json:"review"`
	RetryAt  string `json:"retryAt,omitempty"`
	Question string `json:"question,omitempty"`
	UpdateId int64  `json:"updateId,omitempty"`
	Attempt  int    `json:"attempt,omitempty"`
	Delivery string `json:"delivery,omitempty"`
}

type Step struct {
	Id                 string   `json:"id"`
	Chat               int64    `json:"chat"`
	Topic              int64    `json:"topic"`
	Goal               string   `json:"goal"`
	GoalText           string   `json:"goalText"`
	Text               string   `json:"text"`
	Owner              string   `json:"owner"`
	OwnerName          string   `json:"ownerName,omitempty"`
	Sources            []string `json:"sources"`
	Deadline           string   `json:"deadline"`
	Obstacle           string   `json:"obstacle"`
	Evidence           []string `json:"evidence"`
	Question           string   `json:"question"`
	State              string   `json:"state"`
	ConfirmedBy        string   `json:"confirmedBy,omitempty"`
	Confirmation       string   `json:"confirmation,omitempty"`
	Reminder           string   `json:"reminder,omitempty"`
	Version            int      `json:"version"`
	Claimed            string   `json:"claimed,omitempty"`
	Pending            string   `json:"pending,omitempty"`
	Result             string   `json:"result,omitempty"`
	ResultSource       string   `json:"resultSource,omitempty"`
	ResultConfirmation string   `json:"resultConfirmation,omitempty"`
	Blocker            string   `json:"blocker,omitempty"`
	Consent            string   `json:"consent,omitempty"`
	CreatedAt          string   `json:"createdAt,omitempty"`
	ConfirmedAt        string   `json:"confirmedAt,omitempty"`
	CompletedAt        string   `json:"completedAt,omitempty"`
}

type Agreement struct {
	Id           string   `json:"id"`
	Chat         int64    `json:"chat"`
	Text         string   `json:"text"`
	Status       string   `json:"status"`
	Sources      []string `json:"sources,omitempty"`
	ProposedBy   string   `json:"proposedBy,omitempty"`
	ProposedAt   string   `json:"proposedAt,omitempty"`
	ConfirmedBy  string   `json:"confirmedBy,omitempty"`
	Confirmation string   `json:"confirmation,omitempty"`
	ConfirmedAt  string   `json:"confirmedAt,omitempty"`
	CancelledBy  string   `json:"cancelledBy,omitempty"`
	Cancellation string   `json:"cancellation,omitempty"`
	CancelledAt  string   `json:"cancelledAt,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Replaces     string   `json:"replaces,omitempty"`
	ReplacedBy   string   `json:"replacedBy,omitempty"`
	Version      int      `json:"version,omitempty"`
}

type Feedback struct {
	Chat     int64  `json:"chat"`
	Question string `json:"question"`
	Author   string `json:"author"`
	Source   string `json:"source"`
	Rating   string `json:"rating"`
	At       string `json:"at,omitempty"`
}

type SummaryWindow struct {
	Kind  string    `json:"kind"`
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

type ContextStep struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Text    string `json:"text"`
	Result  string `json:"result,omitempty"`
	Blocker string `json:"blocker,omitempty"`
}

type MemoryNote struct {
	Kind       string   `json:"kind"`
	Text       string   `json:"text"`
	Sources    []string `json:"sources"`
	Supersedes []int64  `json:"supersedes,omitempty"`
}

type MemoryEntry struct {
	ID           int64    `json:"id"`
	Chat         int64    `json:"chat"`
	Topic        int64    `json:"topic"`
	Goal         string   `json:"goal"`
	At           string   `json:"at"`
	Confirmation string   `json:"confirmation"`
	Kind         string   `json:"kind"`
	Text         string   `json:"text"`
	Sources      []string `json:"sources"`
	Supersedes   []int64  `json:"supersedes,omitempty"`
}

type OutboundMessage struct {
	Chat        int64    `json:"chat"`
	Topic       int64    `json:"topic"`
	At          string   `json:"at"`
	Kind        string   `json:"kind"`
	ReplyTo     int64    `json:"replyTo"`
	MessageID   int64    `json:"messageId,omitempty"`
	Delivery    string   `json:"delivery"`
	Text        string   `json:"text"`
	Sources     []string `json:"sources,omitempty"`
	Diagnostics []string `json:"diagnostics,omitempty"`
}

type Input struct {
	Mode               string         `json:"mode,omitempty"`
	Scope              string         `json:"scope,omitempty"`
	ResponseCorrection string         `json:"responseCorrection,omitempty"`
	Progress           []ContextStep  `json:"progress,omitempty"`
	Period             *SummaryWindow `json:"period,omitempty"`
	ContextTruncated   bool           `json:"contextTruncated,omitempty"`
	Memory             []MemoryEntry  `json:"memory,omitempty"`
	Request            string         `json:"request,omitempty"`
	TimeZone           string         `json:"timeZone,omitempty"`
	Goal               string         `json:"goal"`
	Criterion          string         `json:"criterion"`
	Deadline           string         `json:"deadline"`
	Now                string         `json:"now"`
	OpenQuestions      []string       `json:"openQuestions"`
	ConfirmedDecisions []string       `json:"confirmedDecisions"`
	Messages           []Event        `json:"messages"`
	Candidate          *Assessment    `json:"candidate,omitempty"`
	PreviousObstacles  []string       `json:"previousObstacles,omitempty"`
}

type Label struct {
	Id        string `json:"id"`
	Title     string `json:"title"`
	Meaning   string `json:"meaning"`
	Forbidden string `json:"forbidden"`
	From      string `json:"from"`
	To        string `json:"to"`
}

type Independent struct {
	Chat    int64    `json:"chat"`
	Topic   int64    `json:"topic"`
	At      string   `json:"at"`
	Sources []string `json:"sources"`
}
