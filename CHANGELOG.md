# Changelog

All notable changes to `github.com/standards-lab/go-ai` are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). This changelog covers the base module
only; `tools/infer` keeps its own.

## [Unreleased]

### Changed

- `currency` and `upgrade` run the shared `scripts/currency.sh` as sqlate has it: `report` also
  lists each module's go.mod `toolchain` line, which `upgrade` drops, and its Go tool
  requirements beside its direct ones.

## [v0.7.0] - 2026-12-02

This release sends chat-mode transcription's instruction before the clip, the order Gemma 4's
model card gives, and moves the base module to go-core v0.15.0.

### Changed

- Chat-mode `Transcribe` sends one user message of the instruction as text and then the clip as
  input audio, in place of the clip and then the instruction, as Gemma 4's model card orders a
  transcription request. Every chat-mode caller now sends the instruction first, whether
  `TranscriptionInstruction`'s or its own `Prompt`. Route mode is unchanged. With the clip first,
  a clip that holds no speech, at temperature 0, came back as the instruction's formatting half.
- Requires go-core v0.15.0, in place of v0.14.0.
- Each package's unit tests sit in its `test/` directory as an external test package
  (`<pkg>/test/*_test.go`), with their fixtures in `<pkg>/test/testdata/`; each format's recorded
  replies moved from `format/<fmt>/testdata` to `format/<fmt>/test/testdata`. The root's four
  tests that use the `export_test.go` hook, `SetJitter`, stay beside it, and the fixtures the
  root's two test packages share sit in `internal/aitest`. No exported API changes.
- The repository's check runs as step scripts in `scripts/check/` (`go.sh`, `lints.sh`), which
  `mise run check` runs in turn.
- Agent tasks live in `.agent/mise-tasks/`, loaded only by the `agent` profile (`mise.agent.toml`,
  under `MISE_ENV=agent`): one task per check step, and `test`, `vet`, and `lint`. A person's
  tasks are `check`, `currency`, `upgrade`, `build`, `fmt`, `tidy`, and `integration`; `build`,
  `fmt`, and `tidy` are new.
- `currency` and `upgrade` run `scripts/currency.sh`, the script go-core and go-database share,
  in its `report` and `upgrade` modes; `upgrade` also moves the workflows' action pins and skips a
  pin the `HOLDS` list in `mise.toml` names.

## [v0.6.0] - 2026-11-28

This release makes go-core the base module's first requirement, for its `sse` decoder.

### Changed

- `format.SSE` reads a reply's events through go-core's `sse` decoder in place of go-ai's own,
  with no change to what it returns.
- The base module requires go-core v0.14.0 and nothing else. The check holds it there: the base
  depguard rule allows the standard library, go-core, and go-ai's own packages, and the check
  fails on any other requirement in `go.mod`.

## [v0.5.0] - 2026-11-25

This release adds embedding input types and an embedding profile, a token count over the
engine's tokenize route, and chat-mode transcription that bounds its reply, sends a native tier,
and reports an incomplete reply's text and usage.

### Added

- `ai.InputType`, what an embedding request's inputs are: `InputQuery`, `InputDocument`, or
  `InputNone`, the zero value, with `String`, `MarshalText`, and `UnmarshalText` naming them
  `query`, `document`, and `none`. `UnmarshalText` refuses any other name, and `MarshalText` an
  unknown type.
- `ai.EmbeddingRequest.InputType`, sent in the convention the client's embedding profile
  declares for it. The zero type, and a type the profile declares nothing for, send the input as
  given; `Embed` refuses an unknown type.
- `ai.Options.Embedding`, an `ai.EmbeddingProfile` mapping each input type to an
  `ai.InputConvention`: a `Prefix` prepended to every input and a `Native` object merged into the
  body. It decodes from JSON under snake_case names, such as
  `{"input_types":{"document":{"prefix":"passage: "},"query":{"prefix":"query: "}}}`. `New`
  refuses a convention for `InputNone` or an unknown type, and a `Native` that isn't a JSON
  object with unique member names or that sets `model`, `input`, or `encoding_format`; `Embed`
  refuses a request whose `Native` shares a member with the convention's, before anything is
  sent.
