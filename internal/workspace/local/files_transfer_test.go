package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// batchRoot is a fresh root holding files (rel → body) and an empty dest/,
// with a trash directory unless noTrash.
func batchRoot(t *testing.T, noTrash bool, files map[string]string) (tf, string, string) {
	t.Helper()
	dir := t.TempDir()
	root, trash := filepath.Join(dir, "proj"), filepath.Join(dir, "trash")
	if err := os.MkdirAll(filepath.Join(root, "dest"), 0o750); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		mustWrite(t, filepath.Join(root, rel), body, 0o600)
	}
	if noTrash {
		trash = ""
	}
	return newTF(trash, root), root, trash
}

func doTransfer(t *testing.T, f tf, root string, req workspace.TransferRequest) workspace.TransferResult {
	t.Helper()
	res, err := f.f.Transfer(bg, root, req)
	if err != nil {
		t.Fatalf("Transfer(%+v): %v", req, err)
	}
	return res
}

func mustRead(t *testing.T, p, want string) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil || string(b) != want {
		t.Errorf("%s = %q, %v; want %q", p, b, err, want)
	}
}

// statuses is "from>to:status[code]" per item, for compact comparisons.
func statuses(res workspace.TransferResult) []string {
	out := make([]string, len(res.Items))
	for i, it := range res.Items {
		out[i] = it.From + ">" + it.To + ":" + it.Status
		if it.Code != "" {
			out[i] += "[" + it.Code + "]"
		}
	}
	return out
}

func wantStatuses(t *testing.T, res workspace.TransferResult, want ...string) {
	t.Helper()
	if got := statuses(res); !slices.Equal(got, want) {
		t.Fatalf("items = %q, want %q (result %+v)", got, want, res)
	}
}

func TestTransferMovesSeveralItemsInOrder(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"c.txt": "c", "a.txt": "a", "sub/b.txt": "b"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"c.txt", "a.txt", "sub/b.txt"}, Dir: "dest"})
	wantStatuses(t, res, "c.txt>dest/c.txt:moved", "a.txt>dest/a.txt:moved", "sub/b.txt>dest/b.txt:moved")
	for _, n := range []string{"a", "b", "c"} {
		mustRead(t, filepath.Join(root, "dest", n+".txt"), n)
	}
	mustExist(t, filepath.Join(root, "a.txt"), false)
}

func TestTransferNormalisesItems(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a/b/x.txt": "x"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a/b", "a", "a"}, Dir: "dest"})
	wantStatuses(t, res, "a>dest/a:moved")
	mustRead(t, filepath.Join(root, "dest/a/b/x.txt"), "x")
}

func TestTransferItemAlreadyThereIsSkipped(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"dest/a.txt": "a", "b.txt": "b"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"dest/a.txt", "b.txt"}, Dir: "dest"})
	wantStatuses(t, res, "dest/a.txt>:skipped[files.same_folder]", "b.txt>dest/b.txt:moved")
}

func TestTransferClashWithoutResolutionTouchesNothing(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a.txt": "new", "dest/a.txt": "old", "b.txt": "b"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"b.txt", "a.txt"}, Dir: "dest"})
	want := []workspace.TransferConflict{{Item: "a.txt", Existing: "dest/a.txt"}}
	if !slices.Equal(res.Conflicts, want) || len(res.Items) != 0 {
		t.Fatalf("Transfer = %+v, want conflicts %+v and no items", res, want)
	}
	mustRead(t, filepath.Join(root, "a.txt"), "new")
	mustRead(t, filepath.Join(root, "dest/a.txt"), "old")
	mustExist(t, filepath.Join(root, "b.txt"), true) // the free item did not move either
}

func TestTransferConflictCarriesBothKinds(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a/x.txt": "x", "dest/a": "a file"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a"}, Dir: "dest"})
	want := []workspace.TransferConflict{{Item: "a", Existing: "dest/a", ItemDir: true, ExistingDir: false}}
	if !slices.Equal(res.Conflicts, want) {
		t.Fatalf("conflicts = %+v, want %+v", res.Conflicts, want)
	}
}

