# infer

A command-line client for model endpoints. `infer` lists models, chats, embeds, counts tokens, and
transcribes through go-ai, in Chat Completions, Anthropic Messages, or Open Responses, with no Go
program of your own.

```sh
go install github.com/standards-lab/go-ai/tools/infer/cmd/infer@v0.4.1
```

## Quick use

```sh
export INFER_BASE_URL=http://localhost:8000/v1

infer models                                  # each model ID, one per line, a tab and its root where listed
infer chat "Is 1009 prime?"                   # the reply, streamed; its summary on stderr
infer embed "first passage" "second passage"  # one JSON vector per input, one per line
infer tokenize "first passage"                # the input's token count
infer transcribe --mode chat clip.wav         # the transcript
```

New to `infer`? The [quick start](docs/quick-start.md) walks through each command with real
output, and ends with the common failures and their fixes. This README is the reference.

## Commands

| Command | Input | stdout | stderr |
| --- | --- | --- | --- |
| `models` | none | each model ID, in the endpoint's order, followed by a tab and the entry's `root` where the listing carries one | |
| `chat` | the prompt: the arguments joined by spaces, or stdin | the reply's text | the reply's status, usage, and reasoning item count |
| `embed` | each argument, or each line of stdin | one JSON array per input, in input order | the token usage |
| `tokenize` | each argument, or each line of stdin | one token count per input, in input order | the model's most tokens, when the endpoint reports it |
| `transcribe` | one audio file, `.wav` or `.mp3` in chat mode | the transcript | the token usage |
| `version` | none | the installed module version | |

`infer` alone, or `--help` on any command, prints help. Help and `version` read no
configuration.

## Configuration

Each run talks to one endpoint, in one format. A flag wins over its variable, even when given
empty. Root flags work before or after the command.

| Flag | Variable | Default | Used by |
| --- | --- | --- | --- |
| `--base-url` | `INFER_BASE_URL` | none; required | every command but `version` |
| `--format` | `INFER_FORMAT` | `completions` | every command but `version` |
| `--model` | `INFER_MODEL` | the one model the endpoint lists | chat, embed, tokenize, transcribe |
| `--profile` | `INFER_PROFILE` | none: each format's spec | chat, transcribe |
| `--embedding-profile` | `INFER_EMBEDDING_PROFILE` | none: every input sent as given | embed, tokenize |
| `--retries` | `INFER_RETRIES` | `3` attempts | every command but `version` |
| `--retry-base-delay` | `INFER_RETRY_BASE_DELAY` | `500ms`, at most `--retry-max-delay` | every command but `version` |
| `--retry-max-delay` | `INFER_RETRY_MAX_DELAY` | `30s` | every command but `version` |
| `--idle-timeout` | `INFER_IDLE_TIMEOUT` | `0`: no bound | chat |
| `--mode` | `INFER_TRANSCRIPTION_MODE` | `route` | transcribe |
| | `INFER_TOKEN` | none | every command but `version` |
| | `INFER_HEADER` | none | every command but `version` |

- `--base-url` is the API root, `/v1` included.
- `--format` is `completions`, `messages`, or `responses`. `models`, `embed`, `tokenize`, and
  route-mode `transcribe` use the OpenAI-compatible routes whatever the format.
- `INFER_SHUTDOWN_TIMEOUT` bounds shutdown, as go-core's lifecycle setting.

A missing or invalid setting exits 2 before anything is sent. The message names the flag and its
variable.

### The profile

A deployment can depart from a format's spec, refusing an effort the spec has, for example. Its
profile declares those gaps, so infer refuses them before sending. `--profile` takes a JSON
object keyed by `completions`, `messages`, or `responses`, each member that go-ai format's
`Options` under their JSON names. infer uses the member of the format in use. An unknown name or
a bad value exits 2.

```text
$ export INFER_PROFILE='{"responses":{"refused_efforts":["none"]}}'
$ infer --format responses chat --reasoning none "Say hello."
infer chat: --reasoning: responses: reasoning effort none is refused by the deployment, as its profile declares; declared by --profile (INFER_PROFILE)
```

A refusal ending in `declared by --profile (INFER_PROFILE)` is the profile's. Without that
ending, it is the format's spec's own.

### The embedding profile

