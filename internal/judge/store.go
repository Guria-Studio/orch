package judge

// The personal file, ~/.orch/judge.json: each destination's key and, for the
// two that have one, its address. It is the person's, mode 0600; no project
// holds any of it and no environment variable is read.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"net/url"
	"strings"
	"unicode"

	"github.com/Guria-Studio/orch/internal/approvals"
)

const maxKey = 512

// Access is where one destination is and the key for it.
type Access struct {
	// URL is the address as given; Endpoint is what is asked.
	URL string
	Key Key
}

// Person is the personal file as read. What orch does not know of it is kept.
type Person struct{ raw map[string]any }

// entry is destination's object in the file.
func (p Person) entry(destination string) map[string]any {
	e, _ := p.raw[destination].(map[string]any)
	return e
}

// Access is where destination is asked and with which key; a zero Access for a
// destination orch does not know.
func (p Person) Access(destination string) Access {
	info, ok := Info(destination)
	if !ok {
		return Access{}
	}
	e := p.entry(destination)
	key, _ := e["key"].(string)
	address := info.Address
	if info.Editable {
		if own, _ := e["url"].(string); own != "" {
			address = own
		}
	}
	return Access{URL: address, Key: Key(key)}
}

// Load reads the file at path. No file is no key and no error; one somebody
// else could have written or read is refused. No error holds what is in it.
func Load(path string) (Person, error) {
	data, err := approvals.ReadPrivate(path, 0o077)
	if errors.Is(err, fs.ErrNotExist) {
		return Person{}, nil
	}
	if err != nil {
		return Person{}, err
	}
	var raw map[string]any
	if json.Unmarshal(data, &raw) != nil {
		return Person{}, fmt.Errorf("%s cannot be read: it is not JSON", approvals.Printable(path))
	}
	return Person{raw}, nil
}

// edit changes the file and writes it in one rename, 0600.
func edit(path string, change func(map[string]any) error) error {
	return approvals.Replace(path, func() ([]byte, error) {
		p, err := Load(path)
		if err != nil {
			return nil, err
		}
		if p.raw == nil {
			p.raw = map[string]any{}
		}
		if err := change(p.raw); err != nil {
			return nil, err
		}
		return json.MarshalIndent(p.raw, "", "  ")
	})
}

// editDestination changes destination's object.
func editDestination(path, destination string, change func(map[string]any)) error {
	if _, ok := Info(destination); !ok {
		return fmt.Errorf("%q is not a destination: openrouter, typesafe, own or 9router", destination)
	}
	return edit(path, func(raw map[string]any) error {
		e, _ := raw[destination].(map[string]any)
		if e == nil {
			e = map[string]any{}
		}
		change(e)
		raw[destination] = e
		return nil
	})
}

// SetKey writes destination's key. No error holds it.
func SetKey(path, destination, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	return editDestination(path, destination, func(e map[string]any) { e["key"] = key })
}

func checkKey(key string) error {
	if key == "" || len(key) > maxKey || strings.IndexFunc(key, func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsPrint(r) || r == ' ' }) >= 0 {
		return errors.New("that is not a key: it is one word of printable characters")
	}
	return nil
}

// AddressChanged refuses a key or a test meant for an address that is no
// longer the destination's.
type AddressChanged struct {
	// Address is the one there now, safe to show.
	Address string
}

func (e *AddressChanged) Error() string {
	return "the address of that destination changed, it is now " + e.Address + ": nothing was saved or sent"
}

// SetKeyAt is SetKey for the address the person was shown.
func SetKeyAt(path, destination, key, address string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if _, ok := Info(destination); !ok {
		return errors.New("that is not a destination")
	}
	// Compared under the lock the address is written under.
	return edit(path, func(raw map[string]any) error {
		p := Person{raw}
		if now := p.Access(destination).URL; now != address {
			return &AddressChanged{Address: approvals.Printable(now)}
		}
		e := p.entry(destination)
		if e == nil {
			e = map[string]any{}
		}
		e["key"] = key
		raw[destination] = e
		return nil
	})
}

// RemoveKey removes destination's key.
func RemoveKey(path, destination string) error {
	return editDestination(path, destination, func(e map[string]any) { delete(e, "key") })
}

// SetAddress writes the address of own or 9router. A different one drops the
// key, which was for the old address, and every approval of the destination.
// The approvals are found here, so that no caller reaches them unguarded.
func SetAddress(path, destination, address string) error {
	if info, _ := Info(destination); !info.Editable {
		return fmt.Errorf("the address of %q is fixed", destination)
	}
	if err := CheckAddress(address); err != nil {
		return err
	}
	approved, err := approvalsPath()
	if err != nil {
		return err
	}
	changed := false
	err = editDestination(path, destination, func(e map[string]any) {
		old := Person{map[string]any{destination: e}}.Access(destination).URL
		if changed = old != address; changed {
			delete(e, "key")
		}
		e["url"] = address
	})
	if err != nil || !changed {
		return err
	}
	return approvals.DropJudge(approved, destination)
}

// CheckAddress refuses an address code or a key must not be sent to: it is
// https, or http on this machine or a private network, and holds no user,
// query or fragment. The error does not repeat it.
func CheckAddress(address string) error {
	refused := errors.New("the address is https://…, or http:// on this machine or a private network, with no user, query or fragment")
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		u.Hostname() == "" || approvals.Printable(address) != address || strings.Contains(address, " ") {
		return refused
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if local(u.Hostname()) {
			return nil
		}
	}
	return refused
}

// sharedSpace is 100.64.0.0/10, what a tailnet uses.
var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

// local reports whether host is this machine or a private network's.
func local(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.IsLoopback() || ip.IsPrivate() || sharedSpace.Contains(ip))
}

// Endpoint is the URL asked at address: a base gets /v1/systemone, without
// doubling what it already has of it. "" for no address.
func Endpoint(address string) string {
	a := strings.TrimRight(address, "/")
	switch {
	case a == "" || strings.HasSuffix(a, "/systemone") || strings.HasSuffix(a, "/decisions"):
		return a
	case strings.HasSuffix(a, "/v1"):
		return a + "/systemone"
	}
	return a + "/v1/systemone"
}
