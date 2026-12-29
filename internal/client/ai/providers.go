package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
	"charm.land/fantasy/providers/google"
	"charm.land/fantasy/providers/openai"
	"charm.land/fantasy/providers/openaicompat"
	"charm.land/fantasy/providers/openrouter"
)

const (
	maxStreamReasoningBytes = 32 << 10
	maxStoredReasoningRunes = 8000
	toolProgressStepChars   = 120
	noAuthPlaceholderKey    = "tickgo-no-auth"
)

var (
	errStreamTruncated       = errors.New("AI response was truncated by output token limit (finish_reason=length)")
	errStreamContentFiltered = errors.New("AI response was blocked by provider content filter (finish_reason=content-filter)")
	errStreamFinishError     = errors.New("AI response stopped due to an upstream provider error (finish_reason=error)")
	errStreamIncomplete      = errors.New("AI response stream ended before completion")
)

func buildLanguageModel(
	ctx context.Context,
	preset ProviderPreset,
	normURL *url.URL,
	modelID, apiKey string,
	httpClient *http.Client,
) (fantasy.LanguageModel, error) {
	if preset == PresetGoogle {
		lowerModel := strings.ToLower(modelID)
		if strings.Contains(lowerModel, "claude") || strings.Contains(lowerModel, "anthropic") {
			return nil, fmt.Errorf("%w: Google Gemini preset does not accept Claude/Anthropic model IDs (%q); switch to Anthropic or OpenRouter preset", ErrInvalidAIInput, modelID)
		}
	}
	prov, err := buildFantasyProvider(preset, normURL, apiKey, httpClient)
	if err != nil {
		return nil, err
	}
	return prov.LanguageModel(ctx, modelID)
}

func normalizeAnthropicSDKBaseURL(normURL *url.URL) string {
	u := *normURL
	p := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(p, "/v1") {
		u.Path = strings.TrimSuffix(p, "/v1")
	}
	return u.String()
}

func normalizeGoogleSDKBaseURL(normURL *url.URL) string {
	u := *normURL
	p := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(p, "/v1beta"):
		u.Path = strings.TrimSuffix(p, "/v1beta")
	case strings.HasSuffix(p, "/v1"):
		u.Path = strings.TrimSuffix(p, "/v1")
	}
	return u.String()
}

func buildFantasyProvider(
	preset ProviderPreset,
	normURL *url.URL,
	apiKey string,
	httpClient *http.Client,
) (fantasy.Provider, error) {
	base := normURL.String()
	effectiveKey := apiKey
	if effectiveKey == "" {
		// Preempt SDK env/profile credential loaders; safeRoundTripper strips auth headers when expectedAPIKey == "".
		effectiveKey = noAuthPlaceholderKey
	}
	switch preset {
	case PresetOpenAI:
		return openai.New(
			openai.WithBaseURL(base),
			openai.WithAPIKey(effectiveKey),
			openai.WithUseResponsesAPI(),
			openai.WithHTTPClient(httpClient),
		)
	case PresetAnthropic:
		return anthropic.New(
			anthropic.WithBaseURL(normalizeAnthropicSDKBaseURL(normURL)),
			anthropic.WithAPIKey(effectiveKey),
			anthropic.WithHTTPClient(httpClient),
		)
	case PresetGoogle:
		return google.New(
			google.WithBaseURL(normalizeGoogleSDKBaseURL(normURL)),
			google.WithGeminiAPIKey(effectiveKey),
			google.WithHTTPClient(httpClient),
		)
	case PresetOpenRouter:
		if strings.EqualFold(base, openrouter.DefaultURL) {
			return openrouter.New(
				openrouter.WithAPIKey(effectiveKey),
				openrouter.WithHTTPClient(httpClient),
			)
		}
		return openaicompat.New(
			openaicompat.WithName(string(preset)),
			openaicompat.WithBaseURL(base),
			openaicompat.WithAPIKey(effectiveKey),
			openaicompat.WithHTTPClient(httpClient),
		)
	default:
		// DeepSeek, Ollama, and Custom OpenAI-compatible gateways use openaicompat
		// which natively parses reasoning_content, tool_calls, and SSE streams.
		return openaicompat.New(
			openaicompat.WithName(string(preset)),
			openaicompat.WithBaseURL(base),
			openaicompat.WithAPIKey(effectiveKey),
			openaicompat.WithHTTPClient(httpClient),
		)
	}
}

