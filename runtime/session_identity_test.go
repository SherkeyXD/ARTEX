package runtime

import (
	"context"
	"testing"
)

func TestLegacySlotMigrationRejectsDivergentHistories(t *testing.T) {
	dir := t.TempDir()
	for _, slot := range []string{"work#1", "work#2"} {
		session, release, err := OpenSession(context.Background(), dir, "intent", slot, "task")
		if err != nil {
			t.Fatal(err)
		}
		session.AppendMessage(NewUserMessage(slot))
		if err := session.Checkpoint(); err != nil {
			t.Fatal(err)
		}
		release()
	}
	_, release, err := OpenSession(context.Background(), dir, "intent", "worker", "task", "work#")
	if err == nil {
		release()
		t.Fatal("divergent legacy histories silently selected")
	}
}
