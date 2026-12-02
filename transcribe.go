package ai

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/protocol"
)

const transcriptionsRoute = "audio/transcriptions"

// TranscriptionMode is how a Client transcribes: through the endpoint's transcription route, or
// as a chat request in the Client's format. It is set in Options.TranscriptionMode.
type TranscriptionMode int

// The modes a Client transcribes in.
const (
	// TranscribeRoute uploads the clip to the endpoint's OpenAI-compatible transcription route,
	// whatever format the Client speaks, streaming it as it is sent, never held whole. It is the
	// zero value. Prompt goes to the route as its prompt field, a decoding hint whose effect is
	// the endpoint's.
	TranscribeRoute TranscriptionMode = iota
	// TranscribeChat sends the clip to the model as a chat request in the Client's format, for
	// an endpoint with no transcription route, such as vLLM serving Gemma 4: one user message of
	// an instruction and then the clip as an InputAudio part, the order Gemma 4's model card
	// gives, through the format's route, as Generate sends. It needs a format that carries
	// audio, which today is Chat Completions; Messages refuses audio, and Transcribe refuses the
	// request before anything is sent. It reads the clip whole, as the request's body holds it.
	// Prompt is the instruction, in place of TranscriptionInstruction's. As the route does, it returns a whole transcript or an error: a
	// reply the model didn't complete is an *IncompleteTranscriptError.
	TranscribeChat
)

var transcriptionModeNames = [...]string{TranscribeRoute: "route", TranscribeChat: "chat"}

// String returns the mode's name, "route" or "chat", or, for an unknown mode, its number in
// the form TranscriptionMode(7), as fmt prints a value it has no name for.
func (m TranscriptionMode) String() string {
	if m < 0 || int(m) >= len(transcriptionModeNames) {
		return fmt.Sprintf("TranscriptionMode(%d)", int(m))
	}
	return transcriptionModeNames[m]
}

// MarshalText encodes the mode by name, "route" or "chat", so a mode in a JSON or other text
// configuration reads as its name rather than its number. An unknown mode is an error, as New
// refuses it.
func (m TranscriptionMode) MarshalText() ([]byte, error) {
	if m < 0 || int(m) >= len(transcriptionModeNames) {
		return nil, fmt.Errorf("ai: unknown transcription mode %d", int(m))
	}
	return []byte(transcriptionModeNames[m]), nil
}

// UnmarshalText decodes a mode by name, accepting only "route" and "chat" and refusing any
// other name, the empty one and a number included, with an error that names it and the modes
// accepted. It is strict so that a mistyped mode in a configuration fails to decode instead of
// silently choosing the route.
func (m *TranscriptionMode) UnmarshalText(text []byte) error {
	i := slices.Index(transcriptionModeNames[:], string(text))
	if i < 0 {
		return fmt.Errorf("ai: unknown transcription mode %q, want one of %s", text, strings.Join(transcriptionModeNames[:], ", "))
	}
	*m = TranscriptionMode(i)
	return nil
}

// TranscriptionInstruction returns the instruction a chat-mode Transcribe gives the model when
// the request has no Prompt: Gemma 4's model card's transcription prompt. With a language, it
// names it as given, as Language holds it, so "English" reads as the model card has it:
//
//	Transcribe the following speech segment in English into English text.
//
//	Follow these specific instructions for formatting the answer:
//	* Only output the transcription, with no newlines.
//	* When transcribing numbers, write the digits, i.e. write 1.7 and not one point seven, and write 3 instead of three.
//
// With none, it asks for the clip's original language, before the same formatting instructions:
//
//	Transcribe the following speech segment in its original language into text.
func TranscriptionInstruction(language string) string {
	ask := "Transcribe the following speech segment in its original language into text."
	if language != "" {
		ask = "Transcribe the following speech segment in " + language + " into " + language + " text."
	}
	return ask + transcriptionFormatting
}

const transcriptionFormatting = "\n\nFollow these specific instructions for formatting the answer:\n" +
	"* Only output the transcription, with no newlines.\n" +
	"* When transcribing numbers, write the digits, i.e. write 1.7 and not one point seven, and write 3 instead of three."