type streamOutcome struct {
	toolInput string
	text      string
	reasoning string
	toolChars int
}

func (e *Engine) streamStructuredCall(
	ctx context.Context,
	preset ProviderPreset,
	normURL *url.URL,
	origin, modelID, apiKey, sysPrompt, userPrompt string,
	tool fantasy.FunctionTool,
	emit StreamSink,
) (string, string, error) {
	httpClient := newPinnedHTTPClient(e.httpClient, preset, origin, apiKey, MaxStreamBytes, defaultRequestTimeout)
	model, err := buildLanguageModel(ctx, preset, normURL, modelID, apiKey, httpClient)
	if err != nil {
		if errors.Is(err, ErrInvalidAIInput) {
			return "", "", err
		}
		return "", "", fmt.Errorf("initialize AI model: %s", sanitizeErrorMessage(err, apiKey))
	}

	prompt := fantasy.Prompt{
		fantasy.NewSystemMessage(sysPrompt),
		fantasy.NewUserMessage(userPrompt),
	}
	temp := 0.2
	choice := fantasy.SpecificToolChoice(tool.Name)

	emitEvent(emit, StreamEvent{Kind: "status", Delta: "正在连接模型…"})
	out, err := consumeModelStream(ctx, model, fantasy.Call{
		Prompt:      prompt,
		Temperature: &temp,
		Tools:       []fantasy.Tool{tool},
		ToolChoice:  &choice,
	}, emit)
	if err != nil {
		// Some local/gateway models reject forced tool_choice; fall back once to plain JSON streaming.
		if shouldFallbackWithoutTools(ctx, err, out) {
			emitEvent(emit, StreamEvent{Kind: "status", Delta: "当前模型不支持工具约束，已切换兼容 JSON 流式模式…"})
			out, err = consumeModelStream(ctx, model, fantasy.Call{
				Prompt:      prompt,
				Temperature: &temp,
			}, emit)
		}
		if err != nil {
			return "", "", fmt.Errorf("AI generation failed: %s", sanitizeErrorMessage(err, apiKey))
		}
	}

	payload, pErr := extractStructuredPayload(out)
	if pErr != nil {
		return "", "", pErr
	}
	reasoning := truncateSnippet(strings.TrimSpace(out.reasoning), maxStoredReasoningRunes)
	return payload, reasoning, nil
}

type streamAccumulator struct {
	out               streamOutcome
	textBuf           strings.Builder
	reasonBuf         strings.Builder
	toolChars         int
	lastProgressChars int
	reasonSent        int
	sawFinish         bool
}

func finishReasonError(reason fantasy.FinishReason) error {
	switch reason {
	case fantasy.FinishReasonLength:
		return errStreamTruncated
	case fantasy.FinishReasonContentFilter:
		return errStreamContentFiltered
	case fantasy.FinishReasonError:
		return errStreamFinishError
	default:
		// Denylist only: permit Stop, ToolCalls, and custom gateway Unknown/Other finish reasons.
		return nil
	}
}

func (a *streamAccumulator) handlePart(part fantasy.StreamPart, emit StreamSink) error {
	switch part.Type {
	case fantasy.StreamPartTypeReasoningDelta:
		a.addReasoning(part.Delta, emit)
	case fantasy.StreamPartTypeToolInputStart:
		emitEvent(emit, StreamEvent{Kind: "status", Delta: "正在生成结构化计划…"})
	case fantasy.StreamPartTypeToolInputDelta:
		delta := part.Delta
		if delta == "" {
			// Anthropic populates PartialJSON in ToolCallInput while leaving Delta empty.
			delta = part.ToolCallInput
		}
		a.addToolDelta(delta, emit)
	case fantasy.StreamPartTypeToolCall:
		if strings.TrimSpace(part.ToolCallInput) != "" {
			a.out.toolInput = part.ToolCallInput
		}
	case fantasy.StreamPartTypeTextDelta:
		a.addTextDelta(part.Delta, emit)
	case fantasy.StreamPartTypeFinish:
		a.sawFinish = true
		return finishReasonError(part.FinishReason)
	case fantasy.StreamPartTypeError:
		if part.Error != nil {
			// Preserve typed *fantasy.ProviderError for shouldFallbackWithoutTools; caller sanitizes before returning.
			return part.Error
		}
		return errStreamFinishError
	}
	return nil
}

