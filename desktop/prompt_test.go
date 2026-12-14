package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/chat"
)

// pngData is a real 1×1 PNG, base64.
func pngData(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// promptProject is a folder with a file, a file with a space and accents in
// its name, a folder, a symlink out and a symlink within.
func promptProject(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root, outside = filepath.Join(base, "proj"), filepath.Join(base, "outside")
	for p, body := range map[string]string{
		"proj/src/main.go":         "package main\n",
		"proj/docs/año nuevo.md":   "# hola\n",
		"outside/secret.txt":       "no",
		"proj/src/sub/deep.ts":     "x",
		"proj/node_modules/m/a.js": "x",
	} {
		full := filepath.Join(base, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	// Relative: os.Root (and so Files) refuses any absolute symlink target,
	// even one that points inside.
	if err := os.Symlink(filepath.Join("src", "main.go"), filepath.Join(root, "inner.go")); err != nil {
		t.Fatal(err)
	}
	return root, outside
}

// A prompt's blocks become ACP content: a mention a file:// link inside the
// conversation's folder, an image checked against what the agent takes.
func TestPromptContent(t *testing.T) {
	root, _ := promptProject(t)
	img := pngData(t)
	got, err := promptContent(root, chat.Capabilities{Image: true}, []PromptBlock{
		{Kind: "text", Text: "look at "},
		{Kind: "resource_link", Path: "docs/año nuevo.md"},
		{Kind: "resource_link", Path: "src", Name: "ignored"},
		{Kind: "resource_link", Path: "inner.go"}, // a symlink that stays inside
		{Kind: "image", MimeType: "image/png", Data: img},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	wantURI := "file://" + filepath.ToSlash(root) + "/docs/a%C3%B1o%20nuevo.md"
	want := `[{"type":"text","text":"look at "},` +
		`{"type":"resource_link","uri":"` + wantURI + `","name":"año nuevo.md"},` +
		`{"type":"resource_link","uri":"file://` + filepath.ToSlash(root) + `/src","name":"src"},` +
		`{"type":"resource_link","uri":"file://` + filepath.ToSlash(root) + `/inner.go","name":"inner.go"},` +
		`{"type":"image","mimeType":"image/png","data":"` + img + `"}]`
	if string(b) != want {
		t.Errorf("content =\n %s\nwant\n %s", b, want)
	}

	big := base64.StdEncoding.EncodeToString(append(mustDecode(t, img), make([]byte, maxPromptImage)...))
	for name, c := range map[string]struct {
		caps   chat.Capabilities
		blocks []PromptBlock
		want   string
	}{
		"empty":           {blocks: nil, want: "empty"},
		"traversal":       {blocks: []PromptBlock{{Kind: "resource_link", Path: "../outside/secret.txt"}}, want: "inside the folder"},
		"inner traversal": {blocks: []PromptBlock{{Kind: "resource_link", Path: "src/../../outside/secret.txt"}}, want: "inside the folder"},
		"absolute":        {blocks: []PromptBlock{{Kind: "resource_link", Path: filepath.Join(root, "src/main.go")}}, want: "inside the folder"},
		"no path":         {blocks: []PromptBlock{{Kind: "resource_link", Path: ""}}, want: "inside the folder"},
		"symlink escape":  {blocks: []PromptBlock{{Kind: "resource_link", Path: "escape/secret.txt"}}, want: "escape"},
		"symlink itself":  {blocks: []PromptBlock{{Kind: "resource_link", Path: "escape"}}, want: "escape"},
		"missing":         {blocks: []PromptBlock{{Kind: "resource_link", Path: "nope.go"}}, want: "nope.go"},
		"bad mime type":   {blocks: []PromptBlock{{Kind: "resource_link", Path: "src/main.go", MimeType: "not a type;;"}}, want: "media type"},
		"no image cap":    {blocks: []PromptBlock{{Kind: "image", MimeType: "image/png", Data: img}}, want: "does not accept images"},
		"svg":             {caps: chat.Capabilities{Image: true}, blocks: []PromptBlock{{Kind: "image", MimeType: "image/svg+xml", Data: img}}, want: "PNG, JPEG, GIF or WebP"},
		"lying mime":      {caps: chat.Capabilities{Image: true}, blocks: []PromptBlock{{Kind: "image", MimeType: "image/jpeg", Data: img}}, want: "is not image/jpeg"},
		"invalid base64":  {caps: chat.Capabilities{Image: true}, blocks: []PromptBlock{{Kind: "image", MimeType: "image/png", Data: "%%%not base64"}}, want: "base64"},
		"oversized image": {caps: chat.Capabilities{Image: true}, blocks: []PromptBlock{{Kind: "image", MimeType: "image/png", Data: big}}, want: "5 MB"},
		"too many images": {caps: chat.Capabilities{Image: true}, blocks: slices.Repeat([]PromptBlock{{Kind: "image", MimeType: "image/png", Data: img}}, maxPromptImages+1), want: "at most 4 images"},
		"too many links":  {blocks: slices.Repeat([]PromptBlock{{Kind: "resource_link", Path: "src/main.go"}}, maxPromptLinks+1), want: "at most"},
		"unknown kind":    {blocks: []PromptBlock{{Kind: "audio"}}, want: "audio"},
		"only empty text": {blocks: []PromptBlock{{Kind: "text", Text: "  "}}, want: "empty"},
	} {
		_, err := promptContent(root, c.caps, c.blocks)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error with %q", name, err, c.want)
		}
	}
	// Four images are the most, and they pass.
	if _, err := promptContent(root, chat.Capabilities{Image: true}, slices.Repeat([]PromptBlock{{Kind: "image", MimeType: "image/png", Data: img}}, maxPromptImages)); err != nil {
		t.Errorf("four images: %v", err)
	}
}

func mustDecode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The composer's @ picker: files and folders whose name holds the query (or
// whose path does, for a query with a slash), folders marked, .git and
// node_modules left out, nothing outside the added folders.
func TestFindMentions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	root, outside := promptProject(t)
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	f := &Files{projects: p}

	got, err := f.FindMentions(root, "S")
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, e := range got {
		paths[e.Path] = e.Dir
	}
	if dir, ok := paths["src"]; !ok || !dir {
		t.Errorf("FindMentions S = %+v; want the src folder, marked", got)
	}
	if dir, ok := paths["src/sub/deep.ts"]; !ok || dir {
		t.Errorf("FindMentions S = %+v; want deep.ts, a file", got)
	}
	for p := range paths {
		if strings.HasPrefix(p, "node_modules") || strings.HasPrefix(p, ".git") {
			t.Errorf("FindMentions walked into %s", p)
		}
	}
	if got, _ := f.FindMentions(root, "src/sub"); len(got) != 2 || got[0].Path != "src/sub" || got[1].Path != "src/sub/deep.ts" {
		t.Errorf("FindMentions src/sub = %+v", got)
	}
	if got, _ := f.FindMentions(root, "   "); len(got) != 0 {
		t.Errorf("an empty query = %+v", got)
	}
	if _, err := f.FindMentions(outside, "secret"); err == nil {
		t.Error("FindMentions searched a folder that was not added")
	}

	// Capped.
	for i := range maxMentions + 5 {
		if err := os.WriteFile(filepath.Join(root, "src", fmt.Sprintf("many%03d.txt", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := f.FindMentions(root, "many"); len(got) != maxMentions {
		t.Errorf("FindMentions many = %d results, want the cap %d", len(got), maxMentions)
	}
}

// The window's conversation with blocks: a mention reaches the agent as a
// file:// link inside the folder, an image only when the agent takes them,
// and the agent's commands and capabilities are there to read.
func TestChatServiceSendBlocks(t *testing.T) {
	fakeOnPath(t)
	t.Setenv("DESKTOP_FAKE_ECHO_PROMPT", "1")
	t.Setenv("DESKTOP_FAKE_COMMANDS", "1")
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c := newChatService()
	admitChat(t, c, root)
	ev := make(events, 64)
	c.emit = func(name string, data any) {
		if name == "chat" {
			ev <- data.(ChatEvent)
		}
	}
	t.Cleanup(func() { _ = c.ServiceShutdown() })

	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if o.Capabilities.Image {
		t.Errorf("opened = %+v; the agent takes no images", o.Capabilities)
	}
	if caps, err := c.Capabilities(o.ID); err != nil || caps.Image {
		t.Errorf("Capabilities = %+v, %v", caps, err)
	}
	if u := ev.next(t, "update"); !strings.Contains(string(u.Event.Update), "available_commands_update") {
		t.Errorf("first update = %s", u.Event.Update)
	}
	if cmds, err := c.Commands(o.ID); err != nil || len(cmds) != 1 || cmds[0].Name != "web" || cmds[0].Input == nil || cmds[0].Input.Hint != "query" {
		t.Errorf("Commands = %+v, %v", cmds, err)
	}

	img := pngData(t)
	if err := c.SendBlocks(o.ID, []PromptBlock{{Kind: "text", Text: "see"}, {Kind: "image", MimeType: "image/png", Data: img}}); err == nil || !strings.Contains(err.Error(), "does not accept images") {
		t.Errorf("an image to an agent without the capability: %v", err)
	}
	if err := c.SendBlocks(o.ID, []PromptBlock{{Kind: "resource_link", Path: "../x"}}); err == nil {
		t.Error("a mention outside the folder was sent")
	}
	if err := c.SendBlocks(o.ID, []PromptBlock{{Kind: "text", Text: "read "}, {Kind: "resource_link", Path: "tasks.json"}}); err != nil {
		t.Fatal(err)
	}
	u := ev.next(t, "update")
	var got struct {
		Update struct {
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if err := json.Unmarshal(u.Event.Update, &got); err != nil {
		t.Fatal(err)
	}
	var sent []map[string]string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got.Update.Content.Text, "echo: ")), &sent); err != nil {
		t.Fatalf("the agent received %q: %v", got.Update.Content.Text, err)
	}
	want := []map[string]string{
		{"type": "text", "text": "read "},
		{"type": "resource_link", "uri": "file://" + filepath.ToSlash(root) + "/tasks.json", "name": "tasks.json"},
	}
	if len(sent) != 2 || !maps.Equal(sent[0], want[0]) || !maps.Equal(sent[1], want[1]) {
		t.Errorf("the agent received %v, want %v", sent, want)
	}
	p := ev.next(t, "permission")
	if err := c.Answer(o.ID, p.Event.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "turn_end")

	// An agent that takes images gets them.
	t.Setenv("DESKTOP_FAKE_IMAGES", "1")
	o2, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if !o2.Capabilities.Image {
		t.Errorf("opened = %+v, want images", o2.Capabilities)
	}
	if err := c.SendBlocks(o2.ID, []PromptBlock{{Kind: "image", MimeType: "image/png", Data: img}}); err != nil {
		t.Fatalf("an image to an agent that takes them: %v", err)
	}
	for {
		u := ev.next(t, "update")
		if u.Session == o2.ID && strings.Contains(string(u.Event.Update), `\"type\":\"image\"`) {
			break
		}
	}

	for name, call := range map[string]func() error{
		"SendBlocks":   func() error { return c.SendBlocks("nope", []PromptBlock{{Kind: "text", Text: "x"}}) },
		"Commands":     func() error { _, err := c.Commands("nope"); return err },
		"Capabilities": func() error { _, err := c.Capabilities("nope"); return err },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "open one first") {
			t.Errorf("%s on an unknown conversation: %v", name, err)
		}
	}
}
