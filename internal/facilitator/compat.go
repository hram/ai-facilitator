package facilitator

import (
	"database/sql"
	"io"
	"time"

	"ai-facilitator/internal/core"
	storage "ai-facilitator/internal/journal"
	"ai-facilitator/internal/llm"
	transport "ai-facilitator/internal/telegram"
	"ai-facilitator/prompts"
)

type (
	Event           = core.Event
	Assessment      = core.Assessment
	Review          = core.Review
	Decision        = core.Decision
	Step            = core.Step
	Agreement       = core.Agreement
	Feedback        = core.Feedback
	Input           = core.Input
	Label           = core.Label
	Independent     = core.Independent
	SummaryWindow   = core.SummaryWindow
	ContextStep     = core.ContextStep
	MemoryNote      = core.MemoryNote
	MemoryEntry     = core.MemoryEntry
	OutboundMessage = core.OutboundMessage
	failure         = core.Failure
	model           = llm.Model
	modelUsage      = llm.Usage
	message         = transport.Message
	update          = transport.Update
	messageEntity   = transport.Entity
	summaryWindow   = core.SummaryWindow
	contextStep     = core.ContextStep
	memoryNote      = core.MemoryNote
	memoryEntry     = core.MemoryEntry
	outboundMessage = core.OutboundMessage
)

var (
	analystPrompt     = prompts.Read("analyst-v1.txt")
	arbiterPrompt     = prompts.Read("arbiter-v1.txt")
	rulesPrompt       = prompts.Read("rules-v1.txt")
	dialoguePrompt    = prompts.Read("dialogue-v1.txt")
	memoryPrompt      = prompts.Read("memory-v1.txt")
	summaryPrompt     = prompts.Read("summary-v1.txt")
	facilitatorPrompt = prompts.Read("facilitator-v1.txt")
)

const (
	defaultURL         = llm.DefaultURL
	defaultModel       = llm.DefaultModel
	maxHistoryMessages = core.MaxHistoryMessages
	maxAnalystChars    = core.MaxAnalystChars
)

func require(ok bool, msg string) { core.Require(ok, msg) }
func check(e error)               { core.Check(e) }
func env(k, d string) string      { return core.Env(k, d) }
func number(v string) int64       { return core.Number(v) }
func setting(k string, d, min, max int) int {
	return core.Setting(k, d, min, max)
}
func stamp(t time.Time) string         { return core.Stamp(t) }
func instant(s string) time.Time       { return core.Instant(s) }
func zone() *time.Location             { return core.Zone() }
func jsonText(x any) string            { return core.JSONText(x) }
func decode[T any](s string) (v T)     { return core.Decode[T](s) }
func strict(s string, v any) bool      { return core.Strict(s, v) }
func read(path string) string          { return core.Read(path) }
func lines(path string) []string       { return core.Lines(path) }
func trim(s string) string             { return core.Trim(s) }
func stripJSONFence(raw string) string { return core.StripJSONFence(raw) }
func limit(s string, n int) string     { return core.Limit(s, n) }
func last[T any](a []T, n int) []T     { return core.Last(a, n) }
func one(s string, choices ...string) bool {
	return core.One(s, choices...)
}
func events(path string) (out []Event) { return core.Events(path) }
func closeResource(c io.Closer)        { core.CloseResource(c) }
func namesFromTopic(h []Event) []Event { return core.NamesFromTopic(h) }
func contextWords(s string) []string   { return core.ContextWords(s) }
func withoutSourceNumbers(s string, ids []string) string {
	return core.WithoutSourceNumbers(s, ids)
}

func post(endpoint string, body any, headers map[string]string, seconds int, result any) int {
	return llm.Post(endpoint, body, headers, seconds, result)
}

func postDetailed(endpoint string, body any, headers map[string]string, seconds int, result any) (int, string) {
	return llm.PostDetailed(endpoint, body, headers, seconds, result)
}

type modelCompletion struct {
	text      string
	failure   string
	retryable bool
}

type completion func(Input) modelCompletion

