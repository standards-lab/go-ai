package ai_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/internal/aitest"
	"github.com/standards-lab/go-ai/protocol"
)

type operation struct {
	name     string
	mode     ai.TranscriptionMode
	bodyless bool
	ok       string
	run      func(ctx context.Context, c *ai.Client) error
}

func operations(t *testing.T) []operation {
	t.Helper()
	return []operation{
		{name: "Generate", ok: aitest.OKReply, run: func(ctx context.Context, c *ai.Client) error {
			_, err := c.Generate(ctx, aitest.Hello())
			return err
		}},
		{name: "GenerateStream", ok: eventStream(streamed...), run: func(ctx context.Context, c *ai.Client) error {
			var errs []error
			for _, err := range c.GenerateStream(ctx, aitest.Hello()) {
				if err != nil {
					errs = append(errs, err)
				}
			}
			return errors.Join(errs...)
		}},
		{name: "Embed", ok: embedReply, run: func(ctx context.Context, c *ai.Client) error {
			_, err := c.Embed(ctx, two())
			return err
		}},
		{name: "Models", bodyless: true, ok: modelsReply, run: func(ctx context.Context, c *ai.Client) error {
			_, err := c.Models(ctx)
			return err
		}},
		{name: "TranscribeRoute", ok: transcribeReply, run: func(ctx context.Context, c *ai.Client) error {
			_, err := c.Transcribe(ctx, &ai.TranscriptionRequest{Model: "m", Open: reopen(clip(64 << 10)), FileName: "clip.wav"})
			return err
		}},
		{name: "TranscribeChat", mode: ai.TranscribeChat, ok: audioReply(t), run: func(ctx context.Context, c *ai.Client) error {
			_, err := c.Transcribe(ctx, &ai.TranscriptionRequest{Model: "m", Open: reopen(clip(64 << 10)), FileName: "clip.wav"})
			return err
		}},
	}
}

func TestNewRefusesRetryPolicy(t *testing.T) {
	cases := []struct {
		name   string
		policy ai.RetryPolicy
		want   string
	}{
		{"negative attempts", ai.RetryPolicy{MaxAttempts: -1}, "negative attempt count"},
		{"negative base delay", ai.RetryPolicy{MaxAttempts: 2, BaseDelay: -1, MaxDelay: time.Second}, "negative delay"},
		{"negative most delay", ai.RetryPolicy{MaxAttempts: 2, MaxDelay: -1}, "negative delay"},
		{"base above most", ai.RetryPolicy{MaxAttempts: 2, BaseDelay: 2 * time.Second, MaxDelay: time.Second}, "base delay is above"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ai.New("http://h/v1", http.DefaultClient, completions.New(completions.Options{}), ai.Options{Retry: tc.policy})
			if err == nil {
				t.Fatalf("New = %v, nil; want an error containing %q", c, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.HasPrefix(err.Error(), "ai: ") {
				t.Errorf("New error = %q, want it to start ai: and contain %q", err, tc.want)
			}
		})
	}
	for _, p := range []ai.RetryPolicy{
		{},
		{MaxAttempts: 1},
		{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second},
		{MaxAttempts: 3, MaxDelay: time.Minute},
	} {
		if _, err := ai.New("http://h/v1", http.DefaultClient, completions.New(completions.Options{}), ai.Options{Retry: p}); err != nil {
			t.Errorf("New of policy %+v: %v", p, err)
		}
	}
}

func TestNewCopiesRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		opts := ai.Options{Retry: ai.RetryPolicy{MaxAttempts: 2}}
		s := &aitest.Script{Steps: []aitest.Step{{Status: http.StatusServiceUnavailable}}}
		c := newClientWith(t, "http://router/v1", &http.Client{Transport: s}, opts)
		opts.Retry.MaxAttempts = 5
		if _, err := c.Generate(t.Context(), aitest.Hello()); err == nil {
			t.Fatal("Generate succeeded, want the 503's *APIError")
		}
		if len(s.Sent) != 2 {
			t.Errorf("%d requests sent, want 2", len(s.Sent))
		}
	})
}

func TestRetryStatuses(t *testing.T) {
	statuses := []int{http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout}
	for _, op := range operations(t) {
		for _, status := range statuses {
			t.Run(fmt.Sprintf("%s/%d", op.name, status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c, s := aitest.Retrying(t, op.mode, aitest.Policy, aitest.Step{Status: status}, aitest.Step{Status: http.StatusOK, Body: op.ok})
					if err := op.run(t.Context(), c); err != nil {
						t.Fatalf("%s: %v", op.name, err)
					}
					if len(s.Sent) != 2 {
						t.Fatalf("%d requests sent, want 2", len(s.Sent))
					}
					if s.Sent[0].Body != s.Sent[1].Body || (s.Sent[0].Body == "") != op.bodyless {
						t.Errorf("bodies = %q and %q, want the same body twice", s.Sent[0].Body, s.Sent[1].Body)
					}
					if s.Sent[0].Auth != "Bearer t1" || s.Sent[1].Auth != "Bearer t2" {
						t.Errorf("Authorization = %q, %q; want a token per attempt, Bearer t1 and Bearer t2", s.Sent[0].Auth, s.Sent[1].Auth)
					}
				})
			})
		}
	}
}