func TestTransferKeepBoth(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a.txt": "new", "dest/a.txt": "old"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "dest", Resolve: map[string]workspace.Resolution{"a.txt": "keep_both"}})
	wantStatuses(t, res, "a.txt>dest/a copy.txt:moved")
	mustRead(t, filepath.Join(root, "dest/a.txt"), "old")
	mustRead(t, filepath.Join(root, "dest/a copy.txt"), "new")

	mustWrite(t, filepath.Join(root, "a.txt"), "newer", 0o600)
	res = doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "dest", Resolve: map[string]workspace.Resolution{"a.txt": "keep_both"}})
	wantStatuses(t, res, "a.txt>dest/a copy 2.txt:moved")
	mustRead(t, filepath.Join(root, "dest/a copy 2.txt"), "newer")
}

func TestTransferReplaceTrashesTheExisting(t *testing.T) {
	f, root, trash := batchRoot(t, false, map[string]string{"a.txt": "new", "dest/a.txt": "old"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "dest", Resolve: map[string]workspace.Resolution{"a.txt": "replace"}})
	wantStatuses(t, res, "a.txt>dest/a.txt:moved")
	if !res.Items[0].Replaced {
		t.Errorf("Replaced = false, want true")
	}
	mustRead(t, filepath.Join(root, "dest/a.txt"), "new")
	mustRead(t, filepath.Join(trash, "a.txt"), "old")
}

func TestTransferReplaceAFolderWhole(t *testing.T) {
	f, root, trash := batchRoot(t, false, map[string]string{"d/new.txt": "n", "dest/d/old.txt": "o"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"d"}, Dir: "dest", Resolve: map[string]workspace.Resolution{"d": "replace"}})
	wantStatuses(t, res, "d>dest/d:moved")
	mustRead(t, filepath.Join(root, "dest/d/new.txt"), "n")
	mustExist(t, filepath.Join(root, "dest/d/old.txt"), false)
	mustRead(t, filepath.Join(trash, "d/old.txt"), "o")
}

func TestTransferReplaceWithoutTrashFailsThatItem(t *testing.T) {
	f, root, _ := batchRoot(t, true, map[string]string{"a.txt": "new", "dest/a.txt": "old", "b.txt": "b"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt", "b.txt"}, Dir: "dest", Resolve: map[string]workspace.Resolution{"a.txt": "replace"}})
	wantStatuses(t, res, "a.txt>:failed[files.replace_unsupported]", "b.txt>dest/b.txt:moved")
	mustRead(t, filepath.Join(root, "dest/a.txt"), "old")
	mustRead(t, filepath.Join(root, "a.txt"), "new")
}

func TestTransferSkip(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a.txt": "new", "dest/a.txt": "old"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "dest", Resolve: map[string]workspace.Resolution{"a.txt": "skip"}})
	wantStatuses(t, res, "a.txt>:skipped")
	mustRead(t, filepath.Join(root, "a.txt"), "new")
	mustRead(t, filepath.Join(root, "dest/a.txt"), "old")
}

func TestTransferCopiesAFolderWhole(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"d/x.txt": "x", "d/e/y.txt": "y"})
	if err := os.Symlink("x.txt", filepath.Join(root, "d/e/link")); err != nil {
		t.Fatal(err)
	}
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"d"}, Dir: "dest", Copy: true})
	wantStatuses(t, res, "d>dest/d:copied")
	if want := []string{"dest/d/e/link"}; !slices.Equal(res.Items[0].Skipped, want) {
		t.Errorf("Skipped = %q, want %q", res.Items[0].Skipped, want)
	}
	mustRead(t, filepath.Join(root, "dest/d/x.txt"), "x")
	mustRead(t, filepath.Join(root, "dest/d/e/y.txt"), "y")
	mustExist(t, filepath.Join(root, "dest/d/e/link"), false)
	mustRead(t, filepath.Join(root, "d/x.txt"), "x") // the source stays
	noStaging(t, filepath.Join(root, "dest"))
}

func TestTransferCopyReplaceAndKeepBoth(t *testing.T) {
	f, root, trash := batchRoot(t, false, map[string]string{"a.txt": "new", "b.txt": "b2", "dest/a.txt": "old", "dest/b.txt": "b1"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt", "b.txt"}, Dir: "dest", Copy: true,
		Resolve: map[string]workspace.Resolution{"a.txt": "replace", "b.txt": "keep_both"}})
	wantStatuses(t, res, "a.txt>dest/a.txt:copied", "b.txt>dest/b copy.txt:copied")
	mustRead(t, filepath.Join(root, "dest/a.txt"), "new")
	mustRead(t, filepath.Join(trash, "a.txt"), "old")
	mustRead(t, filepath.Join(root, "dest/b copy.txt"), "b2")
	mustRead(t, filepath.Join(root, "a.txt"), "new")
	noStaging(t, filepath.Join(root, "dest"))
}