// TranscriptionRequest asks an audio model for the text of a clip. Transcription sits outside
// the protocol: in the Client's TranscriptionMode, it goes to the OpenAI-compatible
// transcription endpoint whatever format the Client speaks, an endpoint without the route
// answering with an *APIError, or to the model as a chat request in the Client's format.
//
// The transcription route's other form fields are not typed. response_format is always json,
// the one llama.cpp answers (it refuses text, srt, verbose_json, and vtt), so the reply
// carries no timestamps, and timestamp_granularities, which only verbose_json honors, has
// nothing to shape. temperature and max_tokens, which llama.cpp passes to its chat completion,
// and stream, which changes the reply's shape, are left to Native; in TranscribeChat,
// MaxOutputTokens bounds the reply, and sampling such as temperature goes through ChatNative.
type TranscriptionRequest struct {
	// Model is the audio model's id. It is required.
	Model string
	// Open opens the clip. It is required. Transcribe calls it once per attempt, so again for
	// each attempt a RetryPolicy makes, and closes what it returns once the attempt is done
	// with it; Transcribe reads nothing of it after returning. In TranscribeRoute, the attempt
	// reads the clip as it uploads it, never holding it whole; in TranscribeChat, it reads the
	// clip whole, as the chat request's body holds it.
	Open func(ctx context.Context) (io.ReadCloser, error)
	// FileName names the clip, such as "clip.wav". It is required. In TranscribeRoute it names
	// the file part of the upload, as the endpoint takes the clip as a file. In TranscribeChat
	// its extension, in any case, gives the clip's protocol.AudioFormat: .wav or .mp3.
	FileName string
	// Language is the clip's language, when the caller knows it; empty sends none. In
	// TranscribeRoute it is the route's language field, such as "en", which llama.cpp adds to
	// its transcription instruction as a hint. In TranscribeChat, TranscriptionInstruction names
	// it, as given, in the instruction when Prompt is empty, so a name such as "English" reads as
	// the instruction means it where a code such as "en" doesn't, and it has no effect when
	// Prompt is set.
	Language string
	// Prompt guides the transcription; empty sends none. In TranscribeRoute it is the route's
	// prompt field, a decoding hint whose effect is the endpoint's: OpenAI reads it as preceding
	// context, while llama.cpp sends it to the model in place of its own transcription
	// instruction. In TranscribeChat it is the instruction the model is given before the clip,
	// in place of TranscriptionInstruction's.
	Prompt string
	// Native is the native tier of TranscribeRoute: form fields sent as they are beside the
	// typed ones, for a feature of the endpoint the typed fields don't cover, such as
	// temperature. Each key goes out as a field once per value, keys in sorted order and each
	// key's values in order, after the typed fields and before the file. Its fields mean what
	// the endpoint makes them mean; one that changes the reply's shape, such as stream, makes a
	// reply Transcribe can't decode. A key that clashes with a field the typed fields set is
	// refused: model, response_format, and file always, and language and prompt when Language
	// and Prompt are set. So is an empty key, which names no field. TranscribeChat sends no
	// form, so it refuses a request with any before anything is sent; its native tier is
	// ChatNative.
	Native url.Values
	// ChatNative is the native tier of TranscribeChat: a JSON object sent as the chat request's
	// protocol.Request.Native, its members merged into the top level of the format's body as
	// they are, for a feature of the engine the typed fields don't cover, such as sampling:
	// {"temperature":0} makes a transcript repeatable. Empty sends none. The format refuses it
	// as it refuses any request's Native, before anything is sent. TranscribeRoute sends no
	// JSON body, so it refuses a request with any before anything is sent; its native tier is
	// Native.
	ChatNative jsontext.Value
	// MaxOutputTokens bounds the tokens of the model's reply in TranscribeChat; zero sends none,
	// leaving the bound to the engine, and a negative bound is refused before anything is sent.
	// It is the chat request's protocol.Request.MaxOutputTokens, so it goes out in the format's
	// own field, such as Chat Completions' max_completion_tokens. A reply that reaches the bound
	// before the transcript ends returns an *IncompleteTranscriptError with reason
	// max_output_tokens and no Transcription, so none of its partial text. TranscribeRoute has no
	// typed field for it, so a nonzero MaxOutputTokens is refused there before anything is sent;
	// the route's max_tokens, which llama.cpp honors, goes through Native.
	MaxOutputTokens int
}

// Transcription is an audio model's transcript of a clip.
type Transcription struct {
	// Text is the clip's transcript: the route's text, or in TranscribeChat, the reply's
	// output text.
	Text string
	// Usage counts the tokens the request took.
	Usage TranscriptionUsage
}

