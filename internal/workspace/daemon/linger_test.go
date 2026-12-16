package daemon

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

func fixtureLoginctl(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "loginctl", name)) // #nosec G304 -- fixed testdata path
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lingerFixture is a Linux server whose loginctl prints loginctlOut and whose
// logind.conf is conf ("" for no file); dropins are the contents of files in
// /etc/systemd/logind.conf.d, by name.
func lingerFixture(t *testing.T, loginctlOut, conf string, dropins map[string]string) lingerSource {
	t.Helper()
	files := map[string][]byte{}
	if conf != "" {
		files["/etc/systemd/logind.conf"] = fixtureLoginctl(t, conf)
	}
	var globbed []string
	for name, fixture := range dropins {
		p := "/etc/systemd/logind.conf.d/" + name
		files[p] = fixtureLoginctl(t, fixture)
		globbed = append(globbed, p)
	}
	return lingerSource{
		goos: "linux",
		user: func() (string, error) { return "ana", nil },
		run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if want := []string{"show-user", "ana", "-p", "Linger"}; name != "loginctl" || !reflect.DeepEqual(args, want) {
				t.Errorf("ran %s %v, want loginctl %v", name, args, want)
			}
			if loginctlOut == "" {
				return nil, &exec.Error{Name: "loginctl", Err: exec.ErrNotFound}
			}
			return fixtureLoginctl(t, loginctlOut), nil
		},
		readFile: func(p string) ([]byte, error) {
			if b, ok := files[p]; ok {
				return b, nil
			}
			return nil, os.ErrNotExist
		},
		glob: func(pattern string) ([]string, error) {
			if pattern == "/etc/systemd/logind.conf.d/*.conf" {
				return globbed, nil
			}
			return nil, nil
		},
	}
}

func TestLingerOffAndKillUserProcessesGivesTheNoticeWithTheUser(t *testing.T) {
	n := lingerFixture(t, "show-user-linger-no.txt", "logind-kill-yes.conf", nil).notice(context.Background())
	want := &workspace.Notice{Code: "remote.linger_needed", Params: map[string]string{"user": "ana"}}
	if !reflect.DeepEqual(n, want) {
		t.Errorf("notice = %+v, want %+v", n, want)
	}
}

func TestLingerOnGivesNoNotice(t *testing.T) {
	if n := lingerFixture(t, "show-user-linger-yes.txt", "logind-kill-yes.conf", nil).notice(context.Background()); n != nil {
		t.Errorf("notice = %+v, want none", n)
	}
}

func TestKillUserProcessesOffGivesNoNotice(t *testing.T) {
	for _, conf := range []string{"logind-kill-no.conf", "logind-commented.conf", ""} {
		if n := lingerFixture(t, "show-user-linger-no.txt", conf, nil).notice(context.Background()); n != nil {
			t.Errorf("conf %q: notice = %+v, want none", conf, n)
		}
	}
}

func TestADropInOverridesLogindConf(t *testing.T) {
	src := lingerFixture(t, "show-user-linger-no.txt", "logind-kill-no.conf", map[string]string{"50-kill.conf": "logind-kill-yes.conf"})
	if n := src.notice(context.Background()); n == nil {
		t.Error("a drop-in with KillUserProcesses=yes gave no notice")
	}
	src = lingerFixture(t, "show-user-linger-no.txt", "logind-kill-yes.conf", map[string]string{"50-keep.conf": "logind-kill-no.conf"})
	if n := src.notice(context.Background()); n != nil {
		t.Errorf("a drop-in with KillUserProcesses=no gave %+v", n)
	}
}

func TestNoLoginctlGivesNoNotice(t *testing.T) {
	src := lingerFixture(t, "", "logind-kill-yes.conf", nil)
	if n := src.notice(context.Background()); n != nil {
		t.Errorf("notice = %+v, want none", n)
	}
	src = lingerFixture(t, "show-user-linger-no.txt", "logind-kill-yes.conf", nil)
	src.run = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("boom") }
	if n := src.notice(context.Background()); n != nil {
		t.Errorf("a failing loginctl gave %+v", n)
	}
}

func TestLingerIsLinuxOnly(t *testing.T) {
	src := lingerFixture(t, "show-user-linger-no.txt", "logind-kill-yes.conf", nil)
	src.goos = "darwin"
	if n := src.notice(context.Background()); n != nil {
		t.Errorf("notice on darwin = %+v, want none", n)
	}
}

func TestHostInfoIncludesTheLingerNotice(t *testing.T) {
	src := lingerFixture(t, "show-user-linger-no.txt", "logind-kill-yes.conf", nil)
	f := startDaemon(t, func(d *Daemon) { d.linger = src })
	c, _ := dial(t, f.sock)
	var info workspace.HostInfo
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, &info); err != nil {
		t.Fatalf("host.info: %v", err)
	}
	want := []workspace.Notice{{Code: "remote.linger_needed", Params: map[string]string{"user": "ana"}}}
	if !reflect.DeepEqual(info.Notices, want) {
		t.Errorf("notices = %+v, want %+v", info.Notices, want)
	}
}
