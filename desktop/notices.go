package main

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/Guria-Studio/orch/internal/project"
)

// The system's notices: which ones two readings of a portfolio give, their
// words, and what a click on one does.

// Notice is one thing worth a system notification, and what its click opens.
type Notice struct {
	Title, Body string
	Target      OpenTarget
}

// OpenTarget is the "open-target" event. Server is "" for this machine, and
// Task is "" when the project's tasks are what opens.
type OpenTarget struct {
	Server  string `json:"server"`
	Project string `json:"project"`
	Task    string `json:"task"`
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[OpenTarget]("open-target") }

// noticeText is the words of the notices in one language.
type noticeText struct {
	needsYou string // the project
	many     string // the project, how many
	runDied  string
	reasons  map[project.AttentionReason]string // the task
	other    string                             // the task, for a reason of a newer server
	blocked  string                             // how many, from a server with no list
	ends     map[string]string
	ended    string // when nothing says how
	done     string // how many tasks
	server   string // its name
}

var noticeTexts = map[string]noticeText{
	"en": {
		needsYou: "%s needs you",
		many:     "%s: %d things need you",
		runDied:  "The run died with work left",
		reasons: map[project.AttentionReason]string{
			project.AttentionQuestion:   "%s asks a question",
			project.AttentionServerDown: "%s waits: its model server is not available",
			project.AttentionBlocked:    "%s is blocked",
			project.AttentionStalled:    "The agent of %s stalled",
			project.AttentionLooping:    "The agent of %s is looping",
			project.AttentionCIFailing:  "The CI of %s is failing",
		},
		other:   "%s needs attention",
		blocked: "%d blocked task(s)",
		ends: map[string]string{
			project.RunFinished: "The run finished",
			project.RunStopped:  "The run was stopped",
			project.RunStuck:    "The run is stuck",
			project.RunFailed:   "The run failed",
			project.RunDied:     "The run died",
		},
		ended:  "The run ended",
		done:   "Tasks done: %d",
		server: " (on %s)",
	},
	"es": {
		needsYou: "%s te necesita",
		many:     "%s: %d cosas te necesitan",
		runDied:  "La ejecución murió con trabajo pendiente",
		reasons: map[project.AttentionReason]string{
			project.AttentionQuestion:   "%s hace una pregunta",
			project.AttentionServerDown: "%s espera: el servidor de su modelo no está disponible",
			project.AttentionBlocked:    "%s está bloqueada",
			project.AttentionStalled:    "El agente de %s está detenido",
			project.AttentionLooping:    "El agente de %s está en bucle",
			project.AttentionCIFailing:  "La CI de %s está fallando",
		},
		other:   "%s requiere atención",
		blocked: "Tareas bloqueadas: %d",
		ends: map[string]string{
			project.RunFinished: "La ejecución terminó",
			project.RunStopped:  "La ejecución se detuvo",
			project.RunStuck:    "La ejecución está atascada",
			project.RunFailed:   "La ejecución falló",
			project.RunDied:     "La ejecución murió",
		},
		ended:  "La ejecución acabó",
		done:   "Tareas hechas: %d",
		server: " (en %s)",
	},
	"pt": {
		needsYou: "%s precisa de você",
		many:     "%s: %d coisas precisam de você",
		runDied:  "A execução morreu com trabalho pendente",
		reasons: map[project.AttentionReason]string{
			project.AttentionQuestion:   "%s faz uma pergunta",
			project.AttentionServerDown: "%s está esperando: o servidor do modelo não está disponível",
			project.AttentionBlocked:    "%s está bloqueada",
			project.AttentionStalled:    "O agente de %s está parado",
			project.AttentionLooping:    "O agente de %s está em loop",
			project.AttentionCIFailing:  "A CI de %s está falhando",
		},
		other:   "%s precisa de atenção",
		blocked: "Tarefas bloqueadas: %d",
		ends: map[string]string{
			project.RunFinished: "A execução terminou",
			project.RunStopped:  "A execução foi parada",
			project.RunStuck:    "A execução está travada",
			project.RunFailed:   "A execução falhou",
			project.RunDied:     "A execução morreu",
		},
		ended:  "A execução acabou",
		done:   "Tarefas concluídas: %d",
		server: " (em %s)",
	},
}

// runStatusEnded is portfolioRun.Status of a run that is over.
const runStatusEnded = "ended"

