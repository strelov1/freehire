package atsapply

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/browseruse"
)

// EmailCodeSource reads the security code an ATS emails to the applicant, straight from the
// candidate's own mailbox. Implemented by gmailsync.SecurityCodes; nil on the executor means
// no candidate's mailbox is reachable and a code prompt parks as it always has.
type EmailCodeSource interface {
	// Connected reports whether the candidate's mailbox can be read right now.
	Connected(ctx context.Context, userID int64) bool
	// Find returns the newest code received at or after since; ok=false when none yet.
	Find(ctx context.Context, userID int64, since time.Time) (code string, ok bool, err error)
}

// WithEmailCodes lets the executor answer Greenhouse's emailed security code for candidates
// whose mailbox codes can read.
func (e *BrowserUseExecutor) WithEmailCodes(codes EmailCodeSource) *BrowserUseExecutor {
	e.codes = codes
	return e
}

// outcomeNeedsEmailCode is the marker a code-aware run ends with when the page, after the
// submit click, asks for the code it emailed. Nothing was submitted: Greenhouse creates the
// application only once the code is entered.
const outcomeNeedsEmailCode browserUseOutcome = "NEEDS_EMAIL_CODE"

// reasonEmailSecurityCode parks an attempt whose security code could not be read.
const reasonEmailSecurityCode = "The application form asked for the security code emailed to the candidate, and it could not be read from their connected Gmail in time."

const (
	// emailCodeKeepAlive keeps the first run's browser, with its filled form and code prompt,
	// open while the code is fetched and the follow-up starts. Billed as idle browser time
	// only for code-aware runs.
	emailCodeKeepAlive = 10 * time.Minute
	// emailCodeWait bounds the wait for the email; Greenhouse sends it within seconds.
	emailCodeWait = 3 * time.Minute
	// emailCodeRunTimeout bounds the follow-up run, which types eight characters and clicks once.
	emailCodeRunTimeout = 4 * time.Minute
	// browserUseAttemptBudget is the longest one cloud attempt can take: the first run, the
	// wait for the email and the follow-up run. The outer per-attempt deadline must outlast it.
	browserUseAttemptBudget = browserUseWaitTimeout + emailCodeWait + emailCodeRunTimeout
	// emailCodeEndTimeout bounds the best-effort call that stops a kept-alive browser.
	emailCodeEndTimeout = 15 * time.Second
)

// emailCodeAware reports whether claimed's run should stop on an emailed-code prompt rather
// than park: a Greenhouse posting whose candidate has a readable mailbox, and no other
// code-aware attempt of that candidate in flight. Greenhouse's emails do not say which
// application they belong to, so two attempts at once could read each other's code; the
// second runs the unchanged task instead. A true result holds the candidate's slot until
// releaseEmailCode.
func (e *BrowserUseExecutor) emailCodeAware(ctx context.Context, claimed autoapply.Claimed) bool {
	if e.codes == nil || claimed.Provider != "greenhouse" {
		return false
	}
	if _, busy := e.codeBusy.LoadOrStore(claimed.UserID, struct{}{}); busy {
		log.Printf("atsapply: queue %d: another emailed-code attempt of this candidate is in flight, running without the code step", claimed.QueueID)
		return false
	}
	if !e.codes.Connected(ctx, claimed.UserID) {
		e.releaseEmailCode(claimed.UserID)
		return false
	}
	return true
}

// releaseEmailCode frees the candidate's code-aware slot taken by emailCodeAware.
func (e *BrowserUseExecutor) releaseEmailCode(userID int64) { e.codeBusy.Delete(userID) }

// endSession stops a code-aware run's kept-alive browser once nothing more will run in it, so
// its idle time stops billing. Best effort: on failure the browser stops when keepAlive lapses.
// Call it only when the session's run is known terminal, since ending cancels an active run.
func (e *BrowserUseExecutor) endSession(sessionID string) {
	if sessionID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), emailCodeEndTimeout)
	defer cancel()
	if err := e.client.EndSession(ctx, sessionID); err != nil {
		log.Printf("atsapply: ending browser-use session %s: %v", sessionID, err)
	}
}

// emailCodeInstruction is appended to a code-aware run's task.
const emailCodeInstruction = "\nOne exception to the rules above: if, after you click the final submit control, the page asks for a security code that was sent by email, that is expected. Do not type anything into that code field, do not click submit again and do not navigate away; leave the page exactly as it is and end your final answer with this line instead, verbatim, as the LAST line:\n" +
	string(outcomeNeedsEmailCode) + "\n"

