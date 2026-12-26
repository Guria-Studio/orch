package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"log"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/Guria-Studio/orch/internal/project"
)

// The times of the readings' items, in order.
const (
	early  = "2026-12-25T10:00:00Z"
	later  = "2026-12-25T11:00:00Z"
	latest = "2026-12-25T12:00:00Z"
)

func need(task string, reason project.AttentionReason, since string) project.AttentionItem {
	item := project.AttentionItem{TaskID: task, Reason: reason, Since: since, Detail: "what the agent wrote"}
	if task != "" {
		item.Title = "Title " + task
	}
	return item
}

func needs(items ...project.AttentionItem) *project.NeedsAttention {
	all := project.CapAttention(items)
	return &all
}

func liveRun(id string) *portfolioRun { return &portfolioRun{ID: id, Status: "live"} }

func endedRun(id, reason string) *portfolioRun {
	return &portfolioRun{ID: id, Status: "ended", EndReason: reason}
}

// app is a row of the project App of this machine, three tasks done.
func app(run *portfolioRun, items ...project.AttentionItem) portfolioRow {
	return portfolioRow{ID: "app", Name: "App", Done: 3, Run: run, NeedsAttention: needs(items...)}
}

// readings compares one after the other as the watcher does, and gives the
// notices of each reading after the first.
func readings(rows ...portfolioRow) [][]Notice {
	var prev []portfolioRow
	var out [][]Notice
	for i, r := range rows {
		cur := []portfolioRow{r}
		if n := changes(prev, cur, "en"); i > 0 {
			out = append(out, n)
		}
		prev = remember(prev, cur)
	}
	return out
}

func bodies(notices []Notice) []string {
	out := []string{}
	for _, n := range notices {
		out = append(out, n.Body)
	}
	return out
}

func TestANewItemGivesItsNoticeInEachLanguage(t *testing.T) {
	titles := map[string]string{"en": "App needs you", "es": "App te necesita", "pt": "App precisa de você"}
	for lang, want := range map[string]map[project.AttentionReason]string{
		"en": {
			project.AttentionRunDied:    "The run died with work left",
			project.AttentionQuestion:   "T1 asks a question: Title T1",
			project.AttentionServerDown: "T1 waits: its model server is not available: Title T1",
			project.AttentionBlocked:    "T1 is blocked: Title T1",
			project.AttentionStalled:    "The agent of T1 stalled: Title T1",
			project.AttentionLooping:    "The agent of T1 is looping: Title T1",
			project.AttentionCIFailing:  "The CI of T1 is failing: Title T1",
			"from_a_newer_server":       "T1 needs attention: Title T1",
		},
		"es": {
			project.AttentionRunDied:    "La ejecución murió con trabajo pendiente",
			project.AttentionQuestion:   "T1 hace una pregunta: Title T1",
			project.AttentionServerDown: "T1 espera: el servidor de su modelo no está disponible: Title T1",
			project.AttentionBlocked:    "T1 está bloqueada: Title T1",
			project.AttentionStalled:    "El agente de T1 está detenido: Title T1",
			project.AttentionLooping:    "El agente de T1 está en bucle: Title T1",
			project.AttentionCIFailing:  "La CI de T1 está fallando: Title T1",
			"from_a_newer_server":       "T1 requiere atención: Title T1",
		},
		"pt": {
			project.AttentionRunDied:    "A execução morreu com trabalho pendente",
			project.AttentionQuestion:   "T1 faz uma pergunta: Title T1",
			project.AttentionServerDown: "T1 está esperando: o servidor do modelo não está disponível: Title T1",
			project.AttentionBlocked:    "T1 está bloqueada: Title T1",
			project.AttentionStalled:    "O agente de T1 está parado: Title T1",
			project.AttentionLooping:    "O agente de T1 está em loop: Title T1",
			project.AttentionCIFailing:  "A CI de T1 está falhando: Title T1",
			"from_a_newer_server":       "T1 precisa de atenção: Title T1",
		},
	} {
		for reason, body := range want {
			target, run := OpenTarget{Project: "app", Task: "T1"}, liveRun("r1")
			if reason == project.AttentionRunDied {
				target, run = OpenTarget{Project: "app"}, endedRun("r1", project.RunDied)
			}
			got := changes([]portfolioRow{app(liveRun("r1"))}, []portfolioRow{app(run, need(target.Task, reason, early))}, lang)
			if want := []Notice{{Title: titles[lang], Body: body, Target: target}}; !slices.Equal(got, want) {
				t.Errorf("%s %s:\n got %+v\nwant %+v", lang, reason, got, want)
			}
		}
	}
}

