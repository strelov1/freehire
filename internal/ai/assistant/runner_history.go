package assistant

import (
	"context"
	"log"

	"github.com/google/uuid"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/tmc/langchaingo/llms"
)

// history rebuilds the model's conversation: the system prompt plus the most recent messages.
//
// It fetches only the tail, HistoryLimit+historyBlock rows: trim cuts at a block boundary,
// and the widest window that leaves is one block past the limit. Fetching exactly
// HistoryLimit would put the cut back on every turn.
func (r *Runner) history(ctx context.Context, sessionID uuid.UUID, system string) ([]llms.MessageContent, error) {
	stored, err := r.store.RecentTranscript(ctx, sessionID, r.cfg.HistoryLimit+historyBlock)
	if err != nil {
		return nil, err
	}
	msgs, err := Conversation(trim(stored, r.cfg.HistoryLimit))
	if err != nil {
		return nil, err
	}
	out := make([]llms.MessageContent, 0, len(msgs)+1)
	if system != "" {
		out = append(out, llms.TextParts(llms.ChatMessageTypeSystem, system))
	}
	return append(out, msgs...), nil
}

// trim keeps roughly the most recent limit messages, cutting at a block boundary so the
// replayed prefix survives the provider's prompt cache (see historyBlock). closeDanglingToolCalls
// then drops tool results whose call was cut away (providers reject orphans) and closes any
// tool_use with no tool_result (Bedrock rejects the next turn otherwise).
//
// The caller must pass limit+historyBlock messages, else the cut is a no-op.
func trim(msgs []Message, limit int) []Message {
	if limit > 0 && len(msgs) > 0 {
		anchor := blockAnchor(int(msgs[len(msgs)-1].Seq), limit)
		cut := 0
		for cut < len(msgs) && int(msgs[cut].Seq) < anchor {
			cut++
		}
		msgs = msgs[cut:]
	}
	return closeDanglingToolCalls(msgs)
}

// blockAnchor is the oldest seq the replayed window keeps: the start of the newest `limit`
// messages rounded DOWN to a multiple of the block, so it stands still while newest
// advances.
//
// A session shorter than the window answers 0, which keeps everything.
func blockAnchor(newestSeq, limit int) int {
	block := historyBlockFor(limit)
	anchor := ((newestSeq - limit + 1) / block) * block
	if anchor < 0 {
		return 0
	}
	return anchor
}

// historyBlockFor is the block for a window: a third of it, capped at historyBlock. It is
// proportional so the overshoot stays a fraction of the window at any limit; at a limit of
// 3 or less it is 1.
func historyBlockFor(limit int) int {
	block := limit / 3
	if block > historyBlock {
		return historyBlock
	}
	if block < 1 {
		return 1
	}
	return block
}

// closeDanglingToolCalls inserts synthetic error tool results for any assistant tool_use not
// followed by its tool_result, keeping replay provider-legal after an interrupted turn.
func closeDanglingToolCalls(msgs []Message) []Message {
	if len(msgs) == 0 {
		return msgs
	}
	out := make([]Message, 0, len(msgs)+4)
	for i := 0; i < len(msgs); i++ {
		msg := msgs[i]
		if msg.Role == RoleTool {
			continue
		}
		if msg.Role == RoleAssistant {
			var content assistantContent
			if json.Unmarshal(msg.Content, &content) == nil && content.Text == "" && len(content.ToolCalls) == 0 {
				continue
			}
		}
		out = append(out, msg)
		if msg.Role != RoleAssistant {
			continue
		}
		calls := assistantToolCalls(msg)
		if len(calls) == 0 {
			continue
		}
		answered := make(map[string]struct{}, len(calls))
		j := i + 1
		for j < len(msgs) && msgs[j].Role == RoleTool {
			id := toolResultCallID(msgs[j])
			for _, call := range calls {
				if call.ID == id && id != "" {
					if _, duplicate := answered[id]; !duplicate {
						answered[id] = struct{}{}
						out = append(out, msgs[j])
					}
					break
				}
			}
			j++
		}
		for _, call := range calls {
			if _, ok := answered[call.ID]; ok || call.ID == "" {
				continue
			}
			if syn := syntheticToolError(call); syn.Role != "" {
				out = append(out, syn)
			}
		}
		i = j - 1
	}
	return out
}

func assistantToolCalls(msg Message) []toolCall {
	var c assistantContent
	if err := json.Unmarshal(msg.Content, &c); err != nil {
		return nil
	}
	return c.ToolCalls
}

func toolResultCallID(msg Message) string {
	var c toolResultContent
	if err := json.Unmarshal(msg.Content, &c); err != nil {
		return ""
	}
	return c.ToolCallID
}

func syntheticToolError(call toolCall) Message {
	msg, err := EncodeToolResult(call.ID, call.Name,
		`{"error":"previous turn interrupted before this tool result was recorded; retry if still needed"}`)
	if err != nil {
		log.Printf("assistant: encode synthetic tool result for %s: %v", call.ID, err)
		return Message{}
	}
	return msg
}
