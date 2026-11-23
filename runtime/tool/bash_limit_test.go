package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestLimitedOutputBufferTruncatesWithoutBlocking(t *testing.T) {
	buf := &limitedOutputBuffer{maxBytes: 10}
	n, err := buf.Write([]byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("unexpected write error: %v", err)
	}
	if n != 16 {
		t.Fatalf("Write returned %d, want 16 so writer never blocks", n)
	}
	n2, err := buf.Write([]byte("more"))
	if err != nil || n2 != 4 {
		t.Fatalf("second write returned (%d, %v), want (4, nil)", n2, err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "0123456789") || !strings.Contains(got, "output truncated") {
		t.Fatalf("unexpected truncated output: %q", got)
	}
}

func TestLimitedOutputBufferExactFitNotTruncated(t *testing.T) {
	buf := &limitedOutputBuffer{maxBytes: 5}
	if _, err := buf.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "hello" {
		t.Fatalf("got %q, want %q", got, "hello")
	}
}

func TestBashToolBoundsLargeOutput(t *testing.T) {
	b := BashTool()
	// Emit slightly more than maxBashOutputBytes via python3/head if available,
	// or a fast dd/yes pipeline; skip if bash isn't available.
	payloadBytes := maxBashOutputBytes + 64*1024
	cmd := fmt.Sprintf("head -c %d /dev/zero | tr '\\0' 'A'", payloadBytes)
	raw, _ := json.Marshal(map[string]string{"command": cmd})
	res, err := b.Call(context.Background(), raw, nil)
	if err != nil {
		t.Fatalf("BashTool execute error: %v", err)
	}
	out := res.Flatten()
	if !strings.Contains(out, "output truncated") {
		t.Fatalf("expected truncation marker for %d-byte output (got len=%d)", payloadBytes, len(out))
	}
	if len(out) > maxBashOutputBytes+128 {
		t.Fatalf("output exceeded cap: len=%d", len(out))
	}
}
