// Package aitest is go-ai's format-test kit: the assertions its test packages make of encoded
// bodies, refusals, decoded responses, and the requests an endpoint received, a reader of each
// test's recorded testdata and a namer of another package's, and a token source that counts its
// calls. It also holds the fixtures the root package's two test packages share, the retry tests
// beside its export_test.go and the black-box tests in its test directory: a request and its
// reply, a retry policy, and a Client over a scripted transport. It serves no endpoint: a test
// that needs one starts the public package github.com/standards-lab/go-ai/aitest.
//
// Its exported identifiers:
//
//   - [TokenCounter] is a token source that counts its calls.
//   - [TokenCounter.Token] returns a fixed token, counting the call.
//   - [ReplyMessage] returns a recorded error reply's message.
//   - [ReadTestdata] returns a file under the test's testdata directory, its package's
//     test/testdata.
//   - [Testdata] returns the path of another package's fixture, under its test/testdata,
//     failing the test when it's missing.
//   - [Fold] folds streaming events with a protocol.Accumulator into its Response.
//   - [AssertResponse] fails the test unless two responses are the same.
//   - [AssertJSON] fails the test unless a body is the JSON wanted, whatever its member order
//     and spacing.
//   - [AssertUnsupported] fails the test unless an error is a message wrapping a format's
//     *format.UnsupportedError of the fields wanted.
//   - [Only] returns the one request a public aitest Endpoint received, failing the test
//     unless it received exactly one.
//   - [SameArguments] holds two responses' function call arguments to their JSON value, so
//     an endpoint's respacing of them compares equal.
//   - [Hello] returns a request asking the capital of France; [OKReply] is its whole answer.
//   - [Policy] is a retry policy of three attempts.
//   - [Retrying] returns a Client whose requests a [Script] answers, with a fresh token each.
//   - [Script] is a transport that answers with its [Step]s and records each request it was
//     [Sent]; [Script.RoundTrip] answers one.
package aitest
