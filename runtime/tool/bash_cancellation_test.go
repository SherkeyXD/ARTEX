//go:build !windows

package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBashDeadlineCancelsProcessGroupAndPreservesOutput(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	result, err := BashTool().Call(ctx, json.RawMessage(`{"command":"printf 'partial output'; sleep 5 & wait"}`), nil)
	if err != nil || !result.IsError || !strings.Contains(result.Flatten(), "partial output") {
		t.Fatalf("cancelled Bash result=%+v err=%v", result, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("100ms deadline returned after %v", elapsed)
	}
}

func TestBashManualCancellationStopsChildSideEffects(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := BashTool().Execute(WithToolContext(ctx, &ToolContext{WorkingDir: dir}), json.RawMessage(`{"command":"printf ready > started; (sleep 0.6; printf survived > leaked) & wait"}`))
		done <- err
	}()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		select {
		case <-deadline.C:
			t.Fatal("Bash did not start")
		case <-ticker.C:
		}
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled command returned success")
		}
	case <-time.After(time.Second):
		t.Fatal("Bash cancellation did not return promptly")
	}
	// A child left alive would write this marker after the parent was cancelled.
	select {
	case <-time.After(700 * time.Millisecond):
	}
	if _, err := os.Stat(filepath.Join(dir, "leaked")); !os.IsNotExist(err) {
		t.Fatalf("cancelled child performed side effects: %v", err)
	}
}

func TestBashAlreadyCancelledDoesNotStart(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := BashTool().Call(ctx, json.RawMessage(`{"command":"printf started > marker"}`), &ToolContext{WorkingDir: dir})
	if err != nil || !result.IsError {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker")); !os.IsNotExist(err) {
		t.Fatal("cancelled Bash was started")
	}
}
