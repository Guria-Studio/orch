package appupdate

// minFree is what a download needs free at the least.
const minFree int64 = 800 << 20

// NeedBytes is the free space an archive of size bytes needs, on the app's
// volume and on the config folder's.
func NeedBytes(size int64) int64 { return max(minFree, 4*size+500<<20) }