- `ai.Client.EmbeddingProfile`, a copy of the profile the Client applies.
- `aitest.EmbeddingRequest.Native`, the body's members beside `model`, `input`, and
  `encoding_format`, in the order they arrived.
- `ai.Client.Tokenize`, which counts an `ai.TokenizeRequest`'s text in its model's tokenizer
  through vLLM's `tokenize` route, served at the server's root, and returns `ai.Tokens`: `Count`,
  `MaxModelLen`, and the token `IDs`. It sends `add_special_tokens: true` and the prefix the
  embedding profile declares for the request's `InputType`, so the count is what `Embed` of the
  same text takes; a convention's native members aren't sent. It refuses a nil request, no
  model, or an unknown input type before anything is sent, and a reply without a count or whose
  count disagrees with its token ids.
- `aitest.Routes.Tokenize`, answering `POST /tokenize` and `POST /v1/tokenize`, with
  `aitest.TokenizeRequest` (model, prompt as sent, `add_special_tokens`) and
  `aitest.TokenizeReply` (count as given, `max_model_len`, token ids).
- `ai.TranscriptionRequest.MaxOutputTokens`, which bounds a chat-mode transcript's reply in the
  format's own field, such as Chat Completions' `max_completion_tokens`; zero sends none. A reply
  that reaches the bound returns an `ai.IncompleteTranscriptError` with reason
  `max_output_tokens`. `Transcribe` refuses a negative bound, and in route mode any nonzero bound,
  whose `max_tokens` goes through `Native`, before anything is sent.
- `ai.TranscriptionRequest.ChatNative`, chat mode's native tier: a JSON object sent as the chat
  request's `protocol.Request.Native`, such as `{"temperature":0}` for a repeatable transcript;
  empty sends none. The format refuses it as it refuses any request's `Native`, and route mode
  refuses any, before anything is sent. `Native` stays the route's form fields, which chat mode
  refuses.
- `ai.IncompleteTranscriptError.Text`, the incomplete chat reply's text as far as it went, or
  empty when it carried none, so a caller can keep the part of a capped transcript before a
  repetition loop. It may end mid-word; `Error` doesn't include it.
- `ai.IncompleteTranscriptError.Usage`, the tokens the incomplete chat reply took, as a completed
  `ai.Transcription`'s `Usage` counts them, or zero when the reply gave none, so a caller counts
  a capped transcript's tokens too.

### Changed

- `ai.TranscriptionInstruction` is Gemma 4's model card's transcription prompt: the request to
  transcribe the clip, in the given language or else in its original language, then the card's
  formatting instructions, no newlines and numbers as digits.
- `ai.IncompleteTranscriptError`'s text for a reply stopped at its output token bound names the
  request's `MaxOutputTokens` beside the engine's default bound.

## [v0.4.0] - 2026-11-19

This release adds a public fake model endpoint for tests, `aitest`, which any module's tests can
use, a helper that reads a response's text, and a transcription mode that reads and writes as a
name.

### Added

- `protocol.Response.OutputText`, the response's text: every `output_text` part of every message
  item in `Output`, in order, joined with nothing between. Refusal, reasoning, and function call
  content add nothing; a response with none returns "".
- `ai.Client.TranscriptionMode`, the mode the Client was built with, `TranscribeRoute` by
  default.
- `ai.TranscriptionMode.String`, `MarshalText`, and `UnmarshalText`, which name the modes `route`
  and `chat`. `String` prints an unknown mode as `TranscriptionMode(7)`, and `MarshalText`
  refuses it, as `New` does. `UnmarshalText` refuses any other name, the empty one and a number
  included, with an error naming it and both modes, leaving the mode unchanged.
- `aitest`, a fake OpenAI-compatible model endpoint for tests, on the standard library alone.
  `Serve` starts a loopback `Endpoint`, closed when the test ends, that records every request in
  order (`Endpoint.Requests`) and answers each route with the function `Routes` gives: Chat
  Completions, embeddings, transcriptions, and models, each given its request decoded and its
  arrival number on the route, and any other path below `/v1`, such as `messages` or
  `responses`, as a `RawRequest`. A route without a function answers 404 with an OpenAI-style
  error body, and a body its route can't decode answers 400.
