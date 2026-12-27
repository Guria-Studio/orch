package telemetry

// Answer is what a computer tells a server's orch about its person's choice
// when it connects to it.
type Answer string

// The answers. Unknown, the notice not shown yet, counts as neither.
const (
	AnswerYes     Answer = "yes"
	AnswerNo      Answer = "no"
	AnswerUnknown Answer = "unknown"
)

// Answer is the person's on this computer. What is built into its app and
// where it runs do not count: a server applies its own.
func (c Conditions) Answer() Answer {
	switch {
	case c.DoNotTrack || c.ChoiceErr != nil || c.Choice.Off():
		return AnswerNo
	case c.Choice.NoticeVersion < NoticeVersion:
		return AnswerUnknown
	}
	return AnswerYes
}
