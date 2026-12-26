package publish

import (
	"context"
	"net/http/cgi"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const madeUpToken = "invented-token-123"

// Both clones fail against a port nobody listens on, and the error names the
// repository without the URL's token.
func TestAFailedPublishHidesURLCredentials(t *testing.T) {
	project := newRemote(t)
	mustGit(t, project, "remote", "set-url", "origin", "https://"+madeUpToken+"@127.0.0.1:1/o/r.git")

	_, err := PublishToGit(context.Background(), exportDir(t, nil), GitOptions{RepoDir: project})
	if err == nil {
		t.Fatal("a publish to a refusing address succeeded")
	}
	if strings.Contains(err.Error(), madeUpToken) {
		t.Errorf("the token is in: %v", err)
	}
	if !strings.Contains(err.Error(), "cloning https://127.0.0.1:1/o/r.git") {
		t.Errorf("the repository is not named: %v", err)
	}
}

// What a successful publish says it pushed to is printed.
func TestAPublishResultHidesURLCredentials(t *testing.T) {
	project := newRemote(t)
	bare := strings.TrimSpace(mustGit(t, project, "remote", "get-url", "origin"))
	mustGit(t, bare, "config", "http.receivepack", "true")
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{
		Path: filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + filepath.Dir(bare), "GIT_HTTP_EXPORT_ALL=1"},
	})
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	mustGit(t, project, "remote", "set-url", "origin", "http://someone:"+madeUpToken+"@"+host+"/remote.git")

	res, err := PublishToGit(context.Background(), exportDir(t, nil), GitOptions{RepoDir: project})
	if err != nil {
		t.Fatalf("PublishToGit: %v", err)
	}
	if want := "http://" + host + "/remote.git"; res.URL != want || !res.Pushed {
		t.Errorf("result = %+v, want pushed to %s", res, want)
	}
}
