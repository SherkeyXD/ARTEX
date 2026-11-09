package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/SherkeyXD/ARTEX/db"
	"github.com/SherkeyXD/ARTEX/llm"
	"github.com/SherkeyXD/ARTEX/runtime"
)

func TestNonStreamingOutputLimitNotMarkedCompleted(t *testing.T) {
	provider := &behaviorProvider{complete: func(context.Context, llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
		return behaviorMessage(llm.TextBlock("partial")), "max_tokens", llm.Usage{OutputTokens: 8}, nil
	}}
	var rows []db.Activity
	text, reason, err := RunUniversalAgent(context.Background(), UniversalAgentOptions{AgentKey: "chat", Provider: provider, Ephemeral: true, NonStreaming: true, Input: "work", MaxTurns: 3, Emit: func(row db.Activity) { rows = append(rows, row) }})
	if err != nil || reason != runtime.ReasonMaxTokens || text != "partial" {
		t.Fatalf("text=%q reason=%s err=%v", text, reason, err)
	}
	last := rows[len(rows)-1]
	if last.Kind != "result" || !strings.Contains(string(last.Metadata), "max_tokens") || last.OutputTokens == nil || *last.OutputTokens != 8 {
		t.Fatalf("terminal metadata=%+v", last)
	}
}