// died reports whether the server lists r's run among what needs a person.
func (r portfolioRow) died() bool {
	return r.NeedsAttention != nil && slices.ContainsFunc(r.NeedsAttention.Items, func(i project.AttentionItem) bool {
		return i.Reason == project.AttentionRunDied
	})
}

// over is the last run of r known to be over: it ended, or it died while the
// agents of another run work (--task-locks), and then it still reads live.
func (r portfolioRow) over() string {
	if r.Run != nil && (r.Run.Status == runStatusEnded || r.died()) {
		return r.Run.ID
	}
	return r.overRun
}

// projectKey tells a project from the others. Two folders may hold projects of
// one id, and then the portfolio has the row of one of them.
type projectKey struct{ server, root, id string }

func (r portfolioRow) key() projectKey { return projectKey{r.ServerID, r.Root, r.ID} }

func byProject(rows []portfolioRow) map[projectKey]portfolioRow {
	out := make(map[projectKey]portfolioRow, len(rows))
	for _, r := range rows {
		out[r.key()] = r
	}
	return out
}

// unread reports whether r, which followed b, says nothing of its project: the
// server could not read it, or lost the list it used to send.
func unread(b, r portfolioRow) bool {
	return r.Reason != "" || b.NeedsAttention != nil && r.NeedsAttention == nil
}

// remember is what the reading after cur is compared with, prev being what cur
// was compared with. A project cur could not read stays as prev had it, and one
// that has no reading yet waits for its first.
func remember(prev, cur []portfolioRow) []portfolioRow {
	before := byProject(prev)
	var out []portfolioRow
	for _, r := range cur {
		b, seen := before[r.key()]
		if unread(b, r) {
			if seen {
				out = append(out, b)
			}
			continue
		}
		r.overRun = cmp.Or(r.over(), b.over())
		out = append(out, r)
	}
	return out
}

// changes compares two readings of one source and says, in lang, what is worth
// a notice. prev is what remember kept. A project that is not in it raises
// nothing: this is its first reading.
func changes(prev, cur []portfolioRow, lang string) []Notice {
	before := byProject(prev)
	text := noticeTexts[lang]
	var out []Notice
	for _, r := range cur {
		b, seen := before[r.key()]
		if !seen || unread(b, r) {
			continue
		}
		name := cmp.Or(r.Name, r.ID)
		add := func(title, body, task string) {
			if r.Server != "" {
				body += fmt.Sprintf(text.server, r.Server)
			}
			out = append(out, Notice{Title: title, Body: body, Target: OpenTarget{Server: r.ServerID, Project: r.ID, Task: task}})
		}
		if r.NeedsAttention == nil { // an older server
			if r.Blocked > b.Blocked {
				add(fmt.Sprintf(text.needsYou, name), fmt.Sprintf(text.blocked, r.Blocked), "")
			}
			continue
		}
		if b.NeedsAttention == nil {
			continue // its first list, from a server just updated
		}
		switch items := newItems(b, r); len(items) {
		case 0:
		case 1:
			add(fmt.Sprintf(text.needsYou, name), text.item(items[0]), items[0].TaskID)
		default:
			first := text.short(items[0]) + ", " + text.short(items[1])
			if len(items) > 2 {
				first += "…"
			}
			add(fmt.Sprintf(text.many, name, len(items)), first, "")
		}
		// A run that died with work left is an item already.
		if r.Run != nil && r.Run.Status == runStatusEnded && r.Run.ID != b.over() && !r.died() {
			add(name, cmp.Or(text.ends[r.Run.EndReason], text.ended)+". "+fmt.Sprintf(text.done, r.Done), "")
		}
	}
	return out
}

