package judge

import "testing"

// The window writes an older server's commands from the folder and the
// destinations, and takes everything else from that server.
func TestOlderServerWindowState(t *testing.T) {
	s := OlderServerWindowState("/srv/demo")
	if !s.Server || s.Supported || s.Folder != "/srv/demo" || len(s.Destinations) != len(Destinations()) || len(s.Destinations) == 0 {
		t.Errorf("state = %+v", s)
	}
	if s.Destination != "" || s.Model != "" || s.Origin != "" || s.On || s.Approved || s.Suggested || len(s.Keys) != 0 {
		t.Errorf("says something of the folder that was not read: %+v", s)
	}
}