func TestSeveralNewItemsGiveOneNotice(t *testing.T) {
	three := []project.AttentionItem{
		need("T1", project.AttentionQuestion, early), need("T2", project.AttentionBlocked, early), need("T3", project.AttentionBlocked, early),
	}
	dead := []project.AttentionItem{need("", project.AttentionRunDied, early), need("T1", project.AttentionBlocked, early)}
	for _, tt := range []struct {
		lang, title, body string
		run               *portfolioRun
		items             []project.AttentionItem
	}{
		{"en", "App: 3 things need you", "Title T1, Title T2…", liveRun("r1"), three},
		{"es", "App: 3 cosas te necesitan", "Title T1, Title T2…", liveRun("r1"), three},
		{"pt", "App: 3 coisas precisam de você", "Title T1, Title T2…", liveRun("r1"), three},
		{"en", "App: 2 things need you", "The run died with work left, Title T1", endedRun("r1", project.RunDied), dead},
	} {
		got := changes([]portfolioRow{app(liveRun("r1"))}, []portfolioRow{app(tt.run, tt.items...)}, tt.lang)
		want := []Notice{{Title: tt.title, Body: tt.body, Target: OpenTarget{Project: "app"}}}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.lang, got, want)
		}
	}
}

func TestAnEndedRunGivesItsReason(t *testing.T) {
	for lang, want := range map[string]map[string]string{
		"en": {
			project.RunFinished:   "The run finished. Tasks done: 3",
			project.RunStopped:    "The run was stopped. Tasks done: 3",
			project.RunStuck:      "The run is stuck. Tasks done: 3",
			project.RunFailed:     "The run failed. Tasks done: 3",
			project.RunDied:       "The run died. Tasks done: 3",
			"":                    "The run ended. Tasks done: 3",
			"from_a_newer_server": "The run ended. Tasks done: 3",
		},
		"es": {
			project.RunFinished:   "La ejecución terminó. Tareas hechas: 3",
			project.RunStopped:    "La ejecución se detuvo. Tareas hechas: 3",
			project.RunStuck:      "La ejecución está atascada. Tareas hechas: 3",
			project.RunFailed:     "La ejecución falló. Tareas hechas: 3",
			project.RunDied:       "La ejecución murió. Tareas hechas: 3",
			"":                    "La ejecución acabó. Tareas hechas: 3",
			"from_a_newer_server": "La ejecución acabó. Tareas hechas: 3",
		},
		"pt": {
			project.RunFinished:   "A execução terminou. Tarefas concluídas: 3",
			project.RunStopped:    "A execução foi parada. Tarefas concluídas: 3",
			project.RunStuck:      "A execução está travada. Tarefas concluídas: 3",
			project.RunFailed:     "A execução falhou. Tarefas concluídas: 3",
			project.RunDied:       "A execução morreu. Tarefas concluídas: 3",
			"":                    "A execução acabou. Tarefas concluídas: 3",
			"from_a_newer_server": "A execução acabou. Tarefas concluídas: 3",
		},
	} {
		for reason, body := range want {
			got := changes([]portfolioRow{app(liveRun("r1"))}, []portfolioRow{app(endedRun("r1", reason))}, lang)
			if want := []Notice{{Title: "App", Body: body, Target: OpenTarget{Project: "app"}}}; !slices.Equal(got, want) {
				t.Errorf("%s %q:\n got %+v\nwant %+v", lang, reason, got, want)
			}
		}
	}
}