func (a *streamAccumulator) addTextDelta(delta string, emit StreamSink) {
	if delta == "" {
		return
	}
	a.textBuf.WriteString(delta)
	if a.toolChars == 0 && (a.textBuf.Len() == len(delta) || a.textBuf.Len()-a.lastProgressChars >= toolProgressStepChars) {
		a.lastProgressChars = a.textBuf.Len()
		emitEvent(emit, StreamEvent{Kind: "tool_progress", Chars: a.textBuf.Len()})
	}
}

func (a *streamAccumulator) addReasoning(delta string, emit StreamSink) {
	if delta == "" {
		return
	}
	if a.reasonBuf.Len() < maxStreamReasoningBytes {
		a.reasonBuf.WriteString(delta)
	}
	if a.reasonSent < maxStreamReasoningBytes {
		a.reasonSent += len(delta)
		emitEvent(emit, StreamEvent{Kind: "reasoning", Delta: delta})
	}
}

func (a *streamAccumulator) addToolDelta(delta string, emit StreamSink) {
	if delta == "" {
		return
	}
	a.toolChars += len(delta)
	if a.toolChars == len(delta) || a.toolChars-a.lastProgressChars >= toolProgressStepChars {
		a.lastProgressChars = a.toolChars
		emitEvent(emit, StreamEvent{Kind: "tool_progress", Chars: a.toolChars})
	}
}

func (a *streamAccumulator) finish() streamOutcome {
	a.out.text = a.textBuf.String()
	a.out.reasoning = a.reasonBuf.String()
	a.out.toolChars = a.toolChars
	return a.out
}

func consumeModelStream(
	ctx context.Context,
	model fantasy.LanguageModel,
	call fantasy.Call,
	emit StreamSink,
) (streamOutcome, error) {
	seq, err := model.Stream(ctx, call)
	if err != nil {
		return streamOutcome{}, err
	}
	var acc streamAccumulator
	for part := range seq {
		if ctx.Err() != nil {
			return acc.finish(), ctx.Err()
		}
		if err := acc.handlePart(part, emit); err != nil {
			return acc.finish(), err
		}
	}
	if err := ctx.Err(); err != nil {
		return acc.finish(), err
	}
	if !acc.sawFinish {
		return acc.finish(), errStreamIncomplete
	}
	return acc.finish(), nil
}

func extractStructuredPayload(out streamOutcome) (string, error) {
	if strings.TrimSpace(out.toolInput) != "" {
		if obj, err := repairJSONObject(out.toolInput); err == nil {
			return obj, nil
		}
	}
	if strings.TrimSpace(out.text) != "" {
		return extractJSONObject(out.text)
	}
	return "", errors.New("AI response did not contain structured output")
}

func isNonFallbackStreamError(err error) bool {
	return errors.Is(err, errStreamTruncated) ||
		errors.Is(err, errStreamContentFiltered) ||
		errors.Is(err, errStreamFinishError) ||
		errors.Is(err, errStreamIncomplete) ||
		errors.Is(err, io.ErrUnexpectedEOF)
}

func shouldFallbackWithoutTools(ctx context.Context, err error, out streamOutcome) bool {
	if ctx.Err() != nil || isNonFallbackStreamError(err) {
		return false
	}
	if out.toolInput != "" || out.text != "" || out.reasoning != "" || out.toolChars > 0 {
		return false
	}
	var provErr *fantasy.ProviderError
	if errors.As(err, &provErr) {
		return provErr.StatusCode == http.StatusBadRequest || provErr.StatusCode == http.StatusUnprocessableEntity
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "tool") && (strings.Contains(msg, "not support") || strings.Contains(msg, "unsupported") || strings.Contains(msg, "invalid"))
}

func emitEvent(emit StreamSink, ev StreamEvent) {
	if emit != nil {
		emit(ev)
	}
}