func TestRetryNotRetried(t *testing.T) {
	for _, op := range operations(t) {
		for _, status := range []int{http.StatusInternalServerError, http.StatusBadRequest, http.StatusNotFound, http.StatusNotImplemented} {
			t.Run(fmt.Sprintf("%s/%d", op.name, status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c, s := aitest.Retrying(t, op.mode, aitest.Policy, aitest.Step{Status: status}, aitest.Step{Status: http.StatusOK, Body: op.ok})
					err := op.run(t.Context(), c)
					if apiErr, ok := errors.AsType[*ai.APIError](err); !ok || apiErr.Status != status {
						t.Errorf("%s error = %v, want the *APIError of %d", op.name, err, status)
					}
					if len(s.Sent) != 1 {
						t.Errorf("%d requests sent, want 1", len(s.Sent))
					}
				})
			})
		}
	}
}

func TestRetryUnsetRetriesNothing(t *testing.T) {
	for _, p := range []ai.RetryPolicy{{}, {MaxAttempts: 1, BaseDelay: time.Second, MaxDelay: time.Second}} {
		t.Run(fmt.Sprintf("%d attempts", p.MaxAttempts), func(t *testing.T) {
			s := &aitest.Script{Steps: []aitest.Step{{Status: http.StatusServiceUnavailable}, {Status: http.StatusOK, Body: aitest.OKReply}}}
			c := newClientWith(t, "http://router/v1", &http.Client{Transport: s}, ai.Options{Retry: p})
			_, err := c.Generate(t.Context(), aitest.Hello())
			if apiErr, ok := errors.AsType[*ai.APIError](err); !ok || apiErr.Status != http.StatusServiceUnavailable {
				t.Errorf("Generate error = %v, want the 503's *APIError", err)
			}
			if len(s.Sent) != 1 {
				t.Errorf("%d requests sent, want 1", len(s.Sent))
			}
		})
	}
}

func TestRetryStartedStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := aitest.Retrying(t, ai.TranscribeRoute, aitest.Policy, aitest.Step{Status: http.StatusOK, Body: eventStream(streamed[:3]...)},
			aitest.Step{Status: http.StatusOK, Body: eventStream(streamed...)})
		events, resp, errs := collect(t, c.GenerateStream(t.Context(), aitest.Hello()))
		if len(errs) != 1 || !errors.Is(errs[0], io.ErrUnexpectedEOF) {
			t.Fatalf("GenerateStream errors = %v, want one io.ErrUnexpectedEOF", errs)
		}
		if len(events) == 0 || resp.Status != protocol.StatusInProgress {
			t.Errorf("%d events folding to status %q, want the events before the break, in progress", len(events), resp.Status)
		}
		if len(s.Sent) != 1 {
			t.Errorf("%d requests sent, want 1", len(s.Sent))
		}
	})
}

func TestRetryConnectionFailure(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	reset := &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	cases := []struct {
		name  string
		err   error
		retry bool
	}{
		{"dial refused", refused, true},
		{"connection reset", reset, true},
		{"closed before the reply", fmt.Errorf("transport: %w", io.EOF), true},
		{"closed mid-header", io.ErrUnexpectedEOF, true},
		{"temporary DNS failure", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Name: "router", IsTemporary: true}}, true},
		{"unknown host", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Name: "router", IsNotFound: true}}, false},
		{"another failure", errors.New("certificate refused"), false},
		{"idle connection closed", errors.New("http: server closed idle connection"), false},
		{"context error from the transport", context.Canceled, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, s := aitest.Retrying(t, ai.TranscribeRoute, aitest.Policy, aitest.Step{Err: tc.err}, aitest.Step{Status: http.StatusOK, Body: aitest.OKReply})
				_, err := c.Generate(t.Context(), aitest.Hello())
				if tc.retry {
					if err != nil {
						t.Errorf("Generate: %v", err)
					}
					if len(s.Sent) != 2 {
						t.Errorf("%d requests sent, want 2", len(s.Sent))
					}
					return
				}
				if !errors.Is(err, tc.err) {
					t.Errorf("Generate error = %v, want it to wrap %v", err, tc.err)
				}
				if len(s.Sent) != 1 {
					t.Errorf("%d requests sent, want 1", len(s.Sent))
				}
			})
		})
	}
}

func TestRetryHeaderTimeout(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 20 * time.Millisecond}}
	c := newClientWith(t, srv.URL, hc, ai.Options{Retry: ai.RetryPolicy{MaxAttempts: 3}})
	_, err := c.Generate(t.Context(), aitest.Hello())
	if err == nil || !strings.Contains(err.Error(), "timeout awaiting response headers") {
		t.Errorf("Generate error = %v, want the header timeout", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("server received %d requests, want 1", n)
	}
}

