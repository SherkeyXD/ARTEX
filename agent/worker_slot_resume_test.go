package agent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/SherkeyXD/ARTEX/db"
	"github.com/SherkeyXD/ARTEX/llm"
	"github.com/SherkeyXD/ARTEX/runtime"
)

func TestWorkerResumesAcrossExecutionSlots(t *testing.T) {
	calls := 0
	provider := &behaviorProvider{complete: func(_ context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
		calls++
		want := 1
		if calls == 2 {
			want = 3
		}
		if len(req.Messages) != want {
			t.Fatalf("call %d history=%d want %d", calls, len(req.Messages), want)
		}
		if calls == 2 && req.Messages[1].Text() != "prior answer" {
			t.Fatal("previous slot's reply lost")
		}
		return behaviorMessage(llm.TextBlock("prior answer")), "stop", llm.Usage{}, nil
	}}
	worker := NewWorker(provider, "mock", t.TempDir(), 64000, 3)
	worker.SetNonStreaming(func() bool { return true })
	for _, slot := range []string{"work#1", "work#2"} {
		_, err := worker.runWorkerWithUniversalRuntime(context.Background(), slot, 1, nil, &db.Node{ID: 9}, nil, "continue", nil, "system", nil)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkerMigratesLegacySlotHistory(t *testing.T) {
	dir := t.TempDir()
	runDir := ensureRunDir(dir, 1, 9)
	session, release, err := runtime.OpenSession(context.Background(), filepath.Join(runDir, ".artex", "runtime-sessions"), WorkerSessionID(0, 9), "work#1", "1")
	if err != nil {
		t.Fatal(err)
	}
	session.AppendMessage(runtime.NewUserMessage("legacy user"), runtime.NewAssistantMessage(runtime.TextPart("legacy answer")))
	if err := session.Checkpoint(); err != nil {
		t.Fatal(err)
	}
	release()
	provider := &behaviorProvider{complete: func(_ context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
		if len(req.Messages) != 3 || req.Messages[0].Text() != "legacy user" {
			t.Fatal("legacy history not migrated")
		}
		return behaviorMessage(llm.TextBlock("new answer")), "stop", llm.Usage{}, nil
	}}
	worker := NewWorker(provider, "mock", dir, 64000, 3)
	worker.SetNonStreaming(func() bool { return true })
	if _, err := worker.runWorkerWithUniversalRuntime(context.Background(), "work#2", 1, nil, &db.Node{ID: 9}, nil, "continue", nil, "system", nil); err != nil {
		t.Fatal(err)
	}
}
