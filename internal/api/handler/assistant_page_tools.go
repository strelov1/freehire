package handler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/platform/json"
)

// pageSnapshot is what the extension reports about the candidate's current tab. The extension trims
// the text, so the snapshot enters the conversation as-is.
type pageSnapshot struct {
	URL      string `json:"url"`
	Title    string `json:"title"`
	Headline string `json:"headline"`
	Text     string `json:"text"`
}

// noBrowserAttached is what the model is told when the call reaches no browser (the ordinary case,
// not a fault). It names the remedy because the model is the only way to get the user to fix it.
const noBrowserAttached = "no browser is attached: the freehire side panel has to be open on the page you mean, in this browser"

// readCurrentPageTimeout bounds one read. This tool waits on a browser we do not control, and the relay
// answers by itself only when NO extension is attached: a panel that goes away mid-call would wait
// forever, since `Caller.Close` sits in a defer that cannot run until the call returns. A var so a test
// can prove the timeout fires without spending it.
var readCurrentPageTimeout = 15 * time.Second

// readCurrentPageTool lets the agent see the page the caller's browser is showing. It attaches to that
// user's browser-tool channel as an in-process harness for one call, as the agentic autofill does; the
// channel is keyed by the id the auth middleware resolved, so another user's browser is unreachable.
func (h *assistantHandlers) readCurrentPageTool() assistant.Tool {
	return assistant.Tool{
		Name: "read_current_page",
		Description: "Read the page the user is currently looking at in their browser: its url, " +
			"title, headline and visible text. Call it whenever the user refers to what is in " +
			"front of them (\"this role\", \"this company\", \"here\"), and again after they may " +
			"have navigated — it reports what the tab shows now. It works on any site, not only " +
			"on vacancies freehire already has.",
		Schema: assistant.EmptySchema,
		Run: func(ctx context.Context, userID int64, _ json.RawMessage) (any, error) {
			if h.browserTools == nil {
				return nil, errors.New(noBrowserAttached)
			}
			caller := h.browserTools.NewCaller(userID)
			defer caller.Close()

			callCtx, cancel := context.WithTimeout(ctx, readCurrentPageTimeout)
			defer cancel()

			raw, err := caller.Call(callCtx, "read_page", nil)
			if err != nil {
				// Nothing attached: the panel is shut, so say to open it. Attached but silent: it is already open,
				// and telling the user to open it would send them in circles.
				if callCtx.Err() != nil {
					return nil, fmt.Errorf("the browser did not answer in %s — the page may still be loading, or the panel lost its connection; ask the user to reload the page and try again", readCurrentPageTimeout)
				}
				return nil, fmt.Errorf("%w — %s", err, noBrowserAttached)
			}

			var snap pageSnapshot
			if err := json.Unmarshal(raw, &snap); err != nil {
				return nil, fmt.Errorf("the browser answered with something that is not a page: %w", err)
			}
			return snap, nil
		},
	}
}