// TranscriptionUsage counts the tokens a transcription took, in the endpoint's names, which are
// protocol.Usage's: the clip and the instruction are input, the transcript output.
type TranscriptionUsage struct {
	// InputTokens is the tokens of the clip and the transcription instruction.
	InputTokens int
	// OutputTokens is the tokens of the transcript.
	OutputTokens int
	// TotalTokens is input and output tokens together.
	TotalTokens int
}

// Transcribe returns the transcript of req's clip, in the Client's TranscriptionMode. It sends
// through the one retry loop, as Generate does: each attempt calls the token source, then req.Open,
// and closes the clip once done with it. A clip that won't open, or whose read fails, is returned
// wrapped at once, not retried. A non-2xx reply is an *APIError; a transport failure or a cancelled
// ctx is returned wrapped. With an Options.Retry policy, a reply or failure the policy retries is
// sent again, with the clip opened again, and the last attempt's error is returned as it would be
// without one.
//
// In TranscribeRoute, the default, it uploads the clip to the endpoint's OpenAI-compatible
// transcription route, with the OpenAI-style error body's details on an *APIError. It refuses a nil
// request, one with no model, Open, or file name, a nonzero MaxOutputTokens, any ChatNative, and a
// Native key that is empty or clashes with a typed field, before the token source is called or
// anything is sent. Each attempt's upload streams: a goroutine writes the multipart form (the
// model, response_format json, the language and prompt when set, Native's fields, then the clip)
// into a pipe the request reads, so the clip is read as it is sent, never held whole, and goes
// chunked, its length unknown. Every attempt of one call sends the same form, its boundary
// included. An attempt ends only once that goroutine has, so it has stopped reading the clip: when
// the request ends first (a cancelled ctx, a transport failure, an early reply), the pipe is closed
// and the goroutine's next write fails. A clip whose Read blocks holds Transcribe until the Read
// returns.
//
// In TranscribeChat, it sends one request in the Client's format, to its route: Model, and one user
// message of the instruction as an InputText part, Prompt or else TranscriptionInstruction's, and
// then the clip as a protocol.InputAudio part, in the format FileName's extension gives, the order
// Gemma 4's model card gives, bounded by MaxOutputTokens when it is set, with ChatNative as its
// native tier. It reads the clip whole, as the request's body holds it. It needs a format that
// carries audio, which today is Chat Completions. It refuses a nil request, one with no model or
// Open, a FileName whose extension isn't .wav or .mp3, a negative MaxOutputTokens, any Native
// field, a ChatNative the format refuses, and a format that refuses audio, such as Messages, before
// the clip is opened, the token source is called, or anything is sent; an empty clip, which
// protocol.Request.Validate refuses, is refused once it is read, before it is sent. Text is the
// reply's output text, and Usage is the reply's usage. As the route returns a whole transcript or
// an error, so does chat mode: a reply whose status isn't completed, such as one the model stopped
// at its output token bound, returns an *IncompleteTranscriptError and no Transcription, and is not
// sent again.
func (c *Client) Transcribe(ctx context.Context, req *TranscriptionRequest) (*Transcription, error) {
	if req == nil {
		return nil, errors.New("ai: transcribe: no request")
	}
	var (
		t   *Transcription
		err error
	)
	if c.transcription == TranscribeChat {
		t, err = c.transcribeChat(ctx, req)
	} else {
		t, err = c.transcribeRoute(ctx, req)
	}
	if err != nil {
		return nil, fmt.Errorf("ai: transcribe: %w", err)
	}
	return t, nil
}

// See docs/design.md, "Implementation notes".
func (c *Client) transcribeRoute(ctx context.Context, req *TranscriptionRequest) (*Transcription, error) {
	fields, err := transcriptionFields(req)
	if err != nil {
		return nil, err
	}
	blank := multipart.NewWriter(io.Discard)
	boundary, contentType := blank.Boundary(), blank.FormDataContentType()
	upload := func(ctx context.Context, _ http.Header) (io.Reader, func() error, error) {
		rc, err := req.Open(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("open clip: %w", err)
		}
		clip := &clipReader{r: rc}
		pr, pw := io.Pipe()
		form := multipart.NewWriter(pw)
		if err := form.SetBoundary(boundary); err != nil {
			_ = rc.Close()
			return nil, nil, err
		}
		uploaded := make(chan struct{})
		go func() {
			defer close(uploaded)
			pw.CloseWithError(writeTranscriptionForm(form, fields, req.FileName, clip))
		}()
		end := func() error {
			_ = pr.Close()
			<-uploaded
			_ = rc.Close()
			if clip.err != nil {
				return fmt.Errorf("upload: %w", clip.err)
			}
			return nil
		}
		return pr, end, nil
	}
	reply, err := c.fetch(ctx, http.MethodPost, transcriptionsRoute, upload, contentType, format.DecodeOpenAIError)
	if err != nil {
		return nil, err
	}
	return decodeTranscription(reply)
}

