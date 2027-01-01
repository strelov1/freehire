package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	neturl "net/url"
	"slices"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// Reads are answered by the writer or the standby, compared in the background.

// candidateRead rewrites a read for the candidate so it cannot show pending
// removals or hidden jobs.
func (g *gateway) candidateRead(ctx context.Context, release, path string, body []byte, indexes []string, hidden []int64) ([]byte, error) {
	if !slices.Contains(indexes, "jobs") {
		return body, nil
	}
	removed, err := g.pending(ctx, release)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, "/documents/fetch") {
		if fetchesAny(body, removed) {
			return nil, errors.New("fetch would return an unapplied removal")
		}
		return exclude(path, body, hidden)
	}
	return exclude(path, body, append(removed, hidden...))
}

// answer serves a user read from the candidate for its cohort, returning to the
// writer whenever the candidate is unfit or fails.
func (g *gateway) answer(ctx context.Context, path string, body []byte, indexes []string, send sender) (string, reply, error) {
	v := g.view.Load()
	if v == nil {
		return "", reply{}, errors.New("rollout state is unavailable")
	}
	// No read, whichever release answers, may show a hidden job. A slow engine
	// leaves time for more to be hidden, so a second one is asked with a new list.
	var hidden []int64
	var forWriter []byte
	exclusion := func() (err error) {
		if slices.Contains(indexes, "jobs") {
			if hidden, err = g.hidden(ctx); err != nil {
				return err
			}
		}
		forWriter, err = exclude(path, body, hidden)
		return err
	}
	if err := exclusion(); err != nil {
		return "", reply{}, err
	}
	writer, candidate, share := v.state.Writer, v.state.Candidate, v.state.Share
	s := v.step()
	reason := g.unfit(v, indexes)
	// try leaves time to ask the other engine when this one hangs.
	try := func(release string, body []byte) (reply, error) {
		ctx, cancel := context.WithTimeout(ctx, g.options.attempt)
		defer cancel()
		return send(ctx, release, body)
	}
	chosen := candidate != "" && int(cohort(path, body)) < share
	if chosen && reason == "" {
		request, err := g.candidateRead(ctx, candidate, path, body, indexes, hidden)
		if err != nil {
			reason = err.Error()
		} else {
			start := time.Now()
			r, err := try(candidate, request)
			if err == nil && r.ok() {
				took := time.Since(start)
				g.count(s, func() { g.failures.Store(0) })
				g.observe(s, func(o *stats) { o.Requests++; o.Candidate.add(took) })
				g.sample(shadowRead{path: path, candidate: candidate, served: candidate, request: body, reply: r.body,
					indexes: indexes, send: send, hidden: hidden, step: s})
				return candidate, r, nil
			}
			if err := exclusion(); err != nil {
				return "", reply{}, err
			}
			fallback, fallbackErr := send(ctx, writer, forWriter)
			// A request the writer also rejects says nothing about the candidate.
			if fallbackErr == nil && fallback.ok() {
				g.candidateFailed(ctx, s, describe(r, err))
			}
			return writer, fallback, fallbackErr
		}
	}
	if chosen {
		g.observe(s, func(o *stats) { o.Fallbacks++ })
	}
	// Only a release that was the writer and handed over by a promotion stands in
	// for a failed writer, and only while the gateway has not withdrawn it.
	failover := candidate != "" && v.state.CandidateProven && !v.state.Withdrawn && reason == "" && !chosen
	// instead asks the standby to answer for the writer.
	instead := func(ask func(release string, body []byte) (reply, error)) (reply, bool) {
		request, err := g.candidateRead(ctx, candidate, path, body, indexes, hidden)
		if err != nil {
			return reply{}, false
		}
		other, err := ask(candidate, request)
		if err != nil || !other.ok() {
			return reply{}, false
		}
		g.observe(s, func(o *stats) { o.Failovers++ })
		return other, true
	}
	if failover && g.skipWriter() {
		if other, ok := instead(try); ok {
			return candidate, other, nil
		}
		// It took its time: more may be hidden by now.
		if err := exclusion(); err != nil {
			return "", reply{}, err
		}
	}
	start := time.Now()
	var r reply
	var err error
	if failover {
		r, err = try(writer, forWriter)
	} else {
		r, err = send(ctx, writer, forWriter)
	}
	// A writer that is down, hung or broken: reads return to the previous writer,
	// but only while it has attested itself fresh.
	if failover && (err != nil || r.status >= http.StatusInternalServerError) {
		if err := exclusion(); err != nil {
			return "", reply{}, err
		}
		last := func(release string, body []byte) (reply, error) { return send(ctx, release, body) }
		if other, ok := instead(last); ok {
			g.count(s, func() { g.writerFailures.Add(1) })
			return candidate, other, nil
		}
	} else if err == nil && r.ok() {
		g.count(s, func() { g.writerFailures.Store(0) })
	}
	if candidate != "" && err == nil && r.ok() {
		took := time.Since(start)
		g.observe(s, func(o *stats) { o.Writer.add(took) })
		if reason == "" && !chosen {
			g.sample(shadowRead{path: path, candidate: candidate, served: writer, request: body, reply: r.body,
				indexes: indexes, send: send, hidden: hidden, step: s})
		}
	}
	return writer, r, err
}

