package local

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// trashVolume picks the server trash an item is renamed into (D18 of
// docs/arch/002-remote-workspace.md, FR-52): ~/.orch/trash when the item is
// on the same filesystem, else <volume root>/.orch-trash/<uid>/. It runs only
// with Options.PerVolumeTrash; the Mac's ~/.Trash never goes through it.
//
// It never follows a symlink and never creates anything but ~/.orch/trash,
// <root>/.orch-trash, <root>/.orch-trash/<uid> and the .gitignore in it.
type trashVolume struct {
	home    string                            // ~/.orch/trash
	uid     int                               // numeric uid the <uid>/ dir is named after and owned by
	statDev func(path string) (uint64, error) // st_dev of path, not following a final symlink
}

// trashDest is where an item goes: Dir is the directory to rename into,
// Volume the mount point of the item's filesystem, Dev its st_dev.
type trashDest struct {
	Dir    string
	Volume string
	Dev    uint64
}

// shared is the volume's .orch-trash, or Dir in the home trash.
func (d trashDest) shared() string {
	if up := filepath.Dir(d.Dir); filepath.Base(up) == volumeTrashName {
		return up
	}
	return d.Dir
}

// volumeTrashName is the shared trash directory in a volume's root.
const volumeTrashName = ".orch-trash"

func newTrashVolume(home string) trashVolume {
	return trashVolume{home: home, uid: os.Getuid(), statDev: lstatDev}
}

// lstatDev is the st_dev of path from lstat(2).
func lstatDev(path string) (uint64, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("no device for %s", path)
	}
	return uint64(st.Dev), nil //nolint:gosec // st_dev is int32 on darwin, uint64 on linux: an identity for comparisons
}

// errVolumeNotWritable is the coded refusal for a volume orch cannot trash on.
func errVolumeNotWritable(volume string) error {
	return workspace.NewCoded("trash.volume_not_writable",
		fmt.Sprintf("cannot move to the trash on %s; delete it from a terminal on the server", volume),
		"volume", volume)
}

// errVolumeOtherOwner is the coded refusal for a volume whose .orch-trash
// another ordinary user made (sharedTrashOK), with what an admin can do.
func errVolumeOtherOwner(volume string) error {
	return workspace.NewCoded("trash.volume_other_owner",
		fmt.Sprintf("the trash on %s belongs to another user; an admin can fix it with: sudo chown -h root %q", volume, filepath.Join(volume, volumeTrashName)),
		"volume", volume)
}

// dest resolves the trash directory for item, an absolute, cleaned path.
func (v trashVolume) dest(item string) (trashDest, error) {
	dev, err := v.statDev(item)
	if err != nil {
		return trashDest{}, err
	}
	if err := ensureHomeTrash(v.home); err != nil {
		return trashDest{}, err
	}
	homeDev, err := v.statDev(v.home)
	if err != nil {
		return trashDest{}, err
	}
	root := v.volumeRoot(item, dev)
	if dev == homeDev {
		return trashDest{Dir: v.home, Volume: root, Dev: dev}, nil
	}
	if root == item { // a mount point: nothing can rename it, least of all into itself
		return trashDest{}, errVolumeNotWritable(root)
	}
	dir, err := v.volumeTrash(root)
	if err != nil {
		return trashDest{}, err
	}
	return trashDest{Dir: dir, Volume: root, Dev: dev}, nil
}