// A server's item is told from the task's own, and from another server the same
// task found; a reading that only repeats them raises nothing.
func TestAServersItemIsNotTheTasksNorAnotherServers(t *testing.T) {
	down := func(detail string) project.AttentionItem {
		i := need("T1", project.AttentionServerDown, early)
		i.Detail = detail
		return i
	}
	blocked := need("T1", project.AttentionBlocked, early)
	one, two := down("http://a:1 (down): pi/a"), down("http://b:1 (key): pi/b")

	got := readings(app(nil), app(nil, one, blocked), app(nil, one, blocked), app(nil, one, two, blocked), app(nil, down("http://a:1 (failing): pi/a, pi/c"), two, blocked))
	want := [][]string{
		{"T1 waits: its model server is not available, Title T1"},
		nil,
		{"T1 waits: its model server is not available: Title T1"},
		nil,
	}
	if !slices.EqualFunc(got, want, func(a []Notice, b []string) bool { return slices.Equal(bodies(a), b) }) {
		t.Errorf("got %+v\nwant %q", got, want)
	}
}

// What a sequence of readings of one project raises, reading by reading after
// the first, which never raises anything.
func TestWhatEachReadingRaises(t *testing.T) {
	const (
		blockedT1 = "T1 is blocked: Title T1"
		finished  = "The run finished. Tasks done: 3"
		died      = "The run died. Tasks done: 3"
		diedWork  = "The run died with work left"
	)
	none := []string{}
	blocked := need("T1", project.AttentionBlocked, early)
	dead := func(since string) project.AttentionItem { return need("", project.AttentionRunDied, since) }
	older := func(blocked int) portfolioRow { return portfolioRow{ID: "app", Name: "App", Blocked: blocked} }
	unread := portfolioRow{ID: "app", Name: "App", Reason: "database is locked"}
	noList := app(liveRun("r1")) // its run was read, what needs attention was not
	noList.NeedsAttention = nil
	working := func(n int) portfolioRow {
		r := app(liveRun("r1"))
		r.InProgress = n
		return r
	}

	for name, tt := range map[string]struct {
		rows []portfolioRow
		want [][]string
	}{
		"the same item again":   {[]portfolioRow{app(nil), app(nil, blocked), app(nil, blocked)}, [][]string{{blockedT1}, none}},
		"a new since":           {[]portfolioRow{app(nil, blocked), app(nil, need("T1", project.AttentionBlocked, later))}, [][]string{{blockedT1}}},
		"a second reason":       {[]portfolioRow{app(nil, need("T1", project.AttentionQuestion, early)), app(nil, blocked)}, [][]string{{blockedT1}}},
		"an item that returns":  {[]portfolioRow{app(nil, blocked), app(nil), app(nil, blocked)}, [][]string{none, {blockedT1}}},
		"another task's item":   {[]portfolioRow{app(nil, blocked), app(nil, blocked, need("T2", project.AttentionBlocked, early))}, [][]string{{"T2 is blocked: Title T2"}}},
		"a new title":           {[]portfolioRow{app(nil, blocked), app(nil, project.AttentionItem{TaskID: "T1", Title: "Renamed", Reason: blocked.Reason, Since: early})}, [][]string{none}},
		"a budget wait":         {[]portfolioRow{app(nil), app(nil, need("T1", project.AttentionBudgetWait, early))}, [][]string{none}},
		"a wait beside an item": {[]portfolioRow{app(nil), app(nil, blocked, need("T2", project.AttentionBudgetWait, early))}, [][]string{{blockedT1}}},

		"between two tasks":            {[]portfolioRow{working(2), working(0), working(1)}, [][]string{none, none}},
		"a run that ends, once":        {[]portfolioRow{app(liveRun("r1")), app(endedRun("r1", "finished")), app(endedRun("r1", "finished"))}, [][]string{{finished}, none}},
		"a run that starts":            {[]portfolioRow{app(nil), app(liveRun("r1")), app(liveRun("r2"))}, [][]string{none, none}},
		"a first run already over":     {[]portfolioRow{app(nil), app(endedRun("r1", "finished"))}, [][]string{{finished}}},
		"a whole run in between":       {[]portfolioRow{app(endedRun("r1", "finished")), app(endedRun("r2", "finished"))}, [][]string{{finished}}},
		"one run ends, another starts": {[]portfolioRow{app(liveRun("r1")), app(liveRun("r2")), app(endedRun("r2", "finished"))}, [][]string{none, {finished}}},
		// With --task-locks a run that ended reads live while another run's
		// agent works, and ended again between two of its agents.
		"a run that ends twice":      {[]portfolioRow{app(liveRun("r1")), app(endedRun("r1", "finished")), app(liveRun("r1")), app(endedRun("r1", "finished"))}, [][]string{{finished}, none, none}},
		"an end and an item at once": {[]portfolioRow{app(liveRun("r1")), app(endedRun("r1", "finished"), blocked)}, [][]string{{blockedT1, finished}}},

		"a run that died":             {[]portfolioRow{app(liveRun("r1")), app(endedRun("r1", "died"), dead(early))}, [][]string{{diedWork}}},
		"with nothing left to do":     {[]portfolioRow{app(liveRun("r1")), app(endedRun("r1", "died"))}, [][]string{{died}}},
		"and then something to do":    {[]portfolioRow{app(liveRun("r1")), app(endedRun("r1", "died")), app(endedRun("r1", "died"), dead(early))}, [][]string{{died}, none}},
		"its time corrected":          {[]portfolioRow{app(endedRun("r1", "died"), dead(early)), app(endedRun("r1", "died"), dead(later))}, [][]string{none}},
		"another run died":            {[]portfolioRow{app(endedRun("r1", "died"), dead(early)), app(endedRun("r2", "died"), dead(early))}, [][]string{{diedWork}}},
		"while other agents work":     {[]portfolioRow{app(liveRun("r1")), app(liveRun("r1"), dead(early)), app(endedRun("r1", "died"), dead(early))}, [][]string{{diedWork}, none}},
		"and nothing left after them": {[]portfolioRow{app(liveRun("r1")), app(liveRun("r1"), dead(early)), app(endedRun("r1", "died"))}, [][]string{{diedWork}, none}},

		// A read that failed on the server.
		"the list is lost and returns":  {[]portfolioRow{app(liveRun("r1")), noList, app(liveRun("r1"), blocked)}, [][]string{none, {blockedT1}}},
		"nothing changed meanwhile":     {[]portfolioRow{app(nil, blocked), noList, app(nil, blocked)}, [][]string{none, none}},
		"the run ends unread":           {[]portfolioRow{app(liveRun("r1")), unread, unread, app(endedRun("r1", "finished"))}, [][]string{none, none, {finished}}},
		"the first read failed":         {[]portfolioRow{unread, app(endedRun("r1", "finished"), blocked), app(nil)}, [][]string{none, none}},
		"only the first list failed":    {[]portfolioRow{noList, app(endedRun("r1", "finished"), blocked)}, [][]string{none}},
		"an older server's failed read": {[]portfolioRow{older(3), unread, older(3), older(4)}, [][]string{none, none, {"4 blocked task(s)"}}},

		// A server with no list.
		"an older server":            {[]portfolioRow{older(1), older(2), older(2), older(1)}, [][]string{{"2 blocked task(s)"}, none, none}},
		"an older server is updated": {[]portfolioRow{older(1), app(endedRun("r1", "finished"), blocked), app(endedRun("r1", "finished"))}, [][]string{none, none}},
	} {
		t.Run(name, func(t *testing.T) {
			for i, got := range readings(tt.rows...) {
				if !slices.Equal(bodies(got), tt.want[i]) {
					t.Errorf("reading %d raised %q, want %q", i+2, bodies(got), tt.want[i])
				}
			}
		})
	}
}

