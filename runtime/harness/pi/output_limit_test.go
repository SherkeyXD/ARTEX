package pi_test

import (
	"context"
	"encoding/json"
	"iter"
	"testing"

	"github.com/SherkeyXD/ARTEX/runtime"
	"github.com/SherkeyXD/ARTEX/runtime/harness/pi"
)

type cappedProvider struct {
	tool   bool
	finish string
}

func (p cappedProvider) Stream(context.Context, runtime.CompletionRequest) iter.Seq2[runtime.LLMStreamEvent, error] {
	return func(yield func(runtime.LLMStreamEvent, error) bool) {
		if !yield(runtime.LLMStreamEvent{Type: runtime.LLMEventText, Text: "partial output"}, nil) {
			return
		}
		if p.tool {
			if !yield(runtime.LLMStreamEvent{Type: runtime.LLMEventToolCall, ToolCall: &runtime.ToolCallData{ID: "truncated", Name: "write", Arguments: json.RawMessage(`{}`)}}, nil) {
				return
			}
		}
		yield(runtime.LLMStreamEvent{Type: runtime.LLMEventFinish, FinishReason: p.finish}, nil)
	}
}

func TestOutputTokenLimitPreservesPartialResponseWithoutExecutingTools(t *testing.T) {
	for _, tool := range []bool{false, true} {
		executed := 0
		session := runtime.NewSession("session", "agent", "task")
		session.AppendMessage(runtime.NewUserMessage("work"))
		write := runtime.NewFuncTool("write", "write", nil, func(context.Context, json.RawMessage) (any, error) { executed++; return "written", nil })
		result, err := pi.NewDriver().ExecuteTurn(context.Background(), session, runtime.TurnOptions{Provider: cappedProvider{tool: tool, finish: "max_tokens"}, Tools: []runtime.Tool{write}, MaxIterations: 3}, nil, nil)
		if err != nil || result.Reason != runtime.ReasonMaxTokens || result.StopReason != runtime.StopReasonInterrupted || result.FinalText != "partial output" || executed != 0 {
			t.Fatalf("result=%+v err=%v executed=%d", result, err, executed)
		}
		if tool {
			messages := session.Messages()
			last := messages[len(messages)-1]
			if len(last.ToolResults()) != 1 || !last.ToolResults()[0].IsError {
				t.Fatal("truncated tool call not paired with failure result")
			}
		}
	}
}

func TestOrdinaryCompletionStillCompleted(t *testing.T) {
	result, err := pi.NewDriver().ExecuteTurn(context.Background(), runtime.NewSession("session", "agent", "task"), runtime.TurnOptions{Provider: cappedProvider{finish: "end_turn"}, MaxIterations: 1}, nil, nil)
	if err != nil || result.Reason != runtime.ReasonCompleted {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