// skipWriter reports that a read should ask the standby first: the writer failed
// the last three, and one read at a time probes whether it is back. Without this
// every read would wait out an attempt on a hung writer.
func (g *gateway) skipWriter() bool {
	if g.writerFailures.Load() < 3 {
		return false
	}
	next, now := g.writerProbe.Load(), time.Now().UnixNano()
	return now < next || !g.writerProbe.CompareAndSwap(next, now+int64(g.options.attempt+time.Second))
}

func (g *gateway) sample(read shadowRead) {
	if g.sampled.Add(1)%g.options.shadowEvery != 0 {
		return
	}
	select {
	case g.shadows <- read:
	default: // Shadowing never slows the serving path.
	}
}

func describe(r reply, err error) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("status %d", r.status)
}

func (g *gateway) candidateFailed(ctx context.Context, s step, detail string) {
	g.observe(s, func(o *stats) { o.Requests++; o.Errors++; o.Sample = "candidate error: " + detail })
	failures := int32(0)
	g.count(s, func() { failures = g.failures.Add(1) })
	if failures >= 3 {
		g.withdraw(ctx, s, "three consecutive candidate failures, last: "+detail)
	}
}

// shadow repeats a served read on the other release and compares the replies.
func (g *gateway) shadow(ctx context.Context, read shadowRead) {
	v := g.view.Load()
	if v == nil || v.step() != read.step || v.state.Candidate != read.candidate || g.unfit(v, read.indexes) != "" {
		return
	}
	other := v.state.Writer
	var request []byte
	var err error
	if read.served == other {
		other = read.candidate
		request, err = g.candidateRead(ctx, other, read.path, read.request, read.indexes, read.hidden)
	} else {
		request, err = exclude(read.path, read.request, read.hidden)
	}
	if err != nil {
		return
	}
	start := time.Now()
	attempt, cancel := context.WithTimeout(ctx, g.options.attempt)
	r, err := read.send(attempt, other, request)
	cancel()
	took := time.Since(start)
	observeLatency := func(s *stats) {
		if other == read.candidate {
			s.Requests++
			s.Candidate.add(took)
		} else {
			s.Writer.add(took)
		}
	}
	if err != nil || !r.ok() {
		if other == read.candidate && ctx.Err() == nil {
			g.candidateFailed(ctx, read.step, describe(r, err))
		}
		return
	}
	if other == read.candidate {
		g.count(read.step, func() { g.failures.Store(0) })
	}
	writerReply, candidateReply := read.reply, r.body
	if other != read.candidate {
		writerReply, candidateReply = r.body, read.reply
	}
	result, detail, aligned, judged := g.judge(ctx, read, writerReply, candidateReply)
	if judged && result == mismatch {
		// The two replies can straddle a change delivered between them; only a
		// difference that repeats on a fresh pair counts.
		writerReply, candidateReply, judged = g.pair(ctx, v.state.Writer, read)
		if judged {
			result, detail, aligned, judged = g.judge(ctx, read, writerReply, candidateReply)
		}
	}
	if !judged {
		g.observe(read.step, observeLatency)
		return
	}
	if result == mismatch {
		detail = read.path + ": " + detail
		log.Printf("search-rollout: shadow mismatch: %s", detail) //nolint:gosec // a routed path and engine ids
	}
	over := false
	g.observe(read.step, func(s *stats) {
		observeLatency(s)
		s.Compared++
		if aligned {
			s.Aligned++
		}
		switch result {
		case match:
		case orderOnly:
			s.OrderOnly++
		case mismatch:
			s.Mismatches++
			s.Sample = detail
			over = s.Mismatches > s.tolerated(g.options.maxMismatch)
		}
	})
	if over {
		g.withdraw(ctx, read.step, "shadow mismatch: "+detail)
	}
}