// See docs/design.md, "Implementation notes".
func (c *Client) transcribeChat(ctx context.Context, req *TranscriptionRequest) (*Transcription, error) {
	audioFormat, err := chatTranscription(req)
	if err != nil {
		return nil, err
	}
	probe := chatRequest(req, []byte{0}, audioFormat)
	if err := probe.Validate(); err != nil {
		return nil, err
	}
	if _, err := c.format.EncodeRequest(probe, make(http.Header)); err != nil {
		return nil, err
	}
	chat := func(ctx context.Context, header http.Header) (io.Reader, func() error, error) {
		rc, err := req.Open(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("open clip: %w", err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("read clip: %w", err)
		}
		r := chatRequest(req, data, audioFormat)
		if err := r.Validate(); err != nil {
			return nil, nil, err
		}
		body, err := c.format.EncodeRequest(r, header)
		if err != nil {
			return nil, nil, err
		}
		return bytes.NewReader(body), nil, nil
	}
	reply, err := c.fetch(ctx, http.MethodPost, c.format.Route(), chat, "application/json", c.format.DecodeError)
	if err != nil {
		return nil, err
	}
	resp, err := c.format.DecodeResponse(reply)
	if err != nil {
		return nil, err
	}
	if resp.Status != protocol.StatusCompleted {
		e := &IncompleteTranscriptError{Status: resp.Status, Text: resp.OutputText(), Usage: transcriptionUsage(resp.Usage)}
		if resp.IncompleteDetails != nil {
			e.Reason = resp.IncompleteDetails.Reason
		}
		return nil, e
	}
	return &Transcription{Text: resp.OutputText(), Usage: transcriptionUsage(resp.Usage)}, nil
}

func transcriptionUsage(u protocol.Usage) TranscriptionUsage {
	return TranscriptionUsage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, TotalTokens: u.TotalTokens}
}

// IncompleteTranscriptError is a chat-mode Transcribe's reply that isn't completed, so it holds
// part of a transcript at most: most often one incomplete because the model stopped at its
// output token bound, the request's MaxOutputTokens or, when it sets none, the engine's
// default. Transcribe returns it wrapped, with no Transcription, so callers reach it with
// errors.As. It is not retried: the same clip meets the same bound or filter again.
type IncompleteTranscriptError struct {
	// Status is the reply's status: protocol.StatusIncomplete, or any other but
	// protocol.StatusCompleted.
	Status protocol.Status
	// Reason is why the reply is incomplete, from its IncompleteDetails, or empty when it gave
	// none.
	Reason protocol.IncompleteReason
	// Text is the reply's text as far as it went, its output text, or empty when it carried
	// none. It is unfinished: it may end mid-word or inside a repetition loop, and the caller
	// decides what of it to keep. Error doesn't include it.
	Text string
	// Usage counts the tokens the request took, as a completed Transcription's Usage does: the
	// clip and the instruction as input, the unfinished transcript as output. It is zero when
	// the reply gave none. Error doesn't include it.
	Usage TranscriptionUsage
}

// Error reports the status and the reason, when the reply gave one, then what they mean and what
// the caller can do about it, such as:
//
//	transcript incomplete (status incomplete, reason max_output_tokens): the reply stopped at
//	its output token bound before the transcript ended; send a shorter clip, or raise the
//	request's MaxOutputTokens or, when it sets none, the engine's default bound
func (e *IncompleteTranscriptError) Error() string {
	status := string(e.Status)
	if status == "" {
		status = "none"
	}
	s := "transcript incomplete (status " + status
	if e.Reason != "" {
		s += ", reason " + string(e.Reason)
	}
	return s + "): " + e.cause()
}