A retrieval model can embed a search query and a stored document differently, as e5 reads
`query: ` before a query and `passage: ` before a document. `embed` and `tokenize` take
`--input-type`, `none` (the default), `query`, or `document`, and send it in the convention the
embedding profile declares for it. `--embedding-profile` takes a JSON object, go-ai's
`EmbeddingProfile` under its JSON names: each declared type's `prefix`, put before every input,
and `native`, members merged into the request body. infer ships no profile of its own.

```sh
export INFER_EMBEDDING_PROFILE='{"input_types":{"query":{"prefix":"query: "},"document":{"prefix":"passage: "}}}'
infer embed --input-type document "first passage"   # sends "passage: first passage"
infer embed --input-type query "where is it?"       # sends "query: where is it?"
```

With no profile, or for a type the profile declares nothing for, the inputs are sent as given.
An unknown `--input-type`, or a profile with an unknown name or a bad value, exits 2.

### Credentials

Credentials have no flag, so they never appear in a command line or a shell history.

- `INFER_TOKEN` is sent as the bearer token.
- `INFER_HEADER` holds headers for an endpoint that takes its key in a header of its own, such as
  a gateway's `api-key`. Write one `Name: value` per line. It refuses `Authorization`,
  `Content-Type`, and `Accept`, which go-ai sets, and never echoes a value in an error.

```sh
export INFER_BASE_URL=https://gateway.example/agent/v1
export INFER_HEADER='api-key: …'
```

### The model

With no `--model`, `chat`, `embed`, `tokenize`, and `transcribe` list the endpoint's models and send
to the one listed. An endpoint that serves one model, such as one vLLM instance or a gateway's
per-purpose `/<alias>/v1`, needs no `--model`. An endpoint that lists several, or none, exits 1 and
asks for `--model`.

### Retries

