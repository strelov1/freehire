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
	// emailCodeSlack widens "since the run started" for clock skew between hosts.
	emailCodeSlack = time.Minute
)

// emailCodeAware reports whether claimed's run should stop on an emailed-code prompt rather
// than park: a Greenhouse posting whose candidate has a readable mailbox.
func (e *BrowserUseExecutor) emailCodeAware(ctx context.Context, claimed autoapply.Claimed) bool {
	return e.codes != nil && claimed.Provider == "greenhouse" && e.codes.Connected(ctx, claimed.UserID)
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
	b.WriteString("End your final answer with exactly one of these three lines, verbatim, as the LAST line of your response and nothing after it:\n")
	b.WriteString(string(outcomeConfirmed) + ": <the exact confirmation text or message you saw after submitting>\n")
	b.WriteString(string(outcomeUnconfirmed) + "\n")
	b.WriteString(string(outcomeParked) + ": <why you could not submit>\n")
	return b.String()
}

// submitEmailCode waits for the emailed code and enters it through a follow-up run in
// sessionID. Every way to not get a code parks: nothing has been submitted yet.
func (e *BrowserUseExecutor) submitEmailCode(ctx context.Context, claimed autoapply.Claimed, sessionID string, runStarted time.Time) (autoapply.SidecarResult, error) {
	parked := autoapply.SidecarResult{Status: autoapply.StatusParked, Reason: reasonEmailSecurityCode}
	if e.codes == nil || sessionID == "" {
		return parked, nil
	}
	code, err := e.waitForCode(ctx, claimed.UserID, runStarted.Add(-emailCodeSlack))
	if err != nil {
		log.Printf("atsapply: queue %d: reading the emailed security code: %v", claimed.QueueID, err)
		return parked, nil
	}
	if code == "" {
		log.Printf("atsapply: queue %d: no emailed security code within %s", claimed.QueueID, e.codeWait)
		return parked, nil
	}

	runID, err := e.client.CreateRun(ctx, emailCodeTask(code), e.perRunCapUSD, browseruse.RunOptions{SessionID: sessionID})
	if err != nil {
		// The follow-up never started, so the code was never entered and nothing was submitted.
		log.Printf("atsapply: queue %d: browser-use code follow-up: %v", claimed.QueueID, err)
		return parked, nil
	}
	res, err := e.client.Wait(ctx, runID, e.pollInterval, emailCodeRunTimeout)
	if err != nil {
		log.Printf("atsapply: browser-use run %s errored mid-flight, treating as unconfirmed: %v", runID, err)
		e.recordSpendBestEffort(runID)
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	}
	e.spend.record(res.TotalCostUSD)
	if res.Status != "completed" {
		return autoapply.SidecarResult{Status: autoapply.StatusUnconfirmed}, nil
	}
	switch outcome, detail := parseOutcome(res.Result); outcome {
	case outcomeConfirmed:
		return autoapply.SidecarResult{Status: autoapply.StatusApplied}, nil
	case outcomeParked:
		return resultForParkedReport(detail), nil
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
func (e *BrowserUseExecutor) waitForCode(ctx context.Context, userID int64, since time.Time) (string, error) {
	deadline := time.Now().Add(e.codeWait)
	for {
		code, ok, err := e.codes.Find(ctx, userID, since)
		if err != nil {
			return "", err
		}
		if ok {
			return code, nil
		}
		if time.Now().After(deadline) {
			return "", nil
		}
		select {
		case <-ctx.Done():
			return "", errors.Join(ctx.Err(), errors.New("waiting for the emailed security code"))
		case <-time.After(e.codePoll):
		}
	}
}