// emailCodeTask is the follow-up turn: enter the code on the page the first run left open.
func emailCodeTask(code string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The page already open in this browser is an application form asking for the security code that was emailed to the applicant. Type exactly this code into that security code field: %s\n", code)
	b.WriteString("Do not change any other field, do not reload or navigate away, and do not fill in the form again. Then click the form's submit control once.\n")
	b.WriteString("If the current page does not show a security code field (for example the page is blank or the form is empty), do nothing at all and stop.\n\n")
	b.WriteString("End your final answer with exactly one of these four lines, verbatim, as the LAST line of your response and nothing after it:\n")
	b.WriteString(string(outcomeConfirmed) + ": <the exact confirmation text or message you saw after submitting>\n")
	b.WriteString(string(outcomeAlreadyApplied) + ": <the exact message the site showed saying an application from this applicant is already there>\n")
	b.WriteString(string(outcomeUnconfirmed) + "\n")
	b.WriteString(string(outcomeParked) + ": <why you could not submit>\n")
	return b.String()
}

// submitEmailCode waits for the emailed code and enters it through a follow-up run in
// sessionID. Every way to not start the follow-up parks: nothing has been submitted yet.
//
// runStarted is the floor for the email's arrival. No clock-skew slack below it: the code is
// sent only after the agent fills and submits the form, minutes after the run started, and a
// slack window could pick up the previous attempt's code instead.
func (e *BrowserUseExecutor) submitEmailCode(ctx context.Context, claimed autoapply.Claimed, sessionID string, runStarted time.Time) (autoapply.SidecarResult, error) {
	parked := autoapply.SidecarResult{Status: autoapply.StatusParked, Reason: reasonEmailSecurityCode}
	if e.codes == nil || sessionID == "" {
		return parked, nil
	}
	code, err := e.waitForCode(ctx, claimed.UserID, runStarted)
	if err != nil {
		log.Printf("atsapply: queue %d: reading the emailed security code: %v", claimed.QueueID, err)
		e.endSession(sessionID)
		return parked, nil
	}
	if code == "" {
		log.Printf("atsapply: queue %d: no emailed security code within %s", claimed.QueueID, e.codeWait)
		e.endSession(sessionID)
		return parked, nil
	}
	if !e.spend.allow(browserUseEnforce()) {
		// The first run's recorded cost may have used up the cap: no second billed run.
		log.Printf("atsapply: queue %d: browser-use spend cap reached before the code follow-up", claimed.QueueID)
		e.endSession(sessionID)
		return parked, nil
	}

	runID, err := e.client.CreateRun(ctx, emailCodeTask(code), e.perRunCapUSD, browseruse.RunOptions{SessionID: sessionID})
	if err != nil {
		var apiErr *browseruse.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
			// A definite refusal: the follow-up never started, so nothing was submitted.
			log.Printf("atsapply: queue %d: browser-use refused the code follow-up: %v", claimed.QueueID, err)
			e.endSession(sessionID)
			return parked, nil
		}
		// A lost or failed response may hide a follow-up that started and is submitting now.
		log.Printf("atsapply: queue %d: browser-use code follow-up may have started, treating as unconfirmed: %v", claimed.QueueID, err)
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	}
	res, err := e.client.Wait(ctx, runID, e.pollInterval, emailCodeRunTimeout)
	if err != nil {
		// The follow-up may still be running, so its session is left to lapse, never ended.
		log.Printf("atsapply: browser-use run %s errored mid-flight, treating as unconfirmed: %v", runID, err)
		e.recordSpendBestEffort(runID)
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	}
	e.spend.record(res.TotalCostUSD)
	e.endSession(sessionID)
	if res.Status != browseruse.RunCompleted {
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	}
	switch outcome, detail := parseOutcome(res.Result); outcome {
	case outcomeConfirmed:
		return autoapply.SidecarResult{Status: autoapply.StatusApplied}, nil
	case outcomeAlreadyApplied:
		log.Printf("atsapply: queue %d: browser-use run %s says the application is already there", claimed.QueueID, runID)
		return autoapply.SidecarResult{Status: autoapply.StatusAlreadyApplied}, nil
	case outcomeParked:
		// The report is stored as the attempt's reason; the code must not be.
		return resultForParkedReport(strings.ReplaceAll(detail, code, "[security code]")), nil
	case outcomeNeedsEmailCode:
		// Asked for a code again: this one was refused or expired. Still nothing submitted.
		return parked, nil
	case outcomeUnconfirmed:
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	default:
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	}
}

// waitForCode polls the mailbox until a code arrives or e.codeWait passes; "" means none came.
// The wait bounds each lookup too, so a lookup retrying a rate-limited Gmail cannot outlast it.
func (e *BrowserUseExecutor) waitForCode(ctx context.Context, userID int64, since time.Time) (string, error) {
	waitCtx, cancel := context.WithTimeout(ctx, e.codeWait)
	defer cancel()
	for {
		code, ok, err := e.codes.Find(waitCtx, userID, since)
		if ok {
			return code, nil
		}
		if waitCtx.Err() != nil && ctx.Err() == nil {
			return "", nil // the wait ran out, whether between lookups or inside one
		}
		if err != nil {
			return "", err
		}
		select {
		case <-waitCtx.Done():
		case <-time.After(e.codePoll):
		}
	}
}