- `aitest`'s replies. `ChatReply` is text or a refusal, with its reasoning (`Reasoning`, sent as
  `reasoning_content`), finish reason, and usage, its reasoning tokens (`ReasoningTokens`) sent
  as `completion_tokens_details.reasoning_tokens`. It is written as a `chat.completion`, or
  streamed as chunks when the request asks, the reasoning in a delta ahead of the text, and it
  can break off mid-stream (`BreakAfter`). `EmbeddingsReply`, `TranscriptionReply`, and
  `ModelsReply` are each written in their route's wire shape. `ErrorReply` is an OpenAI-style
  error of any status, its Retry-After written as given. `RawReply` writes a status, headers, and
  a JSON body or server-sent event `Frame`s, each flushed on its own. A `Gate` (`Hold`) can hold a
  streamed `ChatReply` or a `RawReply`'s frames after a given piece of text or frame
  (`HoldAfter`), with everything before it flushed, until the gate lets it go; a held stream ends
  when its request's context does.
- `aitest.Gate`, which parks requests inside route functions, and holds streams, until the test
  lets them go (`Release`, `Open`) or their context ends. `Await` blocks the test until n
  requests are parked, failing it after ten seconds, and `Parked` counts them. Its zero value is
  ready to use.

### Changed

- `Options.StreamIdleTimeout`'s documentation says it also bounds the wait for a stream's first
  bytes, so a reasoning model needs a bound above its time to first token. Its behavior is
  unchanged.
- go-ai's own tests run against `aitest`, and `internal/aitest` keeps only the format-test kit:
  its assertions, testdata reader, and token counter. Its fixed-reply test server is deleted.
  Chat-mode `Transcribe` reads its transcript with `Response.OutputText`, with the same result.

## [v0.3.0] - 2026-11-18

### Added

- `ai.Model.Native`, each entry of the endpoint's model list as the endpoint sent it, the whole
  JSON object, id and all, so a caller can read members go-ai has no field for, such as vLLM's
  `root` and `max_model_len`, or llama.cpp's router's `status`.

## [v0.2.0] - 2026-11-18

This release conforms each format to its own spec: a format declares the framing its replies
stream in, types every refusal it makes before sending, and sends or refuses each reasoning effort
and token cap as its spec has it. It also gives each format a profile, its `Options`, in which a
deployment that departs from the spec declares its gaps. The zero value is the spec. A declared
gap is refused before sending, as an `UnsupportedError` with `Declared` true, or, for
`allowed_tools`, narrowed to the allowed tools. Each field is backed by a reply recorded from the
deployment it was seen on, vLLM 0.34.0 or Azure AI Foundry. go-ai ships no loader and no presets.

### Added

- `format.EventStream`, the framing a streamed reply arrives in: its media type and a
  `WireEventReader` of a body's `WireEvent`s, each the framing's `Type` and its `Data`.
  `format.SSE` is the server-sent event stream, the one every format here streams in.
- `format.UnsupportedError`, the type of every refusal a format makes while it encodes a request,
  before anything is sent or any token is fetched, matched with `errors.As` through the format's
  and the client's wrapping. It names the `Format`, the refused `Feature` and its `Value`, and
  whether the refusal is of a gap a deployment's profile declares (`Declared`) or of one the
  format's spec has (`Declared` false). Each refusal's message is unchanged.
- The reasoning efforts `protocol.ReasoningEffortMinimal` and `protocol.ReasoningEffortMax`. An
  effort is the protocol's when an implemented format's spec defines it. Chat Completions sends
  all seven as `reasoning_effort`; Open Responses refuses `minimal` and `max`, and Messages
  `minimal`, which their specs lack. Messages sends `max` as `output_config.effort` with adaptive
  thinking.
- `responses.MinMaxOutputTokens`, 16, the Open Responses spec's least `max_output_tokens`, below
  which the format refuses a `MaxOutputTokens`.
- `protocol.Request.ParallelToolCalls`, whether the model may call several tools in one turn; nil
  leaves it to the endpoint. Chat Completions and Open Responses send it as
  `parallel_tool_calls`, and Messages sends false as `tool_choice`'s
  `disable_parallel_tool_use`. A `Native` member that would set the same is refused as a clash.