func (e *IncompleteTranscriptError) cause() string {
	switch {
	case e.Status == protocol.StatusIncomplete && e.Reason == protocol.ReasonMaxOutputTokens:
		return "the reply stopped at its output token bound before the transcript ended; " +
			"send a shorter clip, or raise the request's MaxOutputTokens or, when it sets none, the engine's default bound"
	case e.Status == protocol.StatusIncomplete && e.Reason == protocol.ReasonContentFilter:
		return "the endpoint's content filter stopped the reply before the transcript ended; " +
			"the clip can't be transcribed whole through this endpoint's filter"
	case e.Status == protocol.StatusIncomplete:
		return "the model stopped before the transcript ended"
	case e.Status == protocol.StatusFailed:
		return "the endpoint reported that the reply failed; send the request again or check the endpoint"
	}
	return "the reply isn't completed, so its text can't be taken as the whole transcript"
}

var audioFormats = map[string]protocol.AudioFormat{
	".wav": protocol.AudioFormatWAV,
	".mp3": protocol.AudioFormatMP3,
}

func chatTranscription(req *TranscriptionRequest) (protocol.AudioFormat, error) {
	switch {
	case req.Model == "":
		return "", errors.New("request has no model")
	case req.Open == nil:
		return "", errors.New("request has no Open")
	case req.FileName == "":
		return "", errors.New("request has no file name")
	case req.MaxOutputTokens < 0:
		return "", fmt.Errorf("request's MaxOutputTokens %d is negative", req.MaxOutputTokens)
	case len(req.Native) > 0:
		return "", errors.New("chat mode sends no form, so it takes no native fields; send its native tier through ChatNative")
	}
	ext := path.Ext(req.FileName)
	f, ok := audioFormats[strings.ToLower(ext)]
	if !ok {
		return "", fmt.Errorf("file name %q has no audio extension the protocol takes (.wav or .mp3)", req.FileName)
	}
	return f, nil
}

func chatRequest(req *TranscriptionRequest, data []byte, audioFormat protocol.AudioFormat) *protocol.Request {
	instruction := req.Prompt
	if instruction == "" {
		instruction = TranscriptionInstruction(req.Language)
	}
	return &protocol.Request{
		Model:           req.Model,
		MaxOutputTokens: req.MaxOutputTokens,
		Native:          req.ChatNative,
		Input: []protocol.Item{protocol.Message{
			Role: protocol.RoleUser,
			Content: []protocol.ContentPart{
				protocol.InputText{Text: instruction},
				protocol.InputAudio{Data: data, Format: audioFormat},
			},
		}},
	}
}

func transcriptionFields(req *TranscriptionRequest) ([][2]string, error) {
	switch {
	case req.Model == "":
		return nil, errors.New("request has no model")
	case req.Open == nil:
		return nil, errors.New("request has no Open")
	case req.FileName == "":
		return nil, errors.New("request has no file name")
	case req.MaxOutputTokens != 0:
		return nil, errors.New("route mode has no typed field for MaxOutputTokens; send the route's max_tokens through Native")
	case len(req.ChatNative) > 0:
		return nil, errors.New("route mode sends no JSON body, so it takes no ChatNative; send the route's fields through Native")
	}
	fields := [][2]string{{"model", req.Model}, {"response_format", "json"}}
	if req.Language != "" {
		fields = append(fields, [2]string{"language", req.Language})
	}
	if req.Prompt != "" {
		fields = append(fields, [2]string{"prompt", req.Prompt})
	}
	set := map[string]bool{"file": true}
	for _, f := range fields {
		set[f[0]] = true
	}
	for _, k := range slices.Sorted(maps.Keys(req.Native)) {
		switch {
		case k == "":
			return nil, errors.New("request's native field has an empty name")
		case set[k]:
			return nil, fmt.Errorf("native field %s clashes with a field the request sets", k)
		}
		for _, v := range req.Native[k] {
			fields = append(fields, [2]string{k, v})
		}
	}
	return fields, nil
}

func writeTranscriptionForm(form *multipart.Writer, fields [][2]string, fileName string, file io.Reader) error {
	for _, f := range fields {
		if err := form.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	part, err := form.CreateFormFile("file", fileName)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, file); err != nil {
		return err
	}
	return form.Close()
}

type clipReader struct {
	r   io.Reader
	err error
}

func (c *clipReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

func decodeTranscription(body []byte) (*Transcription, error) {
	var wire transcriptionReply
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &Transcription{
		Text: wire.Text,
		Usage: TranscriptionUsage{
			InputTokens:  wire.Usage.InputTokens,
			OutputTokens: wire.Usage.OutputTokens,
			TotalTokens:  wire.Usage.TotalTokens,
		},
	}, nil
}

type transcriptionReply struct {
	Text  string `json:"text"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}