func TestRetryTokenSourceError(t *testing.T) {
	causes := []struct {
		name string
		err  error
	}{
		{"network operation", fmt.Errorf("fetch token: %w", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED})},
		{"connection closed", io.ErrUnexpectedEOF},
	}
	for _, op := range operations(t) {
		for _, cause := range causes {
			t.Run(op.name+"/"+cause.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					s := &aitest.Script{Steps: []aitest.Step{{Status: http.StatusOK, Body: op.ok}}}
					var calls int
					c := newClientWith(t, "http://router/v1", &http.Client{Transport: s}, ai.Options{
						TranscriptionMode: op.mode,
						Retry:             aitest.Policy,
						Token: func(context.Context) (string, error) {
							calls++
							return "", cause.err
						},
					})
					var errs []error
					if op.name == "GenerateStream" {
						_, _, errs = collect(t, c.GenerateStream(t.Context(), aitest.Hello()))
					} else if err := op.run(t.Context(), c); err != nil {
						errs = []error{err}
					}
					if len(errs) != 1 || !errors.Is(errs[0], cause.err) || !strings.Contains(errs[0].Error(), "token: ") {
						t.Errorf("%s errors = %v, want one token error wrapping %v", op.name, errs, cause.err)
					}
					if calls != 1 {
						t.Errorf("token source called %d times, want 1", calls)
					}
					if len(s.Sent) != 0 {
						t.Errorf("%d requests sent, want 0", len(s.Sent))
					}
				})
			})
		}
	}
}

func TestRetryConnectionClosed(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, aitest.OKReply)
	}))
	t.Cleanup(srv.Close)
	c := newClient(t, srv.URL, ai.Options{Retry: ai.RetryPolicy{MaxAttempts: 2}})
	if _, err := c.Generate(t.Context(), aitest.Hello()); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("server received %d requests, want 2", n)
	}
}

func TestRetryCancelWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c, s := aitest.Retrying(t, ai.TranscribeRoute, aitest.Policy, aitest.Step{Status: http.StatusServiceUnavailable, RetryAfter: "10"},
			aitest.Step{Status: http.StatusOK, Body: aitest.OKReply})
		go func() {
			time.Sleep(time.Second)
			cancel()
		}()
		start := time.Now()
		_, err := c.Generate(ctx, aitest.Hello())
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Generate error = %v, want context.Canceled", err)
		}
		if _, ok := errors.AsType[*ai.APIError](err); ok {
			t.Errorf("Generate error = %v, an *APIError; want the context's", err)
		}
		if waited := time.Since(start); waited != time.Second {
			t.Errorf("waited %v, want 1s, until the cancel", waited)
		}
		if len(s.Sent) != 1 {
			t.Errorf("%d requests sent, want 1", len(s.Sent))
		}
	})
}

func TestRetryExhausted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := aitest.Retrying(t, ai.TranscribeRoute, aitest.Policy,
			aitest.Step{Status: http.StatusServiceUnavailable, Body: "attempt 1"},
			aitest.Step{Status: http.StatusTooManyRequests, Body: "attempt 2"},
			aitest.Step{Status: http.StatusGatewayTimeout, Body: "attempt 3"},
			aitest.Step{Status: http.StatusOK, Body: aitest.OKReply})
		_, err := c.Generate(t.Context(), aitest.Hello())
		apiErr, ok := errors.AsType[*ai.APIError](err)
		if !ok || apiErr.Status != http.StatusGatewayTimeout || string(apiErr.Body) != "attempt 3" {
			t.Errorf("Generate error = %v, want the third attempt's *APIError", err)
		}
		if len(s.Sent) != 3 {
			t.Errorf("%d requests sent, want 3", len(s.Sent))
		}
	})
}

func TestFullJitter(t *testing.T) {
	wait := func(t *testing.T, p ai.RetryPolicy) time.Duration {
		t.Helper()
		var d time.Duration
		synctest.Test(t, func(t *testing.T) {
			c, s := aitest.Retrying(t, ai.TranscribeRoute, p, aitest.Step{Status: http.StatusServiceUnavailable}, aitest.Step{Status: http.StatusOK, Body: aitest.OKReply})
			if _, err := c.Generate(t.Context(), aitest.Hello()); err != nil {
				t.Fatalf("Generate: %v", err)
			}
			if len(s.Sent) != 2 {
				t.Fatalf("%d requests sent, want 2", len(s.Sent))
			}
			d = s.Sent[1].At.Sub(s.Sent[0].At)
		})
		return d
	}
	const d = 4 * time.Nanosecond
	seen := map[time.Duration]bool{}
	for range 1000 {
		w := wait(t, ai.RetryPolicy{MaxAttempts: 2, BaseDelay: d, MaxDelay: d})
		if w < 0 || w > d {
			t.Fatalf("waited %v, want 0 to %v", w, d)
		}
		seen[w] = true
	}
	if len(seen) != 5 {
		t.Errorf("%d distinct waits in 1000, want all 5 from 0 to %v", len(seen), d)
	}
	longest := time.Duration(math.MaxInt64)
	if w := wait(t, ai.RetryPolicy{MaxAttempts: 2, BaseDelay: longest, MaxDelay: longest}); w < 0 {
		t.Errorf("waited %v with a cap of the longest duration, want at least 0", w)
	}
}
