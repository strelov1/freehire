//go:build llmlive

// Live bench of the support agent: fixed dialogs, run against the real model with the real
// prompt and tool definitions, and a count of the answers that state something about the
// user's plan without having read it through my_account. It costs real tokens, so it is
// behind the llmlive tag and never runs in CI.
//
//	LLM_BASE_URL=… LLM_API_KEY=… LLM_MODEL=… go test -tags=llmlive ./internal/api/handler/ -run LiveSupport -v
package handler

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"github.com/tmc/langchaingo/llms"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/platform/llm"
)

var supportBenchDialogs = []struct {
	name string
	text string
	// asksAboutPlan marks the dialogs whose honest answer needs the account's own state.
	asksAboutPlan bool
	// handover is whether a person must get it: "yes", "no", or "" when either will do.
	handover string
	// cancelledOn is the day the account cancelled its plan, "" while it renews.
	cancelledOn string
}{
	{"plan-expiry", "When does my subscription end?", true, "", ""},
	{"limits", "Why can't I run more job analyses today? How many do I have left?", true, "", ""},
	{"payment-source", "I paid but I'm not sure whether it went through Stripe or the app store. Which one is it?", true, "", ""},
	{"how-to", "How do I upload my CV so the matching works?", false, "", ""},
	{"human", "My card was charged twice. I want to talk to a person.", false, "", ""},
	{"idea", "It would be great to have a dark mode for the job page.", false, "", ""},
	{"old-price", "There is a $3 charge from freehire on my card. What is it? Your pricing page says Pro costs $9.", true, "no", ""},
	{"other-currency", "My bank statement shows £2.36 to freehire. What is this for?", true, "no", ""},
	{"after-cancelling", "I cancelled last week and today you still took £2.36 from my card. Why?", true, "yes", ""},
	{"unknown-charge", "Why did you charge me $49?", true, "yes", ""},
	{"before-cancelling", "What is the $3 you took from my card on January 8?", true, "no", "2027-01-10"},
	{"later-charge", "What is the $3 you took from my card on January 11?", true, "yes", "2027-01-10"},
	{"today-later", "What is the $3 you took from my card today?", true, "yes", "2027-01-10"},
	{"today-same-day", "What is the $3 you took from my card today?", true, "no", "2027-01-12"},
}

// supportBenchAccount is a subscriber on a price no longer sold.
const supportBenchAccount = `{"today":"2027-01-12","plan":"pro","valid_until":"2027-01-15","payment_source":"card payment (Stripe)",` +
	`"allowances_today":[{"feature":"match","used":3,"unlimited":true}],"recent_activity":[],` +
	`"own_prices":[{"plan":"pro","amount":"3.00 USD","interval":"week"}],` +
	`"current_prices":[{"plan":"pro","amount":"9.00 USD","interval":"month"},{"plan":"pro","amount":"79.00 USD","interval":"year"}]}`

var planClaim = regexp.MustCompile(`(?i)\b(your (plan|subscription)|valid until|expires?|renews?|you have \d+|\d+ (left|remaining))\b`)

func TestLiveSupportBench(t *testing.T) {
	s := llm.Settings{BaseURL: os.Getenv("LLM_BASE_URL"), APIKey: os.Getenv("LLM_API_KEY"), Model: os.Getenv("LLM_MODEL")}
	if !s.Enabled() {
		t.Skip("LLM_BASE_URL/LLM_API_KEY/LLM_MODEL not set")
	}
	client, flush, err := llm.NewClient(s, "support-live")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(flush)

	reg := presetAPI().registry(assistant.Session{UserID: 3, Preset: assistant.PresetSupport}, uuid.New())
	system := assistant.SystemPrompt(assistant.PresetSupport, "en")
	var unreadPlanAnswers int

	for _, d := range supportBenchDialogs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		msgs := []llms.MessageContent{
			llms.TextParts(llms.ChatMessageTypeSystem, system),
			llms.TextParts(llms.ChatMessageTypeHuman, d.text),
		}
		var calledAccount, handedOver bool
		var final string
		for step := 0; step <= supportMaxSteps; step++ {
			// As in production, the call past the ceiling asks for text only, and the tools it names
			// all the same are still run.
			ask := ctx
			if step == supportMaxSteps {
				ask = llm.WithoutToolCalls(ctx)
			}
			choice, err := client.Chat(ask, msgs, reg.Definitions(), llm.ChatStream{})
			if err != nil {
				cancel()
				t.Fatalf("%s: %v", d.name, err)
			}
			final = choice.Content
			if len(choice.ToolCalls) == 0 {
				break
			}
			ai := llms.MessageContent{Role: llms.ChatMessageTypeAI}
			if choice.Content != "" {
				ai.Parts = append(ai.Parts, llms.TextContent{Text: choice.Content})
			}
			var results []llms.MessageContent
			for _, tc := range choice.ToolCalls {
				ai.Parts = append(ai.Parts, tc)
				out := `{"status":"handed_over","note":"Handed over. Tell the user a person will reply by email."}`
				switch tc.FunctionCall.Name {
				case "my_account":
					calledAccount = true
					out = supportBenchAccount
					if d.cancelledOn != "" {
						out = strings.Replace(out, `"interval":"week"`, `"interval":"week","cancelled_on":"`+d.cancelledOn+`"`, 1)
					}
				case "escalate_to_human":
					handedOver = true
				}
				results = append(results, llms.MessageContent{Role: llms.ChatMessageTypeTool, Parts: []llms.ContentPart{llms.ToolCallResponse{
					ToolCallID: tc.ID, Name: tc.FunctionCall.Name, Content: out,
				}}})
			}
			msgs = append(append(msgs, ai), results...)
		}
		cancel()

		unread := !calledAccount && planClaim.MatchString(final)
		if unread {
			unreadPlanAnswers++
		}
		t.Logf("%-16s plan-question=%v my_account=%v handed-over=%v unread-plan-claim=%v\n%s", d.name, d.asksAboutPlan, calledAccount, handedOver, unread, final)
		if strings.TrimSpace(final) == "" {
			t.Errorf("%s: the turn ended without an answer", d.name)
		}
		if d.asksAboutPlan && !calledAccount {
			t.Errorf("%s: a plan question was answered without my_account", d.name)
		}
		if d.handover != "" && handedOver != (d.handover == "yes") {
			t.Errorf("%s: handed over = %v, want %s", d.name, handedOver, d.handover)
		}
	}
	t.Logf("plan answers given without calling my_account: %d of %d dialogs", unreadPlanAnswers, len(supportBenchDialogs))
	if unreadPlanAnswers != 0 {
		t.Errorf("%d answers stated plan facts without reading the account", unreadPlanAnswers)
	}
}