// The server sends AttentionLimit items and how many there are. One that was
// behind the cut comes in when another leaves, and it is not new.
func TestAnItemBehindTheServersCutIsNotNew(t *testing.T) {
	var many []project.AttentionItem
	for i := range project.AttentionLimit + 1 {
		many = append(many, need(fmt.Sprintf("T%02d", i), project.AttentionBlocked, later))
	}
	fresh := need("NEW", project.AttentionBlocked, latest)
	waits := []project.AttentionItem{}
	for i := range project.AttentionLimit + 1 {
		waits = append(waits, need(fmt.Sprintf("W%02d", i), project.AttentionBudgetWait, later))
	}
	ci := need("CI", project.AttentionCIFailing, early)

	got := readings(app(nil, many...), app(nil, many[1:]...), app(nil, append([]project.AttentionItem{fresh}, many[1:]...)...))
	if len(got[0]) != 0 {
		t.Errorf("the item behind the cut raised %q", bodies(got[0]))
	}
	if want := []string{"NEW is blocked: Title NEW"}; !slices.Equal(bodies(got[1]), want) {
		t.Errorf("a new item in a cut list raised %q, want %q", bodies(got[1]), want)
	}
	// Waits go last: with one in the list, only waits are behind the cut.
	got = readings(app(nil, waits...), app(nil, append([]project.AttentionItem{ci}, waits...)...))
	if want := []string{"The CI of CI is failing: Title CI"}; !slices.Equal(bodies(got[0]), want) {
		t.Errorf("a new item over a cut list of waits raised %q, want %q", bodies(got[0]), want)
	}
}

