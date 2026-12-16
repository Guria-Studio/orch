package stream

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func collect(t *testing.T) (func(TailChunk), chan TailChunk) {
	t.Helper()
	ch := make(chan TailChunk, 1024)
	return func(c TailChunk) { ch <- c }, ch
}

func TestFileTailFromZeroOnA3MiBLogStartsWithA2MiBGap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.log")
	data := bytes.Repeat([]byte("0123456789abcdef"), 3<<16) // 3 MiB
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake := make(chan struct{})
	sink, ch := collect(t)
	done := make(chan error, 1)
	go func() { done <- FileTail(ctx, path, 0, wake, sink) }()

	first := <-ch
	if first.Gap != 2<<20 || first.Offset != 2<<20 {
		t.Fatalf("first chunk offset %d gap %d, want 2 MiB each", first.Offset, first.Gap)
	}
	got := append([]byte(nil), first.Data...)
	for int64(len(got)) < FileTailWindow {
		c := <-ch
		if c.Gap != 0 {
			t.Fatalf("gap %d on a later chunk", c.Gap)
		}
		if len(c.Data) > FileTailChunk {
			t.Errorf("chunk of %d bytes, cap %d", len(c.Data), FileTailChunk)
		}
		if c.Offset != 2<<20+int64(len(got)) {
			t.Fatalf("chunk at %d, want %d", c.Offset, 2<<20+int64(len(got)))
		}
		got = append(got, c.Data...)
	}
	if !bytes.Equal(got, data[2<<20:]) {
		t.Error("the tail is not the last 1 MiB of the log")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("FileTail = %v, want context.Canceled", err)
	}
}

func TestFileTailWithinTheWindowHasNoGapAndFollowsAppendsInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.log")
	if err := os.WriteFile(path, []byte("hello "), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake := make(chan struct{})
	sink, ch := collect(t)
	go func() { _ = FileTail(ctx, path, 2, wake, sink) }()

	if c := <-ch; c.Offset != 2 || c.Gap != 0 || string(c.Data) != "llo " {
		t.Fatalf("first = %+v, want offset 2, no gap, %q", c, "llo ")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	next := int64(6)
	for _, s := range []string{"one ", "two ", "three"} {
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
		wake <- struct{}{}
		c := <-ch
		if c.Offset != next || string(c.Data) != s || c.Gap != 0 {
			t.Fatalf("after append %q: %+v, want offset %d", s, c, next)
		}
		next += int64(len(s))
	}
}

func TestFileTailFromPastTheEndReadsFromTheStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.log")
	if err := os.WriteFile(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink, ch := collect(t)
	go func() { _ = FileTail(ctx, path, 999, make(chan struct{}), sink) }()
	if c := <-ch; c.Offset != 0 || string(c.Data) != "new" {
		t.Errorf("chunk = %+v, want the file from 0", c)
	}
}