func noStaging(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".orch-partial-") {
			t.Errorf("staging entry left behind: %s", e.Name())
		}
	}
}

func TestTransferSymlinkItem(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"target.txt": "t"})
	if err := os.Symlink("target.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"link"}, Dir: "dest", Copy: true})
	wantStatuses(t, res, "link>:failed[files.symlink_not_copied]")
	mustExist(t, filepath.Join(root, "dest/link"), false)
	noStaging(t, filepath.Join(root, "dest"))

	res = doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"link"}, Dir: "dest"})
	wantStatuses(t, res, "link>dest/link:moved")
	if got, err := os.Readlink(filepath.Join(root, "dest/link")); err != nil || got != "target.txt" {
		t.Errorf("dest/link = %q, %v; want the link moved as a link to target.txt", got, err)
	}
}

func TestTransferItemGoneSincePreflightIsVanished(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a.txt": "a", "b.txt": "b"})
	transferBeforeItem.Store(root, func(item string) {
		if item == "a.txt" {
			_ = os.Remove(filepath.Join(root, "b.txt"))
		}
	})
	t.Cleanup(func() { transferBeforeItem.Delete(root) })
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"a.txt", "b.txt"}, Dir: "dest"})
	wantStatuses(t, res, "a.txt>dest/a.txt:moved", "b.txt>:failed[files.vanished]")
	if p := res.Items[1].Params["path"]; p != "b.txt" {
		t.Errorf("vanished path param = %q, want b.txt", p)
	}
}

func TestTransferCancelledStopsBetweenItems(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a.txt": "a", "b.txt": "b"})
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	transferBeforeItem.Store(root, func(string) { cancel() })
	t.Cleanup(func() { transferBeforeItem.Delete(root) })
	res, err := f.f.Transfer(ctx, root, workspace.TransferRequest{Items: []string{"a.txt", "b.txt"}, Dir: "dest"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	wantStatuses(t, res, "a.txt>dest/a.txt:moved") // the item under way finished; b was not reached
	mustExist(t, filepath.Join(root, "b.txt"), true)
}

// Two batches on one root do not interleave: the second waits for the first,
// and its preflight sees the first one's result as a conflict.
func TestTransferBatchesOnOneRootAreSerialised(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"a.txt": "first", "other/a.txt": "second"})
	started, release := make(chan struct{}), make(chan struct{})
	transferBeforeItem.Store(root, func(item string) {
		if item == "a.txt" {
			close(started)
			<-release
		}
	})
	t.Cleanup(func() { transferBeforeItem.Delete(root) })

	first := make(chan error, 1)
	go func() {
		_, err := f.f.Transfer(bg, root, workspace.TransferRequest{Items: []string{"a.txt"}, Dir: "dest"})
		first <- err
	}()
	select { // the first batch passed its preflight and holds the lock
	case <-started:
	case err := <-first:
		t.Fatalf("the first batch ended before its item: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the first batch never reached its item")
	}
	second := make(chan workspace.TransferResult, 1)
	go func() {
		res, err := f.f.Transfer(bg, root, workspace.TransferRequest{Items: []string{"other/a.txt"}, Dir: "dest"})
		if err != nil {
			t.Error(err)
		}
		second <- res
	}()
	select {
	case res := <-second:
		t.Fatalf("the second batch ran while the first held the root: %+v", res)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	res := <-second
	want := []workspace.TransferConflict{{Item: "other/a.txt", Existing: "dest/a.txt"}}
	if !slices.Equal(res.Conflicts, want) {
		t.Fatalf("second batch = %+v, want conflicts %+v", res, want)
	}
	mustRead(t, filepath.Join(root, "dest/a.txt"), "first")
	mustRead(t, filepath.Join(root, "other/a.txt"), "second")
}

func TestTransferTwoItemsOfOneNameConflict(t *testing.T) {
	f, root, _ := batchRoot(t, false, map[string]string{"x/a.txt": "1", "y/a.txt": "2"})
	res := doTransfer(t, f, root, workspace.TransferRequest{Items: []string{"x/a.txt", "y/a.txt"}, Dir: "dest"})
	want := []workspace.TransferConflict{{Item: "y/a.txt", Existing: "dest/a.txt"}}
	if !slices.Equal(res.Conflicts, want) {
		t.Fatalf("conflicts = %+v, want %+v", res.Conflicts, want)
	}
	mustExist(t, filepath.Join(root, "dest/a.txt"), false)
}
