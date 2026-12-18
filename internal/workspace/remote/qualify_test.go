package remote

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

func TestQualifyPath(t *testing.T) {
	q := workspace.QualifyRoot(server, "/srv/app")
	for _, tc := range []struct{ name, in, want string }{
		{"absolute", "/srv/app", q},
		{"relative", "srv/app", "srv/app"},
		{"dot relative", "./x", "./x"},
		{"empty", "", ""},
		{"already qualified", q, q},
	} {
		if got := qualifyPath(server, tc.in); got != tc.want {
			t.Errorf("%s: qualifyPath(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
		if again := qualifyPath(server, qualifyPath(server, tc.in)); again != tc.want {
			t.Errorf("%s: twice = %q, want %q", tc.name, again, tc.want)
		}
	}
}

func TestQualifyRootFields(t *testing.T) {
	q := func(p string) string { return workspace.QualifyRoot(server, p) }
	for _, tc := range []struct{ name, in, want string }{
		{
			"portfolio keeps every other byte",
			"{ \"projects\" : [ {\"project_id\":\"a\" ,\"root\" :  \"/srv/a\", \"n\":1.50,\"x\":\"<&>\"},\n {\"root\":\"/srv/b\",\"tasks\":[{\"root\":\"rel\"}]} ] }\n",
			"{ \"projects\" : [ {\"project_id\":\"a\" ,\"root\" :  \"" + q("/srv/a") + "\", \"n\":1.50,\"x\":\"<&>\"},\n {\"root\":\"" + q("/srv/b") + "\",\"tasks\":[{\"root\":\"rel\"}]} ] }\n",
		},
		{"already qualified", `{"root":"` + q("/srv/a") + `"}`, `{"root":"` + q("/srv/a") + `"}`},
		{"a value named root is not a key", `{"name":"root","path":"/srv/a"}`, `{"name":"root","path":"/srv/a"}`},
		{"non-string root", `{"root":null,"a":{"root":3}}`, `{"root":null,"a":{"root":3}}`},
		{"not json", `<html>/srv</html>`, `<html>/srv</html>`},
		{"empty", ``, ``},
		{"truncated", `{"root":"/srv/a"`, `{"root":"/srv/a"`},
	} {
		if got := string(qualifyRootFields(server, []byte(tc.in))); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func TestWorktreesAndTaskSourceComeBackQualified(t *testing.T) {
	f := newFake(t, map[string]wire.Handler{
		wire.MethodFilesWorktrees: func(context.Context, json.RawMessage) (any, error) {
			return workspace.WorktreeList{Worktrees: []workspace.TaskWorktree{
				{TaskID: "T1", Root: "/srv/app.worktrees/T1", Branch: "orch/T1"},
				{TaskID: "T2", Root: "/srv/app/.worktrees/T2", Legacy: true},
			}}, nil
		},
		wire.MethodGitTaskSource: func(context.Context, json.RawMessage) (any, error) {
			return workspace.TaskSource{Kind: "worktree", Root: "/srv/app.worktrees/T1", Ref: "orch/T1"}, nil
		},
	})
	l, err := f.c.Files().Worktrees(ctxT(t), "/srv/app")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{workspace.QualifyRoot(server, "/srv/app.worktrees/T1"), workspace.QualifyRoot(server, "/srv/app/.worktrees/T2")}
	for i, w := range l.Worktrees {
		if w.Root != want[i] {
			t.Errorf("worktree %d root = %q, want %q", i, w.Root, want[i])
		}
	}
	src := f.c.Git().TaskSource(ctxT(t), "/srv/app", "T1")
	if src.Root != want[0] || src.Kind != "worktree" || src.Ref != "orch/T1" {
		t.Errorf("TaskSource = %+v", src)
	}
}

func TestOverviewsComeBackQualified(t *testing.T) {
	f := newFake(t, map[string]wire.Handler{
		wire.MethodFilesOverview: func(context.Context, json.RawMessage) (any, error) {
			return []workspace.FolderOverview{
				{Root: "/srv/app", Orch: true, Worktrees: []workspace.WorktreeOverview{
					{TaskID: "T1", Root: "/srv/app.worktrees/T1", Branch: "orch/T1"},
					{TaskID: "T2", Root: "/srv/app/.worktrees/T2", Legacy: true},
				}},
				{Root: "/srv/plain", Worktrees: []workspace.WorktreeOverview{}},
			}, nil
		},
	})
	got, err := f.c.Files().Overview(ctxT(t), []string{"/srv/app", "/srv/plain"})
	if err != nil || len(got) != 2 {
		t.Fatalf("Overview = %+v, %v", got, err)
	}
	q := func(p string) string { return workspace.QualifyRoot(server, p) }
	if got[0].Root != q("/srv/app") || got[1].Root != q("/srv/plain") {
		t.Errorf("roots = %q, %q", got[0].Root, got[1].Root)
	}
	if w := got[0].Worktrees; len(w) != 2 || w[0].Root != q("/srv/app.worktrees/T1") || w[1].Root != q("/srv/app/.worktrees/T2") {
		t.Errorf("worktrees = %+v; want both roots qualified", w)
	}
}

func TestOrchHTTPQualifiesPortfolioRoots(t *testing.T) {
	body := `{"projects":[{"project_id":"a","root":"/srv/a"}]}`
	f := newFake(t, map[string]wire.Handler{
		wire.MethodOrchHTTP: func(context.Context, json.RawMessage) (any, error) {
			return workspace.HTTPResponse{Status: 200, Body: []byte(body)}, nil
		},
	})
	resp, err := newOrch(f.c).HTTP(ctxT(t), workspace.HTTPRequest{Method: "GET", Path: "/api/portfolio"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"projects":[{"project_id":"a","root":"` + workspace.QualifyRoot(server, "/srv/a") + `"}]}`
	if string(resp.Body) != want {
		t.Errorf("body = %s, want %s", resp.Body, want)
	}
}