func realModel(prompt string) model { return llm.RealModel(prompt) }
func realModelWithLimit(prompt string, maxTokens int) model {
	return llm.RealModelWithLimit(prompt, maxTokens)
}
func observedModel(prompt string, observe func(*modelUsage)) model {
	return llm.ObservedModel(prompt, observe)
}
func completionModel(prompt string, timeoutSeconds int, observe func(*modelUsage)) completion {
	base := llm.CompletionModel(prompt, timeoutSeconds, observe)
	return func(in Input) modelCompletion {
		r := base(in)
		return modelCompletion{text: r.Text, failure: r.Failure, retryable: r.Retryable}
	}
}
func completionModelWithLimit(prompt string, timeoutSeconds, maxTokens int, observe func(*modelUsage)) completion {
	base := llm.CompletionModelWithLimit(prompt, timeoutSeconds, maxTokens, observe)
	return func(in Input) modelCompletion {
		r := base(in)
		return modelCompletion{text: r.Text, failure: r.Failure, retryable: r.Retryable}
	}
}

type journal struct{ *storage.Journal }

func open(path string) journal { return journal{storage.Open(path)} }

func exec(c storage.Connection, q string, a ...any) sql.Result { return storage.Exec(c, q, a...) }
func scalar[T any](c storage.Connection, q string, a ...any) (v T) {
	return storage.Scalar[T](c, q, a...)
}
func rows[T any](j journal, q string, a ...any) (out []T) { return storage.Rows[T](j.Journal, q, a...) }
func put(c storage.Connection, e Event, edit bool)        { storage.Put(c, e, edit) }

func (j journal) Transaction(fn func(*sql.Tx))       { j.Journal.Transaction(fn) }
func (j journal) transaction(fn func(*sql.Tx))       { j.Journal.Transaction(fn) }
func (j journal) goals(chat int64) []Event           { return j.Journal.Goals(chat) }
func (j journal) goal(chat int64) Event              { return j.Journal.Goal(chat) }
func (j journal) history(chat, topic int64) []Event  { return j.Journal.History(chat, topic) }
func (j journal) groupHistory(chat int64) []Event    { return j.Journal.GroupHistory(chat) }
func (j journal) steps(chat int64) []Step            { return j.Journal.Steps(chat) }
func (j journal) feedback(chat int64) []Feedback     { return j.Journal.Feedback(chat) }
func (j journal) agreements(chat int64) []Agreement  { return j.Journal.Agreements(chat) }
func (j journal) decisions(chat int64) []Decision    { return j.Journal.Decisions(chat) }
func (j journal) record(d Decision) int64            { return j.Journal.Record(d) }
func (j journal) append(e Event) bool                { return j.Journal.Append(e) }
func (j journal) clean(chat int64, before time.Time) { j.Journal.Clean(chat, before) }
func (j journal) enable(chat int64, on bool)         { j.Journal.Enable(chat, on) }
func (j journal) offset(bot int64) int64             { return j.Journal.Offset(bot) }
func (j journal) memoryEntries(k thread, goal string, count int) []MemoryEntry {
	return j.Journal.MemoryEntries(k.Chat, k.Topic, goal, count)
}
func (j journal) groupMemory(chat int64, goal string, count int) []MemoryEntry {
	return j.Journal.GroupMemory(chat, goal, count)
}
func (j journal) memoryOffset(k thread, goal string) int64 {
	return j.Journal.MemoryOffset(k.Chat, k.Topic, goal)
}
func (j journal) saveMemory(goal Event, topic, offset int64, messages []Event, notes []MemoryNote) {
	j.Journal.SaveMemory(goal, topic, offset, messages, notes)
}
func (j journal) outbound(chat int64, cutoff time.Time, count int) []OutboundMessage {
	return j.Journal.Outbound(chat, cutoff, count)
}
func (j journal) mergeReplyThreads(chat int64) { j.Journal.MergeReplyThreads(chat) }

type control struct {
	enabled, paused bool
	boundary        int64
}

func (j journal) control(chat int64) control {
	c := j.Journal.Control(chat)
	return control{enabled: c.Enabled, paused: c.Paused, boundary: c.Boundary}
}

func (j journal) Close() error { return j.Journal.Close() }

type thread = core.Thread

type Policy = policy

func PolicyEnv() Policy { return policyEnv() }

func Replay(j *storage.Journal, es []Event, m Models, p Policy, z *time.Location, w io.Writer) {
	replay(journal{Journal: j}, es, m, p, z, w)
}