- `protocol.Response.ID` and `Model`, the reply's id and the model that answered, decoded by
  every format, whole and streamed; the `Accumulator` keeps the created response's where the
  terminal one leaves them empty.
- `protocol.Usage.InputTokensDetails.CachedTokens`, the input tokens served from the endpoint's
  cache, read from Chat Completions' `prompt_tokens_details`, Open Responses'
  `input_tokens_details`, and Messages' `cache_read_input_tokens`.
- `protocol.ReasonContextWindow`, `go-ai:context_window`, a reply cut off by the model's context
  window, a client extension the spec defines no reason for. Messages reports its
  `model_context_window_exceeded` stop reason as it.
- `completions.Options`, the Chat Completions profile: `RefusedEfforts` (`refused_efforts`), the
  reasoning efforts the deployment refuses; `NoToolChoiceRequired` (`no_tool_choice_required`),
  which refuses `tool_choice` `required` and an `allowed_tools` choice of mode `required`; and
  `NoAllowedTools` (`no_allowed_tools`), which narrows an `allowed_tools` choice to its tools,
  in the request's order, its mode sent as a plain tool choice.
- `responses.Options` gains `RefusedEfforts` (`refused_efforts`) and `NoAllowedTools`
  (`no_allowed_tools`), as Chat Completions has them.
- `messages.Options`, the Messages profile: `RefusedEfforts` (`refused_efforts`), the reasoning
  efforts the deployment refuses or ignores.
- A declared gap's refusal is an `UnsupportedError` with `Declared` true, its `Feature`
  `reasoning effort` or `tool choice`. An effort a format's spec lacks stays the spec's refusal,
  `Declared` false, listed or not.
- `protocol.ReasoningEffort.UnmarshalText`, which accepts only the seven protocol efforts, so a
  mistyped entry in a profile's `refused_efforts` fails to decode.
- Each `Options` decodes from JSON under its snake_case names only, and a caller decoding a
  profile strictly, with json/v2's `RejectUnknownMembers(true)`, gets an error for an unknown
  member.

### Changed

- **Breaking:** `completions.New` and `messages.New` take their format's `Options`, as
  `responses.New` does. `completions.New(completions.Options{})` and
  `messages.New(messages.Options{})` send what `completions.New()` and `messages.New()` sent.
- **Breaking:** `responses.Options` decodes from JSON only under its snake_case names, so
  `ResendReasoningText` is `resend_reasoning_text`, matched case-sensitively; a profile that
  named it `ResendReasoningText`, or in another case, no longer sets it.
- **Breaking:** `protocol.ReasoningEffort` decodes from JSON or text only as one of the seven
  protocol efforts, and refuses any other name, the empty one included, where it took any string.
- **Breaking:** `format.Format` requires `EventStream`. The client asks for its media type in a
  streamed request's Accept header and reads the reply only through its reader, never reading the
  reply's Content-Type; it no longer hard-codes server-sent events.
- **Breaking:** `format.StreamDecoder.Decode` takes a `format.WireEvent` in place of the event's
  data alone. An exception the endpoint reports in the stream reaches the decoder as an event,
  which closes the stream with `protocol.ErrorEvent` and then `protocol.ResponseFailed`.
- **Breaking:** the token-cap minimum is each format's. `Request.Validate` refuses only a
  negative `MaxOutputTokens`, no longer one of 1 to 15; Open Responses refuses a cap below its
  spec's 16 as an `UnsupportedError` prefixed `responses:`, Messages sends any positive cap and
  still requires one, and Chat Completions sends any.
- **Breaking:** `format/messages` sends the system and developer messages that lead the input in
  the top-level `system`, after the instructions, and refuses one after the conversation has
  begun, which Messages has no place for, where it sent each as a system message where it stood.
- **Breaking:** a format's refusal is a `*format.UnsupportedError`, a `Native` member's clash
  among them, as the feature `native member`. A caller that matched a refusal by its text
  still can; one that matched the protocol's refusal of a cap of 1 to 15 gets the Open Responses
  format's instead.
