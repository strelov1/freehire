package atsapply

import (
	"log"
	"os"
	"strconv"
	"sync"
)

// browserUseEnforce gates whether the fallback executes or only logs what it would have
// attempted. Ships OFF (shadow), mirroring PLAN_ENFORCE: a false positive spends real money
// against a real employer's form. A plain env read on every call, not memoized: sync.OnceValue
// would freeze the first value seen and break t.Setenv-based tests.
func browserUseEnforce() bool {
	return os.Getenv("AUTO_APPLY_BROWSERUSE_ENFORCE") == "1"
}

// browserUsePerRunCostCapUSD reads the per-run spend cap passed to the v4 API's maxCostUsd.
// A missing or unparseable value falls back to a conservative default rather than leaving the
// run uncapped, since a stuck agent has no other ceiling.
func browserUsePerRunCostCapUSD() float64 {
	// The cap stops an agent going round in circles. A higher cap let a stuck run outlast our own
	// wait, turning a knowable captcha refusal into an unknown outcome and a dead letter. $0.10
	// clears the dearest useful run with margin.
	const fallback = 0.10
	raw := os.Getenv("AUTO_APPLY_BROWSERUSE_MAX_COST_USD")
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

// runSpendGuard bounds the fallback's AGGREGATE spend across one cmd/auto-apply PROCESS
// INVOCATION, NOT a calendar day. cmd/auto-apply is run-once-and-exit and builds a fresh guard
// per invocation, so nothing persists across cron firings; a true daily cap would need
// persisted state (e.g. a DB counter), which this executor does not have.
//
// outbox.RunPool may run attempts concurrently, so the total is mutex-protected, but allow()
// and record() are a check-then-act pair split by a whole CreateRun+Wait round-trip: a soft,
// best-effort cap. The v4 API's per-run maxCostUsd (browserUsePerRunCostCapUSD) is the hard
// backstop.
//
// Ships in shadow mode with browserUseEnforce: allow() always reports true (logging a would-be
// refusal) until AUTO_APPLY_BROWSERUSE_ENFORCE is set. Shadow mode records no spend, because
// Client.Submit never calls submit() then (see client.go).
type runSpendGuard struct {
	mu       sync.Mutex
	spentUSD float64
	limitUSD float64 // <= 0 means unlimited
}

// newRunSpendGuardFromEnv reads AUTO_APPLY_BROWSERUSE_RUN_CAP_USD once. Unset, empty or
// unparseable leaves the guard unlimited, matching this executor's "absent config disables the
// feature" convention (see browserUseEnforce).
func newRunSpendGuardFromEnv() *runSpendGuard {
	raw := os.Getenv("AUTO_APPLY_BROWSERUSE_RUN_CAP_USD")
	if raw == "" {
		return &runSpendGuard{limitUSD: 0}
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return &runSpendGuard{limitUSD: 0}
	}
	return &runSpendGuard{limitUSD: v}
}

// allow reports whether a new execution may start, given spend recorded so far.
// enforced=false (shadow mode) always returns true; a would-be refusal is logged instead.
func (g *runSpendGuard) allow(enforced bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.limitUSD <= 0 || g.spentUSD < g.limitUSD {
		return true
	}
	if !enforced {
		log.Printf("atsapply: browser-use daily spend guard would refuse (spent $%.4f of $%.4f cap) — shadow mode, allowing anyway", g.spentUSD, g.limitUSD)
		return true
	}
	return false
}

// record adds one execution's reported cost to the running total.
func (g *runSpendGuard) record(costUSD float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.spentUSD += costUSD
}
