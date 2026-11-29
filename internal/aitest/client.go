package aitest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"
)

// OKReply is a whole chat completion answering [Hello].
const OKReply = `{"choices":[{"message":{"role":"assistant","content":"Paris"},"finish_reason":"stop"}]}`

// Hello returns a request of model m asking the capital of France.
func Hello() *protocol.Request {
	return &protocol.Request{
		Model: "m",
		Input: []protocol.Item{protocol.Message{
			Role:    protocol.RoleUser,
			Content: []protocol.ContentPart{protocol.InputText{Text: "Capital of France?"}},
		}},
	}
}

// Policy is a retry policy of three attempts, backing off from a second up to ten.
var Policy = ai.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 10 * time.Second}

// Step is one reply a [Script] gives: Err, when set, or a reply of Status and Body, with a
// Retry-After header of RetryAfter when it isn't empty.
type Step struct {
	Status     int
	Body       string
	RetryAfter string
	Err        error
}

// Sent is a request a [Script] received: its body, its Authorization header, and when it arrived.
type Sent struct {
	Body string
	Auth string
	At   time.Time
}

// Script is an http.RoundTripper that answers its nth request with Steps[n], or the last step
// once they run out, and records each request in Sent.
type Script struct {
	Steps []Step
	Sent  []Sent
}

// RoundTrip records r and answers it with the script's next step.
func (s *Script) RoundTrip(r *http.Request) (*http.Response, error) {
	var b []byte
	if r.Body != nil {
		var err error
		if b, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
	}
	s.Sent = append(s.Sent, Sent{Body: string(b), Auth: r.Header.Get("Authorization"), At: time.Now()})
	st := s.Steps[min(len(s.Sent), len(s.Steps))-1]
	if st.Err != nil {
		return nil, st.Err
	}
	h := http.Header{}
	if st.RetryAfter != "" {
		h.Set("Retry-After", st.RetryAfter)
	}
	return &http.Response{StatusCode: st.Status, Header: h, Body: io.NopCloser(strings.NewReader(st.Body)), Request: r}, nil
}

// Retrying returns a chat completions Client of http://router/v1, TranscriptionMode mode, and
// Retry policy, whose requests the returned Script answers with steps. Its token source returns
// t1, t2, and so on, a fresh token per call. It fails t if ai.New refuses them.
func Retrying(t testing.TB, mode ai.TranscriptionMode, policy ai.RetryPolicy, steps ...Step) (*ai.Client, *Script) {
	t.Helper()
	s := &Script{Steps: steps}
	var tokens int
	c, err := ai.New("http://router/v1", &http.Client{Transport: s}, completions.New(completions.Options{}), ai.Options{
		TranscriptionMode: mode,
		Retry:             policy,
		Token: func(context.Context) (string, error) {
			tokens++
			return fmt.Sprintf("t%d", tokens), nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c, s
}