// ensureHomeTrash creates ~/.orch/trash 0700 when missing and refuses one that
// is not a real directory.
func ensureHomeTrash(home string) error {
	if err := os.MkdirAll(filepath.Dir(home), 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(home, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	fi, err := os.Lstat(home)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", home)
	}
	return nil
}

// volumeRoot is the mount point of item's filesystem: from item's parent it
// steps to ".." while the st_dev stays dev; "/" ends the walk. An unreadable
// parent ends it too, at the last directory known to be on dev.
func (v trashVolume) volumeRoot(item string, dev uint64) string {
	cur := filepath.Dir(item)
	if d, err := v.statDev(cur); err != nil || d != dev {
		// item is itself a mount point: its own path is the volume.
		return item
	}
	for cur != string(filepath.Separator) {
		parent := filepath.Dir(cur)
		d, err := v.statDev(parent)
		if err != nil || d != dev {
			break
		}
		cur = parent
	}
	return cur
}

// volumeTrash creates (when missing) and checks <root>/.orch-trash (01777)
// and <root>/.orch-trash/<uid> (0700) with its .gitignore. Any failure is
// trash.volume_not_writable {volume: root}, but a .orch-trash of another
// ordinary user, which is trash.volume_other_owner.
func (v trashVolume) volumeTrash(root string) (string, error) {
	shared := filepath.Join(root, volumeTrashName)
	if err := makeDir(shared, os.ModeSticky|0o777); err != nil { // 01777
		return "", errVolumeNotWritable(root)
	}
	fi, err := os.Lstat(shared)
	if err != nil || !fi.IsDir() {
		return "", errVolumeNotWritable(root)
	}
	if owner := ownerOf(fi); !sharedTrashOK(owner, v.uid, fi.Mode()) {
		if !sharedOwnerOK(owner, v.uid) {
			return "", errVolumeOtherOwner(root)
		}
		return "", errVolumeNotWritable(root)
	}
	own := filepath.Join(shared, strconv.Itoa(v.uid))
	if err := makeDir(own, 0o700); err != nil {
		return "", errVolumeNotWritable(root)
	}
	if !v.ownOK(own) {
		return "", errVolumeNotWritable(root)
	}
	if err := ignoreInGit(own); err != nil {
		return "", errVolumeNotWritable(root)
	}
	return own, nil
}

// ignoreInGit makes dir/.gitignore say "*" when there is none. The volume's
// root can be a repository itself (a container's /workspace, a data disk):
// without it a discarded secret.env is an untracked file again and `git add
// -A` stages it. It is there before a name is chosen, so a user's .gitignore
// finds the name taken. An entry already there is left as it is, but git reads
// no .gitignore through a link, so anything but a file is refused.
func ignoreInGit(dir string) error {
	p := filepath.Join(dir, ".gitignore")
	fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600) // #nosec G304 -- the checked <uid>/ trash, O_EXCL and O_NOFOLLOW
	if errors.Is(err, fs.ErrExist) {
		fi, err := os.Lstat(p)
		if err == nil && !fi.Mode().IsRegular() {
			err = fmt.Errorf("%s is not a file", p)
		}
		return err
	}
	if err != nil {
		return err
	}
	_, err = fh.WriteString("*\n")
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(p) // the one made above: an empty one would hide nothing
	}
	return err
}

// makeDir creates p with exactly mode when it does not exist; an existing
// entry is left as it is for the checks. The mode is set through a descriptor
// opened with O_NOFOLLOW, so a symlink swapped in after mkdir is not chmodded.
func makeDir(p string, mode os.FileMode) error {
	if _, err := os.Lstat(p); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil // another process made it: the checks decide
		}
		return err
	}
	fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	return syscall.Fchmod(fd, uint32(mode.Perm())|modeBits(mode))
}

// modeBits is the sticky bit of mode in chmod(2)'s spelling (os.FileMode
// keeps it in os.ModeSticky, not in 01000).
func modeBits(mode os.FileMode) uint32 {
	var b uint32
	if mode&os.ModeSticky != 0 {
		b |= syscall.S_ISVTX
	}
	return b
}

// ownerOf is fi's owning uid, or -1.
func ownerOf(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid) //nolint:gosec // uid_t fits in int on 64-bit targets
	}
	return -1
}

// sharedTrashOK: a directory of owner with mode keeps uid's entry in it safe.
// Its owner can rename and remove any entry whatever the sticky bit says, so
// that is root or uid (#818); anyone else who may write to it needs the
// sticky bit against them.
func sharedTrashOK(owner, uid int, mode os.FileMode) bool {
	if !sharedOwnerOK(owner, uid) {
		return false
	}
	return mode.Perm()&0o022 == 0 || mode&os.ModeSticky != 0
}

func sharedOwnerOK(owner, uid int) bool { return owner == 0 || owner == uid }

// ownOK: <uid>/ is a real directory owned by the uid with mode exactly 0700.
func (v trashVolume) ownOK(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsDir() {
		return false
	}
	special := os.ModeSticky | os.ModeSetuid | os.ModeSetgid
	return ownerOf(fi) == v.uid && fi.Mode().Perm() == 0o700 && fi.Mode()&special == 0
}
