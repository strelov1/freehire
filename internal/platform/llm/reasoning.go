package llm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
)

// ReasoningEffort is how much deliberation a call asks the model for, sent as the
// OpenAI-compatible `reasoning_effort`. Reasoning costs time, unpredictably, and a
// transcription task like CV extraction gains nothing from it.
//
// It is per call, not per client: the assistant reasons, the extractor does not.
type ReasoningEffort string

const (
	// ReasoningDefault sends nothing, leaving the model or gateway default. The zero value.
	ReasoningDefault ReasoningEffort = ""
	// ReasoningNone asks the model not to deliberate. Honoured per provider (zai yes, gemini
	// ignores it), so sending it is harmless everywhere.
	ReasoningNone ReasoningEffort = "none"
	// ReasoningLow asks for the least deliberation a model that cannot stop thinking accepts.
	// It is what ReasoningNone falls back to when the provider refuses "none" (see
	// refusesNoReasoning).
	ReasoningLow ReasoningEffort = "low"
)

// noReasoningRefusal is the wording of a provider that will not turn reasoning off for the
// model it routed the call to; z.ai answers "none" with a 400 (code 1210) saying it, for
// some models and some keys and not others, so the same request can pass on one call and
// be refused on the next.
const noReasoningRefusal = "cannot be disabled"

// maxRefusalBody bounds how much of a 400 is read to recognise the refusal; the provider's
// error object is a few hundred bytes.
const maxRefusalBody = 64 << 10

// WithReasoning sets how much the model should deliberate over this one call.
//
// langchaingo's OpenAI client has a ReasoningEffort field but the code populating it from call
// options is commented out upstream (v0.1.14), so the value rides the request context to the
// transport, which writes it onto the body, like schemaInjector.
func WithReasoning(e ReasoningEffort) GenOption {
	return func(cfg *genConfig) { cfg.reasoning = e }
}

// reasoningKey is the context key for a call's effort.
type reasoningKey struct{}

// withReasoning carries one call's effort to the transport; the default adds nothing.
func withReasoning(ctx context.Context, e ReasoningEffort) context.Context {
	if e == ReasoningDefault {
		return ctx
	}
	return context.WithValue(ctx, reasoningKey{}, e)
}

// reasoningOf reads the effort a call asked for, or the default when it asked for nothing.
func reasoningOf(ctx context.Context) ReasoningEffort {
	e, _ := ctx.Value(reasoningKey{}).(ReasoningEffort)
	return e
}

// reasoningInjector writes `reasoning_effort` onto the outgoing chat request when the call
// asked for one (see WithReasoning). It sits OUTSIDE the attribution stamp, so a credential
// retry re-sends the rewritten body.
type reasoningInjector struct {
	next http.RoundTripper
}

func (t *reasoningInjector) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}

	effort := reasoningOf(req.Context())
	if effort == ReasoningDefault || req.Body == nil {
		return next.RoundTrip(req)
	}

	if effort != ReasoningNone {
		return sendPatched(next, req, func(body []byte) (json.RawMessage, error) {
			return withReasoningEffort(body, effort)
		})
	}

	// "none" may be refused, so keep the body to send it once more at the lowest effort.
	body, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("llm: read request body: %w", err)
	}
	send := func(e ReasoningEffort) (*http.Response, error) {
		retry := req.Clone(req.Context())
		retry.Body = io.NopCloser(bytes.NewReader(body))
		return sendPatched(next, retry, func(b []byte) (json.RawMessage, error) {
			return withReasoningEffort(b, e)
		})
	}

	resp, err := send(ReasoningNone)
	if err != nil || !refusesNoReasoning(resp) {
		return resp, err
	}
	return send(ReasoningLow)
}

// refusesNoReasoning reports whether resp is the provider's refusal to turn reasoning off,
// consuming and closing its body when it is. Any other response is returned to the caller
// with its body intact.
func refusesNoReasoning(resp *http.Response) bool {
	if resp.StatusCode != http.StatusBadRequest || resp.Body == nil {
		return false
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, maxRefusalBody))
	if err == nil && strings.Contains(string(head), noReasoningRefusal) {
		resp.Body.Close()
		return true
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), resp.Body), resp.Body}
	return false
}

// sendPatched sends a clone of req whose body is patch applied to req's.
func sendPatched(next http.RoundTripper, req *http.Request, patch func([]byte) (json.RawMessage, error)) (*http.Response, error) {
	// A RoundTripper must close the request body on every path.
	defer req.Body.Close()

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, fmt.Errorf("llm: read request body: %w", err)
	}

	patched, err := patch(body)
	if err != nil {
		return nil, err
	}

	clone := req.Clone(req.Context())
	clone.Body = io.NopCloser(bytes.NewReader(patched))
	clone.ContentLength = int64(len(patched))
	clone.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(patched)), nil
	}

	return next.RoundTrip(clone)
}

// withReasoningEffort sets the reasoning_effort member of a chat request, leaving the rest as
// written. A body that is not a JSON object is returned unchanged.
func withReasoningEffort(body json.RawMessage, effort ReasoningEffort) (json.RawMessage, error) {
	encoded, err := json.Marshal(string(effort))
	if err != nil {
		return nil, fmt.Errorf("llm: encode reasoning effort: %w", err)
	}
	return withMember(body, "reasoning_effort", encoded)
}