infer retries by default: each request is sent at most 3 times, the first wait at most 500ms,
doubling, and no wait longer than 30s. The three flags set go-ai's
[retry policy](../../docs/features.md#retries), which says what is retried and how long each wait
is:

- `--retries` is `MaxAttempts`. It counts every attempt, so `3` retries twice, and `1` or `0`
  sends once.
- `--retry-base-delay` is `BaseDelay`, the cap on the first wait, which doubles for each retry.
- `--retry-max-delay` is `MaxDelay`, the cap on every wait and the longest Retry-After waited for.

Each flag overrides its default alone. A `--retry-max-delay` below 500ms caps the default base
delay at it; a `--retry-base-delay` above 30s needs a `--retry-max-delay` at least as long.

```sh
infer --retries 1 chat "Say hello."                 # send once, no retry
infer --retries 5 --retry-max-delay 10s chat "Say hello."
```

## chat

`chat` streams the reply by default. Its flags:

| Flag | What it does |
| --- | --- |
| `--stream=false` | Sends one request and writes the whole reply. |
| `--instructions` | Guides the model, ahead of the prompt. |
| `--image` | Attaches an image: a file, sent inline, or an `http(s)` URL, sent as given. Repeatable. |
| `--reasoning` | The reasoning effort: `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max`. `responses` refuses `minimal` and `max`, and `messages` `minimal`. |
| `--max-tokens` | The most tokens generated, reasoning included; 16 or more with `--format responses`. Required with `--format messages`. |
| `--native` | A JSON object merged into the request, for engine parameters the flags don't cover, such as `'{"temperature": 0.2}'`. It can't set what a flag sets. |
| `--idle-timeout` | Ends a stream that sends nothing for this long. |

The summary on stderr:

```text
status: completed
usage: 78 input tokens, 38 output tokens (27 reasoning), 116 total tokens
reasoning items: 1
```

Reasoning tokens are part of the output tokens. When the endpoint reports none but the reply
holds a reasoning item, as through `messages`, which doesn't count them, the usage line says
`(reasoning not reported)`. With neither, it has no parenthesis. A reply that isn't completed
keeps the text already written, prints its summary, and exits 1.

## tokenize

`tokenize` counts each input in the model's own tokenizer, special tokens included, so a count is
what embedding the same input with the same `--input-type` takes. It sends one request per input
to the endpoint's `tokenize` route, below `--base-url`. vLLM serves that route at its server root,
not below `/v1`, so against vLLM itself give `--base-url` without `/v1`; a gateway that forwards
the route serves it below its API root.

```sh
infer --base-url http://localhost:8003 tokenize --input-type document "first passage"
```

## transcribe

`--mode route`, the default, uploads the file to the endpoint's transcription route. `--mode
chat` sends it as input audio in a chat request, for an audio model with no transcription route.
Chat mode needs a format that carries audio, so it works with `completions` and not `messages`.

An endpoint with no route answers 404. infer suggests `--mode chat` but never switches on its
own, because a 404 can also mean a wrong base URL.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success. |
| 1 | A failure past the command line: the endpoint's error, a model infer can't choose, a reply that isn't completed, an idle stream, a file that can't be read, or `--mode chat` through a format that carries no audio. |
| 2 | Help, or a usage error: an unknown command or flag, a missing or invalid setting, no input, or a chat request go-ai refuses before sending. |

A failure is reported once on stderr, prefixed with the command, as in `infer chat: …`.

## Standard

`infer` is a CLI of
[Go Elemental](https://github.com/standards-lab/architecture/blob/main/standards/go-elemental/README.md),
laid out from [go-cli-sdk-template](https://github.com/standards-lab/go-cli-sdk-template). Its
module requires go-ai v0.7.0, go-cli-sdk v0.5.0, and go-core v0.15.0, and nothing else. A
depguard rule holds every file, tests included, to the standard library, go-ai's public
packages, go-cli-sdk, go-core, and infer's own packages.

`github.com/standards-lab/go-ai/tools/infer` is a module of its own, released on
`tools/infer/v<semver>` tags, with its changes in [CHANGELOG.md](CHANGELOG.md). Importing go-ai
never fetches what `infer` requires.

## Development

The repository's [mise](https://mise.jdx.dev) tasks cover both modules and run from the
repository root:

```sh
mise run check        # build, vet, format, fix, tidy, test, and lint every module, then lint-context, lint-references, and lint-secrets; writes nothing
mise run build        # build infer into the repository root's bin/
mise run fmt          # format all Go source
mise run tidy         # run go mod tidy in every module
mise run integration  # run every module's integration tier against the AI_*_BASE_URL endpoints
```

`currency`, `upgrade`, and the agent profile's tasks cover this module too, as
[go-ai's Development](../../README.md#development) says.

The unit tier runs the app in process against loopback endpoints and asserts what each command
sends and writes. Each package's tests sit in its `test/` directory as an external test package,
in `internal/app/test/` and `internal/apptest/test/`, and `internal/app`'s tests take their graph
fixtures from `internal/apptest`. `cmd/infer` has no unit tests; the integration tier runs it.

The integration tier builds `cmd/infer` and runs it against live endpoints. It reads the same
role variables as [go-ai's tier](../../README.md#development), mapping each role's
`AI_<ROLE>_BASE_URL`, `AI_<ROLE>_TOKEN`, `AI_<ROLE>_HEADER`, `AI_<ROLE>_MODEL`, and
`AI_<ROLE>_PROFILE` onto `INFER_BASE_URL`, `INFER_TOKEN`, `INFER_HEADER`, `INFER_MODEL`, and
`INFER_PROFILE`:

| Variable | Scenarios |
| --- | --- |
| `AI_AGENT_BASE_URL` | chat, streamed and not, in every format, and an incomplete reply |
| `AI_VISION_BASE_URL` | an image chat in every format, and `--reasoning none` and `low` |
| `AI_AUDIO_BASE_URL` | `transcribe --mode chat` |
| `AI_EMBEDDING_BASE_URL` | `embed` |
| `AI_TRANSCRIPTION_BASE_URL` | route-mode `transcribe` |

Every role also runs `models`. A role whose variable is unset skips. A credentials scenario
against a loopback endpoint always runs, and checks that the token and header arrive and that no
log shows them. A run refused for a gap the role's profile declares skips its scenario. The
suite sends go-ai's `integration/testdata` media, so it runs from a checkout; where that directory
is absent, a scenario that sends a medium skips, naming it.
`mise run integration` fills an unset `AI_<ROLE>_TOKEN` from the committed `fnox.toml`'s
`AI_GATEWAY_TOKEN`, as [go-ai's Secrets](../../README.md#secrets) says.

## License

[Apache License 2.0](../../LICENSE).