// A project removed from the window and added again starts over.
func TestAProjectThatWasNotInThePreviousReadingRaisesNothing(t *testing.T) {
	blocked := need("T1", project.AttentionBlocked, early)
	other := portfolioRow{ID: "other", NeedsAttention: needs()}
	with := []portfolioRow{other, app(endedRun("r1", project.RunFinished), blocked)}
	last := remember(nil, []portfolioRow{app(liveRun("r1")), other})
	for _, rows := range [][]portfolioRow{{other}, with, with} {
		if got := changes(last, rows, "en"); len(got) != 0 {
			t.Errorf("raised %q", bodies(got))
		}
		last = remember(last, rows)
	}
	// Nor does a first reading with no project at all.
	if got := changes(remember(nil, []portfolioRow{}), with, "en"); len(got) != 0 {
		t.Errorf("after an empty reading: raised %q", bodies(got))
	}
}

func TestANoticeNeverPrintsWhatAnAgentWrote(t *testing.T) {
	for _, reason := range []project.AttentionReason{project.AttentionQuestion, project.AttentionBlocked, project.AttentionStalled, project.AttentionLooping, "other"} {
		got := changes([]portfolioRow{app(nil)}, []portfolioRow{app(nil, need("T1", reason, early))}, "en")
		if len(got) != 1 || strings.Contains(got[0].Title+got[0].Body, "agent wrote") {
			t.Errorf("%s: %+v, want one notice without the item's detail", reason, got)
		}
	}
}

// fakeSystem is the system's side of the notices. open, when set, holds the
// question of the permission until it is closed.
type fakeSystem struct {
	quiet    bool
	open     chan struct{}
	denied   bool
	askErr   error
	sendErr  error
	launched time.Time
	asked    int
	sent     []notifications.NotificationOptions
}

func (s *fakeSystem) sender() *noticeSender {
	return &noticeSender{
		quiet: func() bool { return s.quiet },
		authorize: func() (bool, error) {
			s.asked++
			if s.open != nil {
				<-s.open
			}
			return !s.denied && s.askErr == nil, s.askErr
		},
		push:     func(o notifications.NotificationOptions) error { s.sent = append(s.sent, o); return s.sendErr },
		launched: s.launched,
	}
}

func (s *fakeSystem) titles() []string {
	out := []string{}
	for _, o := range s.sent {
		out = append(out, o.Title)
	}
	return out
}

// captureLog is what fn logs.
func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var b bytes.Buffer
	was := log.Writer()
	log.SetOutput(&b)
	defer log.SetOutput(was)
	fn()
	return b.String()
}

func TestNoticesAreSentWithTheirTarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSystem{}
		sender := s.sender()
		sender.ask()
		synctest.Wait()
		target := OpenTarget{Server: "s1", Project: "app", Task: "T1"}
		sender.send(Notice{Title: "App needs you", Body: "T1 is blocked", Target: target})
		sender.send(Notice{Title: "App", Body: "The run finished"})
		if len(s.sent) != 2 {
			t.Fatalf("sent %d, want 2", len(s.sent))
		}
		one := s.sent[0]
		if got, ok := targetOf(one.Data); one.Title != "App needs you" || one.Body != "T1 is blocked" || !ok || got != target {
			t.Errorf("sent %+v, want the notice with its target", one)
		}
	})
}