- Each format's unit tests also run against the gap replies recorded from vLLM 0.34.0, in a new
  set beside the vLLM 0.33.0 one, which is unchanged, and from Azure AI Foundry gpt-oss-120b's
  refusal of `tool_choice` `required`: each recorded gap reaches the caller as recorded under the
  zero profile. Declared, a refused effort or `tool_choice` `required` is refused before sending,
  `allowed_tools` is narrowed to the allowed tools, and reasoning text is resent.
- `format/messages` sends a reasoning summary as adaptive thinking's display `summarized`, where
  it dropped the summary, and reads `thinking_tokens` as reasoning tokens.
- `format/messages` accepts several `message_delta` events in a stream, keeping the last
  stop_reason given and each cumulative usage count, so the last item's status waits for
  `message_stop`.
- `format/completions` makes `response.created` at the first chunk that claims the reply, or at
  the stream's end, so it bears the reply's id and model past a leading chunk of no id and no
  choices.
- **Breaking:** `format/messages` reports the `model_context_window_exceeded` stop reason as
  `protocol.ReasonContextWindow`, where it reported `protocol.ReasonMaxOutputTokens`.

### Removed

- **Breaking:** `protocol.MinMaxOutputTokens`. The minimum is Open Responses' alone, now
  `responses.MinMaxOutputTokens`.

### Fixed

- `format/responses` skips a reply's output item of a type the protocol has no form for, such as
  a hosted tool's call, and a message's content part that isn't an output part, whole and
  streamed, where it failed the decode. The items and parts after them take the indexes they
  would have without them.

## [v0.1.1] - 2026-11-17

This release fixes two stream decoders that rejected Azure AI Foundry's streams, and reads the
reasoning tokens Foundry's gpt-oss-120b reports.

### Fixed

- `format/completions` accepts a stream chunk with no id and no choices, such as a leading chunk
  that carries only the content filter's verdict on the prompt: the chunk neither sets the
  stream's id nor is checked against it. The stream's id is the first id a chunk carries, and a
  chunk with another id is still an error.
- `format/responses` accepts a reasoning item added with `encrypted_content`, which the spec
  allows to be incomplete while the item is in progress. The `OutputItemAdded` event carries no
  encrypted content; the `OutputItemDone` event's item holds `output_item.done`'s in the envelope,
  and the folded Response the terminal response's, as before.
- `format/completions` reads a usage's `reasoning_tokens` at its top level, beside
  `completion_tokens`, as gpt-oss-120b on Azure AI Foundry gives them, when
  `completion_tokens_details` gives none, unstreamed and streamed; a count under
  `completion_tokens_details` still wins. Such a reply's reasoning tokens had decoded as 0.

### Changed

- The integration tier reads an optional `AI_<ROLE>_MODEL`, which names the role's model for an
  endpoint that lists more than one, such as a cloud account's whole catalog. With it set, a
  scenario sends to that model, and the models scenario wants at least one model listed.
- The integration tier gains a streamed text scenario on the vision role, through Chat Completions
  and Open Responses.
- The Chat Completions and Open Responses unit tests also run against replies recorded from Azure
  AI Foundry: Chat Completions from gpt-5-mini and gpt-oss-120b, and Open Responses from
  gpt-5-mini.
- CI runs jdx/mise-action v5.2.9.

## [v0.1.0] - 2026-11-12

The first release of go-ai's base module: a model client over the wire formats the model engines
serve natively, on the standard library alone. It is ported from spike-ai-pipeline-client v0.4.0
under go-ai's module path, with go-ai's own design; none of that module's versions precede this
one.

### Added

- `protocol`: Open Responses' item model, spec 2026-04-24, in its stateless subset, under the
  spec's names: `Request` with `Validate`, which refuses a `MaxOutputTokens` of 1 to 15 and a
  `Native` that isn't a JSON object of unique members before anything is sent; `Response`; the
  items, content parts, function tools, and tool choices; the closed set of streaming events;
  and `Accumulator`, which folds a stream into the `Response` an unstreamed request returns. Audio
  input is the client extension `go-ai:input_audio`.