// newItems are r's items that were not in b, the reading before it, and that
// ask something of the person.
func newItems(b, r portfolioRow) []project.AttentionItem {
	// What tells an item from another. The words may change under it, but for
	// the server a paused server's detail begins with: one task may find two.
	key := func(i project.AttentionItem) project.AttentionItem {
		k := project.AttentionItem{TaskID: i.TaskID, Reason: i.Reason, Since: i.Since}
		if i.Reason == project.AttentionServerDown {
			k.Detail, _, _ = strings.Cut(i.Detail, " ")
		}
		return k
	}
	had := map[project.AttentionItem]bool{}
	newest := ""
	for _, i := range b.NeedsAttention.Items {
		had[key(i)] = true
		newest = max(newest, i.Since) // one spelling, so text order is time order
	}
	// The server sends the first items and how many there are. One that was
	// behind that cut comes in when another leaves, and it is not new unless
	// it began after all those shown. Waits go last: with one in the list,
	// nothing else is behind the cut.
	shown := b.NeedsAttention.Items
	cut := len(shown) > 0 && len(shown) < b.NeedsAttention.Total && shown[len(shown)-1].Reason != project.AttentionBudgetWait

	var out []project.AttentionItem
	for _, i := range r.NeedsAttention.Items {
		switch i.Reason {
		case project.AttentionBudgetWait:
			continue
		case project.AttentionRunDied:
			// By the run's id: the time of its death can still be corrected.
			if r.over() == b.over() {
				continue
			}
		default:
			if had[key(i)] || cut && i.Since <= newest {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

// item says what an item is. It never says Detail, which an agent may have
// written.
func (t noticeText) item(i project.AttentionItem) string {
	if i.Reason == project.AttentionRunDied {
		return t.runDied
	}
	what := fmt.Sprintf(cmp.Or(t.reasons[i.Reason], t.other), i.TaskID)
	if i.Title == "" {
		return what
	}
	return what + ": " + i.Title
}

// short names an item among others. A paused server's title is that of the task
// that found it, which may be in the list on its own: it is named by the words.
func (t noticeText) short(i project.AttentionItem) string {
	if i.Reason == project.AttentionRunDied {
		return t.runDied
	}
	if i.Reason == project.AttentionServerDown {
		return fmt.Sprintf(t.reasons[i.Reason], i.TaskID)
	}
	return cmp.Or(i.Title, i.TaskID)
}

// noticeSender gives the notices to the system. ask and send are the
// watcher's: one goroutine calls both.
type noticeSender struct {
	quiet     func() bool // the Settings page's switch
	authorize func() (bool, error)
	push      func(notifications.NotificationOptions) error
	// launched tells this launch's notices from those of the one before.
	launched time.Time

	asked, failed bool
	seq           int
	answered      atomic.Bool
}

// ask asks the system for its permission, once per launch and not while the
// notices are off. The answer may take minutes, so it is not waited for.
func (s *noticeSender) ask() {
	if s.asked || s.quiet() {
		return
	}
	s.asked = true
	go func() {
		ok, err := s.authorize()
		if err == nil && !ok {
			err = errors.New("they are not allowed")
		}
		if err != nil {
			log.Printf("orch-desktop: asking to show notifications: %v", err)
		}
		s.answered.Store(true)
	}()
}

// send raises n. What comes up before the question has an answer is dropped.
// After a no it is still tried: the person can change it in the system's
// settings while the app runs.
func (s *noticeSender) send(n Notice) {
	if s.quiet() || !s.answered.Load() {
		return
	}
	s.seq++
	err := s.push(notifications.NotificationOptions{
		ID: fmt.Sprintf("orch-%d-%d", s.launched.UnixMilli(), s.seq), Title: n.Title, Body: n.Body, Data: n.Target.data(),
	})
	if err != nil && !s.failed {
		s.failed = true
		log.Printf("orch-desktop: showing a notification: %v (the next failures are not logged)", err)
	}
}

// data is t as the system keeps it with the notice; targetOf reads it back.
func (t OpenTarget) data() map[string]any {
	return map[string]any{"server": t.Server, "project": t.Project, "task": t.Task}
}

// targetOf reads a target from a notice's data. A field that is missing is
// empty; one that is not a string, or no project, is no target.
func targetOf(data map[string]any) (OpenTarget, bool) {
	var t OpenTarget
	for name, field := range map[string]*string{"server": &t.Server, "project": &t.Project, "task": &t.Task} {
		if v, there := data[name]; there {
			s, ok := v.(string)
			if !ok {
				return OpenTarget{}, false
			}
			*field = s
		}
	}
	return t, t.Project != ""
}

// noticeClicked answers a click on a notice: it shows the window and tells the
// page what to open. reveal waits for the main thread, which may be the one
// that calls this, so both go in a goroutine. The event is only queued: a page
// that is loading or has crashed misses it, and then the click only shows the
// window, whose rail lists what needs the person.
func noticeClicked(reveal func(), emit func(name string, data any)) func(notifications.NotificationResult) {
	return func(r notifications.NotificationResult) {
		if r.Error != nil {
			return
		}
		go func() {
			reveal()
			if target, ok := targetOf(r.Response.UserInfo); ok {
				emit("open-target", target)
			}
		}()
	}
}