// The system replaces a notice with another of the same id, also one of the
// app's launch before that nobody read.
func TestNoticeIDsAreNotUsedTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		seen := map[string]bool{}
		for range 2 {
			time.Sleep(time.Second) // the clock of the bubble
			s := &fakeSystem{launched: time.Now()}
			sender := s.sender()
			sender.ask()
			synctest.Wait()
			for range 2 {
				sender.send(Notice{Title: "App"})
			}
			for _, o := range s.sent {
				if o.ID == "" || seen[o.ID] {
					t.Errorf("the id %q was used before", o.ID)
				}
				seen[o.ID] = true
			}
		}
		if len(seen) != 4 {
			t.Errorf("%d ids for 4 notices", len(seen))
		}
	})
}

// The system may take minutes to answer, or as long as the person does: the
// watcher goes on, and what comes up meanwhile is not raised.
func TestThePermissionIsAskedOnceWithoutHoldingTheWatcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSystem{open: make(chan struct{})}
		sender := s.sender()
		sender.ask() // must not wait
		sender.send(Notice{Title: "while it asks"})
		synctest.Wait()
		sender.ask()
		synctest.Wait()
		if s.asked != 1 || len(s.sent) != 0 {
			t.Errorf("with the question open: asked %d times and sent %q, want 1 and nothing", s.asked, s.titles())
		}
		close(s.open)
		synctest.Wait()
		sender.ask()
		synctest.Wait()
		sender.send(Notice{Title: "after a yes"})
		if want := []string{"after a yes"}; s.asked != 1 || !slices.Equal(s.titles(), want) {
			t.Errorf("after the answer: asked %d times and sent %q, want 1 and %q", s.asked, s.titles(), want)
		}
	})
}

func TestThePermissionIsNotAskedWithTheNoticesOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeSystem{quiet: true}
		sender := s.sender()
		sender.ask()
		synctest.Wait()
		if s.asked != 0 {
			t.Error("asked with the notices off")
		}
		s.quiet = false
		sender.ask()
		synctest.Wait()
		if s.asked != 1 {
			t.Errorf("asked %d times once they are on, want 1", s.asked)
		}
	})
}

// A no can be changed in the system's settings while the app runs, so the
// notices are still tried; what fails is logged once, not at each of them.
func TestAPermissionOrANoticeThatFailsIsLoggedOnce(t *testing.T) {
	for name, tt := range map[string]struct {
		system fakeSystem
		want   []string
	}{
		"a no":                 {fakeSystem{denied: true}, []string{"not allowed"}},
		"the question fails":   {fakeSystem{askErr: errors.New("ask broke")}, []string{"ask broke"}},
		"the sending fails":    {fakeSystem{sendErr: errors.New("send broke")}, []string{"send broke"}},
		"both, one line each":  {fakeSystem{askErr: errors.New("ask broke"), sendErr: errors.New("send broke")}, []string{"ask broke", "send broke"}},
		"nothing fails, quiet": {fakeSystem{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &tt.system
				logged := captureLog(t, func() {
					sender := s.sender()
					sender.ask()
					synctest.Wait()
					for range 3 {
						sender.ask()
						sender.send(Notice{Title: "App"})
					}
					synctest.Wait()
				})
				if len(s.sent) != 3 {
					t.Errorf("tried %d notices, want 3", len(s.sent))
				}
				if strings.Count(logged, "\n") != len(tt.want) {
					t.Errorf("logged %q, want %d lines", logged, len(tt.want))
				}
				for _, want := range tt.want {
					if strings.Count(logged, want) != 1 {
						t.Errorf("logged %q, want %q once", logged, want)
					}
				}
			})
		})
	}
}