- `format`: the `Format` contract a wire format meets, with `StreamDecoder` and
  `DecodeOpenAIError`.
- `format/completions`, `format/messages`, and `format/responses`: Chat Completions, Anthropic
  Messages, and Open Responses, each built by its typed constructor and each stating what it
  sends, refuses, drops, and normalizes. Reasoning goes back through `encrypted_content` under
  each format's envelope, `go-ai:<format>/v1:`; an envelope under another prefix is dropped on
  encode. `completions` reads a reply's reasoning from `reasoning_content` or `reasoning`.
  `messages` refuses a request with no `MaxOutputTokens` or with audio input.
  `responses.Options.ResendReasoningText` sends a reasoning item's text back for an endpoint that
  gives no `encrypted_content`.
- The root package `ai`: `New(baseURL, httpClient, wireFormat, Options)`, which panics by name on
  a nil HTTP client or format and returns an error for an unusable base URL, retry policy,
  header, or transcription mode. `Options` holds the query, the `TokenSource`, fixed request
  headers in `Header`, the `RetryPolicy`, `StreamIdleTimeout`, and `TranscriptionMode`; its zero
  value sets none of them and transcribes through the route.
- `Client.Generate`, and `Client.GenerateStream`, a lazy `iter.Seq2` of streaming events read in
  the caller's loop with no goroutine, which cancelling the context closes. With
  `StreamIdleTimeout` set, a read of a started stream that gets no bytes for that long ends it
  with an error matching `io.ErrUnexpectedEOF` and `os.ErrDeadlineExceeded`.
- `Client.Embed`, which sends an `EmbeddingRequest`'s batch as one request and places each vector
  by its reply index; and `Client.Models`, a GET of the endpoint's model list. Both go to the
  OpenAI-compatible routes whatever the Client's format.
- `Client.Transcribe`, which opens the `TranscriptionRequest`'s clip once per attempt. In
  `TranscribeRoute`, the default, it streams the clip to the OpenAI-compatible transcription
  route without holding it whole. In `TranscribeChat`, for an endpoint whose audio model has no
  transcription route, it sends the clip as input audio beside an instruction, the request's
  `Prompt` or `TranscriptionInstruction`'s, in one request through the Client's format, which
  must carry audio, as Chat Completions does. Like the route, it returns a whole transcript or an
  error: a reply that isn't completed, such as one stopped at the engine's output token bound, is
  an `IncompleteTranscriptError`, not retried.
- Retry, opt-in through `Options.Retry`: Generate, a stream before it starts, Embed, Models, and
  Transcribe are sent again on a 408, 429, 502, 503, or 504 reply or a connection failure before
  any reply, after a full-jitter backoff that a Retry-After replaces. A wait past `MaxDelay` or
  the context's deadline returns the last error at once. `APIError` carries the reply's
  `RetryAfter` as a duration.
- The integration tier, behind the `integration` build tag, run by `mise run integration` against
  the endpoints `AI_AGENT_BASE_URL`, `AI_VISION_BASE_URL`, `AI_AUDIO_BASE_URL`,
  `AI_EMBEDDING_BASE_URL`, and `AI_TRANSCRIPTION_BASE_URL` name; a scenario whose variable is
  unset skips. Each format's unit tests run against replies recorded from llama.cpp b11669 and
  vLLM 0.33.0.
- The check holds the base module to the standard library: a strict depguard rule over every Go
  file, and an assertion that `go.mod` has no `require`. `mise run upgrade` moves the go
  directive and the mise tools to their latest.
- The release workflow, which makes a GitHub release from `CHANGELOG.md` for a `v*` tag and from
  `tools/infer/CHANGELOG.md` for a `tools/infer/v*` tag.

[Unreleased]: https://github.com/standards-lab/go-ai/compare/v0.7.0...HEAD
[v0.7.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.7.0
[v0.6.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.6.0
[v0.5.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.5.0
[v0.4.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.4.0
[v0.3.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.3.0
[v0.2.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.2.0
[v0.1.1]: https://github.com/standards-lab/go-ai/releases/tag/v0.1.1
[v0.1.0]: https://github.com/standards-lab/go-ai/releases/tag/v0.1.0
