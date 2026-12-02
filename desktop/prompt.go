package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
)

// PromptBlock is one part of a message the window sends: Kind "text" (Text),
// "resource_link" (Path: a file or folder relative to the conversation's
// folder, an @-mention) or "image" (MimeType, Data in base64). The window
// never names an absolute path or a URI: the Go side makes the file:// link.
type PromptBlock struct {
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Path     string `json:"path,omitempty"`
	Name     string `json:"name,omitempty"`     // ignored: a mention is named by its path
	MimeType string `json:"mimeType,omitempty"` // an image's; a mention's, optional
	Data     string `json:"data,omitempty"`
}

// The limits on one message's attachments.
const (
	maxPromptImage  = 5 << 20 // bytes, decoded, per image
	maxPromptImages = 4
	maxPromptLinks  = 50
)

// promptImageTypes are the images a message may carry.
var promptImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// promptContent turns the window's blocks into ACP content for a
// conversation in dir whose agent has caps. A mention must name a file or
// folder inside dir: no "..", no absolute path, no symlink that leads out
// (os.Root refuses those). An image must be one of the four types, its data
// that type indeed, at most 5 MB, at most 4 per message, and the agent must
// have said it takes images.
func promptContent(dir string, caps chat.Capabilities, blocks []PromptBlock) ([]acp.ContentBlock, error) {
	var out []acp.ContentBlock
	var images, links int
	substance := false
	var root *os.Root
	defer func() {
		if root != nil {
			_ = root.Close()
		}
	}()
	for _, b := range blocks {
		switch b.Kind {
		case "text":
			if b.Text == "" {
				continue
			}
			if strings.TrimSpace(b.Text) != "" {
				substance = true
			}
			out = append(out, acp.TextBlock(b.Text))
		case "resource_link":
			if links++; links > maxPromptLinks {
				return nil, fmt.Errorf("a message takes at most %d mentions", maxPromptLinks)
			}
			rel := filepath.ToSlash(b.Path)
			if rel == "" || strings.ContainsRune(rel, 0) || path.IsAbs(rel) || filepath.IsAbs(b.Path) || !filepath.IsLocal(filepath.FromSlash(rel)) {
				return nil, fmt.Errorf("@%s: a mention must be a path inside the folder", b.Path)
			}
			rel = path.Clean(rel)
			if rel == "." {
				return nil, fmt.Errorf("@%s: a mention must be a path inside the folder", b.Path)
			}
			if b.MimeType != "" {
				if _, _, err := mime.ParseMediaType(b.MimeType); err != nil {
					return nil, fmt.Errorf("@%s: %q is not a media type", rel, b.MimeType)
				}
			}
			if root == nil {
				r, err := os.OpenRoot(dir)
				if err != nil {
					return nil, err
				}
				root = r
			}
			if _, err := root.Stat(rel); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil, fmt.Errorf("@%s: no such file or folder", rel)
				}
				return nil, fmt.Errorf("@%s: %w", rel, err)
			}
			uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, filepath.FromSlash(rel)))}).String()
			out = append(out, acp.ResourceLinkBlock(uri, path.Base(rel), b.MimeType))
			substance = true
		case "image":
			if !caps.Image {
				return nil, errors.New("this agent does not accept images")
			}
			if images++; images > maxPromptImages {
				return nil, fmt.Errorf("a message takes at most %d images", maxPromptImages)
			}
			if !promptImageTypes[b.MimeType] {
				return nil, fmt.Errorf("%s: images must be PNG, JPEG, GIF or WebP", b.MimeType)
			}
			if len(b.Data) > base64.StdEncoding.EncodedLen(maxPromptImage) {
				return nil, errors.New("an image is larger than 5 MB")
			}
			raw, err := base64.StdEncoding.Strict().DecodeString(b.Data)
			if err != nil {
				return nil, fmt.Errorf("an image's data is not valid base64: %w", err)
			}
			if len(raw) > maxPromptImage {
				return nil, errors.New("an image is larger than 5 MB")
			}
			if got := http.DetectContentType(raw); got != b.MimeType {
				return nil, fmt.Errorf("an image's data is not %s (it looks like %s)", b.MimeType, got)
			}
			out = append(out, acp.ImageBlock(b.MimeType, b.Data))
			substance = true
		default:
			return nil, fmt.Errorf("a message cannot carry %q content", b.Kind)
		}
	}
	if !substance {
		return nil, errors.New("an empty message")
	}
	return out, nil
}

// SendBlocks starts a turn with blocks: text, @-mentions and images (see
// PromptBlock). Send is the same with one text block.
func (c *ChatService) SendBlocks(id string, blocks []PromptBlock) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	content, err := promptContent(s.dir, s.Capabilities(), blocks)
	if err != nil {
		return err
	}
	return s.Session.SendBlocks(content)
}

// Commands is the agent's latest slash-command list: empty when it sent
// none. A command runs as a message starting with "/name".
func (c *ChatService) Commands(id string) ([]acp.AvailableCommand, error) {
	s, err := c.session(id)
	if err != nil {
		return nil, err
	}
	return s.Session.Commands(), nil
}

// Capabilities is what the agent accepts in a message (images…).
func (c *ChatService) Capabilities(id string) (chat.Capabilities, error) {
	s, err := c.session(id)
	if err != nil {
		return chat.Capabilities{}, err
	}
	return s.Session.Capabilities(), nil
}

// maxMentions is how many matches FindMentions returns.
const maxMentions = 50

// FindMentions is bound: the files and folders below root to @-mention for
// query, in walk order, up to 50: those whose name contains it, ignoring case,
// or, for a query with a slash, whose path does. .git and node_modules are
// skipped, as Find skips them.
func (f *Files) FindMentions(root, query string) ([]Entry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	r, err := f.open(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	byPath := strings.Contains(q, "/")
	var out []Entry
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if d.IsDir() && skipFind[d.Name()] {
			return fs.SkipDir
		}
		hay := strings.ToLower(d.Name())
		if byPath {
			hay = strings.ToLower(p)
		}
		if strings.Contains(hay, q) {
			out = append(out, Entry{Name: d.Name(), Path: p, Dir: d.IsDir()})
			if len(out) >= maxMentions {
				return fs.SkipAll
			}
		}
		return nil
	})
	return out, err
}