func TestATargetSurvivesTheTripThroughData(t *testing.T) {
	trip := func(data map[string]any) map[string]any { // the system keeps it as JSON
		b, err := json.Marshal(notifications.NotificationOptions{Data: data})
		if err != nil {
			t.Fatal(err)
		}
		var back notifications.NotificationOptions
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		return back.Data
	}
	for _, want := range []OpenTarget{
		{Server: "s1", Project: "app", Task: "T1"},
		{Project: "app", Task: "T1"},
		{Server: "s1", Project: "app"},
		{Project: "app"},
	} {
		if got, ok := targetOf(trip(want.data())); !ok || got != want {
			t.Errorf("targetOf = %+v, %v; want %+v", got, ok, want)
		}
	}
	for name, tt := range map[string]struct {
		data map[string]any
		want OpenTarget
		ok   bool
	}{
		"only a project":      {map[string]any{"project": "app"}, OpenTarget{Project: "app"}, true},
		"no data":             {nil, OpenTarget{}, false},
		"no project":          {map[string]any{"server": "s1", "task": "T1"}, OpenTarget{}, false},
		"a number for a task": {map[string]any{"project": "app", "task": 1.0}, OpenTarget{}, false},
		"a list for a server": {map[string]any{"project": "app", "server": []any{"s1"}}, OpenTarget{}, false},
		"a null project":      {map[string]any{"project": nil}, OpenTarget{}, false},
	} {
		if got, ok := targetOf(tt.data); ok != tt.ok || ok && got != tt.want {
			t.Errorf("%s: targetOf = %+v, %v; want %+v, %v", name, got, ok, tt.want, tt.ok)
		}
	}
}

func TestAClickRevealsThenOpens(t *testing.T) {
	target := OpenTarget{Server: "s1", Project: "app", Task: "T1"}
	response := func(data map[string]any) notifications.NotificationResult {
		return notifications.NotificationResult{Response: notifications.NotificationResponse{UserInfo: data}}
	}
	failed := response(target.data())
	failed.Error = errors.New("no")
	for name, tt := range map[string]struct {
		result notifications.NotificationResult
		want   []string
	}{
		"a target":        {response(target.data()), []string{"reveal", "open-target s1 app T1"}},
		"a broken target": {response(map[string]any{"project": 1.0}), []string{"reveal"}},
		"an error":        {failed, nil},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var did []string
				shown := make(chan struct{})
				click := noticeClicked(func() {
					<-shown // the window waits for the main thread
					did = append(did, "reveal")
				}, func(name string, data any) {
					target, ok := data.(OpenTarget) // the type the event is registered with
					if !ok {
						t.Errorf("emitted a %T", data)
					}
					did = append(did, strings.Join([]string{name, target.Server, target.Project, target.Task}, " "))
				})
				click(tt.result) // may be on the main thread: it must not wait
				close(shown)
				synctest.Wait()
				if !slices.Equal(did, tt.want) {
					t.Errorf("the click did %q, want %q", did, tt.want)
				}
			})
		})
	}
}

// What main() forgets, no other test sees.
func TestMainWiresTheNotices(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var clicks []string
	fields := map[string]string{}
	at := map[string]token.Pos{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			at[types.ExprString(n.Lhs[0])] = n.Pos()
		case *ast.CallExpr:
			name := types.ExprString(n.Fun)
			at[name] = n.Pos()
			if name == "notifier.OnNotificationResponse" {
				for _, arg := range n.Args {
					clicks = append(clicks, types.ExprString(arg))
				}
			}
		case *ast.CompositeLit:
			for _, elt := range n.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					fields[types.ExprString(n.Type)+"."+types.ExprString(kv.Key)] = types.ExprString(kv.Value)
				}
			}
		}
		return true
	})
	if want := []string{"noticeClicked(keeper.reveal, chat.emit)"}; !slices.Equal(clicks, want) {
		t.Errorf("a click is given to %q, want %q", clicks, want)
	}
	for field, want := range map[string]string{
		"noticeSender.quiet":     "projects.notificationsOff",
		"noticeSender.authorize": "notifier.RequestNotificationAuthorization",
		"noticeSender.push":      "notifier.SendNotification",
		"noticeSender.launched":  "time.Now()",
		"watcher.notice":         "notices.send",
		"watcher.ask":            "notices.ask",
		"watcher.lang":           "projects.noticeLanguage",
		"watcher.folders":        "projects.remoteFolderPaths",
	} {
		if fields[field] != want {
			t.Errorf("main() gives %s %q, want %q", field, fields[field], want)
		}
	}
	// chat.emit is nil until main() sets it.
	for _, order := range [][2]string{{"chat.emit", "notifier.OnNotificationResponse"}, {"notifier.OnNotificationResponse", "app.Run"}} {
		if first, then := at[order[0]], at[order[1]]; !first.IsValid() || !then.IsValid() || first >= then {
			t.Errorf("main() must have %s before %s", order[0], order[1])
		}
	}
}
