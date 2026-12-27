package judge

// What the app's window shows of the judge for one project folder, and gives
// back to approve: the same on this Mac and on a server, where it travels over
// the workspace wire. No value here holds a key.

// WindowState is what Settings > Judge shows for one folder.
type WindowState struct {
	Server    bool   `json:"server"`
	Supported bool   `json:"supported"`
	Folder    string `json:"folder"`
	Origin    string `json:"origin"`
	// Destination and Model are the person's choice, else the project's
	// suggestion (Suggested), else "".
	Destination string `json:"destination"`
	Model       string `json:"model"`
	On          bool   `json:"on"`
	Suggested   bool   `json:"suggested"`
	// Approved: this destination, model and address are approved.
	Approved bool `json:"approved"`
	// Keys says which destinations have a key saved.
	Keys         map[string]bool   `json:"keys"`
	Destinations []DestinationInfo `json:"destinations"`
}

// WindowShown is what an approval holds for, as the window showed it.
type WindowShown struct {
	Folder      string `json:"folder"`
	Origin      string `json:"origin"`
	Destination string `json:"destination"`
	Model       string `json:"model"`
	Address     string `json:"address"`
}

// WindowApproval is an approval's answer. Changed: what was shown is not what
// is there now, so nothing was written.
type WindowApproval struct {
	State   WindowState `json:"state"`
	Changed bool        `json:"changed"`
}

// OlderServerWindowState is what is shown of a folder on a server whose orch
// cannot be set up from here: where it is and the destinations, to write the
// commands run there.
func OlderServerWindowState(folder string) WindowState {
	s := EmptyWindowState()
	s.Server, s.Supported, s.Folder = true, false, folder
	return s
}

// EmptyWindowState has the destinations and nothing of any folder.
func EmptyWindowState() WindowState {
	return WindowState{Supported: true, Keys: map[string]bool{}, Destinations: Destinations()}
}