// pair asks both releases again, back to back.
func (g *gateway) pair(ctx context.Context, writer string, read shadowRead) (writers, candidates []byte, ok bool) {
	request, err := g.candidateRead(ctx, read.candidate, read.path, read.request, read.indexes, read.hidden)
	if err != nil {
		return nil, nil, false
	}
	forWriter, err := exclude(read.path, read.request, read.hidden)
	if err != nil {
		return nil, nil, false
	}
	ask := func(release string, body []byte) ([]byte, bool) {
		ctx, cancel := context.WithTimeout(ctx, g.options.attempt)
		defer cancel()
		r, err := read.send(ctx, release, body)
		return r.body, err == nil && r.ok()
	}
	writers, ok = ask(writer, forWriter)
	if !ok {
		return nil, nil, false
	}
	candidates, ok = ask(read.candidate, request)
	return writers, candidates, ok
}

// judge compares two replies, knowing which jobs still have a change in flight.
// It declines when too many do to tell a difference from a lag.
func (g *gateway) judge(ctx context.Context, read shadowRead, writer, candidate []byte) (result verdict, detail string, aligned, ok bool) {
	var request any
	if decodeJSON(read.request, &request) == nil && lagging(request) {
		return match, "", false, false
	}
	influx := map[int64]bool{}
	if slices.Contains(read.indexes, "jobs") {
		var ids []int64
		query, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		// Entries the drain never takes (dead letters, and closed or private
		// jobs until the daily cleanup) change nothing, and counting them would
		// leave no comparison aligned.
		err := g.pool.QueryRow(query, `SELECT ARRAY(
			(SELECT o.job_id FROM search_outbox o JOIN jobs j ON j.id = o.job_id
				WHERE o.failed_at IS NULL AND j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private LIMIT $2)
			UNION ALL (SELECT job_id FROM search_delete_outbox WHERE failed_at IS NULL LIMIT $2)
			UNION ALL (SELECT job_id FROM searchdb_dirty WHERE target=$1 LIMIT $2))`,
			read.candidate, g.options.maxExclude+1).Scan(&ids)
		if err != nil || len(ids) > g.options.maxExclude {
			return match, "", false, false
		}
		for _, id := range ids {
			influx[id] = true
		}
	}
	result, detail = compareReplies(read.request, writer, candidate, influx)
	return result, detail, len(influx) == 0, true
}

// call forwards one HTTP request to a release's engine.
func (g *gateway) call(ctx context.Context, release, method, path, query string, header http.Header, body []byte) (reply, error) {
	engine, ok := g.engines[release]
	if !ok {
		return reply{}, fmt.Errorf("release %q is not in the manifest", release)
	}
	// Escaped, so that the engine routes the path this gateway judged.
	url := engine.Base + (&neturl.URL{Path: path}).EscapedPath()
	if query != "" {
		url += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body)) //nolint:gosec // the manifest's engine, a routed path
	if err != nil {
		return reply{}, err
	}
	for _, name := range []string{"Content-Type", "Content-Encoding", rollout.FenceHeader, rollout.UnfencedHeader} {
		if value := header.Get(name); value != "" {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Authorization", "Bearer "+engine.Key)
	resp, err := g.client.Do(req) //nolint:gosec // the manifest's engine, a routed path
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return reply{}, err
	}
	if len(data) > maxReply {
		return reply{}, errors.New("engine reply too large")
	}
	return reply{status: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), body: data}, nil
}
