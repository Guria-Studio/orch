package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

func transferFixture(t *testing.T) (tf, string) {
	t.Helper()
	f, root, _, _ := filesFixture(t)
	mustWrite(t, filepath.Join(root, "a.txt"), "moved", 0o600)
	return f, root
}

func TestTransferMovesOneItemIntoAFolder(t *testing.T) {
	f, root := transferFixture(t)
	res, err := f.f.Transfer(bg, root, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "docs/sub"})
	if err != nil {
		t.Fatal(err)
	}
	want := []workspace.TransferItem{{From: "a.txt", To: "docs/sub/a.txt", Status: "moved"}}
	if len(res.Conflicts) != 0 || len(res.Items) != 1 || res.Items[0].From != want[0].From || res.Items[0].To != want[0].To || res.Items[0].Status != want[0].Status {
		t.Fatalf("Transfer = %+v, want items %+v", res, want)
	}
	mustExist(t, filepath.Join(root, "docs/sub/a.txt"), true)
	mustExist(t, filepath.Join(root, "a.txt"), false)
	if b, _ := os.ReadFile(filepath.Join(root, "docs/sub/a.txt")); string(b) != "moved" {
		t.Errorf("moved file = %q", b)
	}
}

func TestTransferIntoTheRootIsAllowed(t *testing.T) {
	f, root := transferFixture(t)
	res, err := f.f.Transfer(bg, root, workspace.TransferRequest{Items: []string{"docs/Makefile"}, Dir: ""})
	if err != nil || len(res.Items) != 1 || res.Items[0].To != "Makefile" {
		t.Fatalf("Transfer = %+v, %v", res, err)
	}
	mustExist(t, filepath.Join(root, "Makefile"), true)
}

func TestTransferRefusals(t *testing.T) {
	f, root := transferFixture(t)
	cases := []struct {
		name string
		req  workspace.TransferRequest
		code string
	}{
		{"into itself", workspace.TransferRequest{Items: []string{"docs"}, Dir: "docs/sub"}, "files.into_itself"},
		{"into the same folder as itself", workspace.TransferRequest{Items: []string{"docs"}, Dir: "docs"}, "files.into_itself"},
		{"dir is a file", workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "script.sh"}, "files.not_a_folder"},
		{"dir is missing", workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "nope"}, "files.not_a_folder"},
		{"no items", workspace.TransferRequest{Dir: "docs"}, "files.no_items"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := f.f.Transfer(bg, root, c.req)
			if got, _ := workspace.CodeOf(err); got != c.code {
				t.Fatalf("Transfer err = %v (code %q), want code %q", err, got, c.code)
			}
		})
	}
	mustExist(t, filepath.Join(root, "docs/a.txt"), true)
	mustExist(t, filepath.Join(root, "a.txt"), true)
}

func TestTransferCleansEveryPath(t *testing.T) {
	f, root := transferFixture(t)
	for _, req := range []workspace.TransferRequest{
		{Items: []string{"../x"}, Dir: "docs"},
		{Items: []string{"/etc/passwd"}, Dir: "docs"},
		{Items: []string{"a.txt"}, Dir: "../outside"},
	} {
		if _, err := f.f.Transfer(bg, root, req); err == nil {
			t.Errorf("Transfer(%+v) succeeded, want CleanRel to refuse it", req)
		}
	}
	mustExist(t, filepath.Join(root, "a.txt"), true)
}

func TestTransferRefusesAFolderThatWasNotAdded(t *testing.T) {
	f, _ := transferFixture(t)
	_, err := f.f.Transfer(bg, t.TempDir(), workspace.TransferRequest{Items: []string{"a.txt"}, Dir: ""})
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Fatalf("Transfer err = %v (code %q), want files.not_added", err, code)
	}
}

// Until F19.2.T1 only one item, a move, no clash is done.
func TestTransferTheRestIsNotImplementedYet(t *testing.T) {
	f, root := transferFixture(t)
	for _, req := range []workspace.TransferRequest{
		{Items: []string{"a.txt", "script.sh"}, Dir: "docs"},
		{Items: []string{"a.txt"}, Dir: "docs/sub", Copy: true},
		{Items: []string{"a.txt"}, Dir: "docs"}, // docs/a.txt exists: a clash
	} {
		_, err := f.f.Transfer(bg, root, req)
		if err == nil || err.Error() != "transfer: not implemented yet" {
			t.Errorf("Transfer(%+v) err = %v, want the not-implemented error", req, err)
		}
		if code, _ := workspace.CodeOf(err); code != "" {
			t.Errorf("Transfer(%+v) code = %q, want none", req, code)
		}
	}
	mustExist(t, filepath.Join(root, "a.txt"), true)
}
