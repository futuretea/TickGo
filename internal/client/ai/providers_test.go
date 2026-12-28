package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDeepSeekNativeToolCallAndReasoningStreaming(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	toolArgs := `{"assistantMessage":"已整理 1 条高优任务","summary":"DeepSeek 结构化捕获","ops":[{"op":"create_task","title":"上线 AI SDK 改造","priority":3,"dueDate":"2026-12-30"}]}`
	var sawTools atomic.Bool
	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		if strings.Contains(string(rawBody), "submit_task_proposal") {
			sawTools.Store(true)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []map[string]any{
			{"id": "ds-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "reasoning_content": "先分析任务优先级和截止日期。"}}}},
			{"id": "ds-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"reasoning_content": "再调用结构化提交工具。"}}}},
			{"id": "ds-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"tool_calls": []map[string]any{{"index": 0, "id": "call_1", "type": "function", "function": map[string]any{"name": "submit_task_proposal", "arguments": toolArgs[:45]}}}}}}},
			{"id": "ds-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"tool_calls": []map[string]any{{"index": 0, "function": map[string]any{"arguments": toolArgs[45:]}}}}}}},
			{"id": "ds-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}}},
		}
		for _, c := range chunks {
			b, _ := json.Marshal(c)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	})

	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetDeepSeek,
		BaseURL: srv.URL,
		Model:   "deepseek-flash",
		APIKey:  "sk-ds-test",
	}); err != nil {
		t.Fatal(err)
	}

	var events []StreamEvent
	prop, err := eng.ProposeCaptureStream(ctx, CaptureRequest{RawText: "月底前上线 AI SDK 改造", Timezone: "UTC"}, func(ev StreamEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("ProposeCaptureStream failed: %v", err)
	}
	if !sawTools.Load() {
		t.Fatal("expected request to include native submit_task_proposal tool schema")
	}
	if !strings.Contains(prop.Reasoning, "先分析任务优先级") || !strings.Contains(prop.Reasoning, "再调用结构化提交工具") {
		t.Fatalf("expected accumulated reasoning, got %q", prop.Reasoning)
	}
	if len(prop.Items) != 1 || prop.Items[0].TargetTitle != "上线 AI SDK 改造" {
		t.Fatalf("unexpected proposal items: %+v", prop.Items)
	}
	var sawReasonEv, sawToolProg bool
	for _, ev := range events {
		if ev.Kind == "reasoning" {
			sawReasonEv = true
		}
		if ev.Kind == "tool_progress" && ev.Chars > 0 {
			sawToolProg = true
		}
	}
	if !sawReasonEv || !sawToolProg {
		t.Fatalf("expected both reasoning and tool_progress stream events, got %+v", events)
	}
}

func TestFallbackWhenProviderRejectsForcedToolChoice(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	var attempts atomic.Int32
	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		rawBody, _ := io.ReadAll(r.Body)
		if n == 1 && strings.Contains(string(rawBody), "tool_choice") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"model does not support tool_choice"}}`))
			return
		}
		writeChatSSE(w, `{"assistantMessage":"fallback ok","summary":"兼容流式","ops":[{"op":"create_task","title":"兼容任务"}]}`)
	})

	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: srv.URL + "/v1",
		Model:   "qwen3:8b",
	}); err != nil {
		t.Fatal(err)
	}
	prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "兼容任务", Timezone: "UTC"})
	if err != nil {
		t.Fatalf("expected fallback to succeed, got %v", err)
	}
	if attempts.Load() != 2 || len(prop.Items) != 1 || prop.Items[0].TargetTitle != "兼容任务" {
		t.Fatalf("expected 2 attempts with valid fallback proposal, got attempts=%d items=%+v", attempts.Load(), prop.Items)
	}
}

func TestAnthropicNativeMessagesSSEWithThinkingAndToolUse(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	var gotKey atomic.Value
	toolArgs := `{"assistantMessage":"Claude 拆解完毕","summary":"Anthropic 捕获","ops":[{"op":"create_task","title":"编写设计文档","priority":2}]}`
	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey.Store(r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "text/event-stream")
		writeEv := func(ev string, payload any) {
			b, _ := json.Marshal(payload)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
		}
		writeEv("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-sonnet-5-6", "content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 0}}})
		writeEv("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "thinking", "thinking": ""}})
		writeEv("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": "正在评估任务结构。"}})
		writeEv("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		writeEv("content_block_start", map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "tool_use", "id": "toolu_1", "name": "submit_task_proposal", "input": map[string]any{}}})
		writeEv("content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": toolArgs}})
		writeEv("content_block_stop", map[string]any{"type": "content_block_stop", "index": 1})
		writeEv("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}, "usage": map[string]any{"output_tokens": 20}})
		writeEv("message_stop", map[string]any{"type": "message_stop"})
	})

	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetAnthropic,
		BaseURL: srv.URL,
		Model:   "claude-sonnet-5-6",
		APIKey:  "sk-ant-test-key",
	}); err != nil {
		t.Fatal(err)
	}

	var sawReason bool
	prop, err := eng.ProposeCaptureStream(ctx, CaptureRequest{RawText: "写设计文档", Timezone: "UTC"}, func(ev StreamEvent) {
		if ev.Kind == "reasoning" {
			sawReason = true
		}
	})
	if err != nil {
		t.Fatalf("Anthropic ProposeCaptureStream failed: %v", err)
	}
	if gotKey.Load() != "sk-ant-test-key" {
		t.Fatalf("expected x-api-key header, got %v", gotKey.Load())
	}
	if !sawReason || !strings.Contains(prop.Reasoning, "正在评估任务结构") {
		t.Fatalf("expected Anthropic thinking delta, got reasoning=%q", prop.Reasoning)
	}
	if len(prop.Items) != 1 || prop.Items[0].TargetTitle != "编写设计文档" {
		t.Fatalf("unexpected Anthropic proposal: %+v", prop.Items)
	}
}

func TestGoogleGeminiNativeStreamAndZeroEnvKeyLeak(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-host-env-openai-leak")
	t.Setenv("ANTHROPIC_API_KEY", "sk-host-env-anthropic-leak")
	t.Setenv("GEMINI_API_KEY", "gem-host-env-leak")
	t.Setenv("GOOGLE_API_KEY", "goog-host-env-leak")

	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	// 1. Keyless Ollama MUST NEVER leak host OPENAI_API_KEY!
	var leakedHeader atomic.Value
	ollamaSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		leakedHeader.Store(r.Header.Get("Authorization"))
		writeChatJSON(w, "ok")
	})
	eng := NewEngine(st, sec, nil)
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOllama,
		BaseURL: ollamaSrv.URL + "/v1",
		Model:   "qwen3:8b",
	}); err != nil {
		t.Fatalf("keyless Ollama TestConnection failed: %v", err)
	}
	if leakedHeader.Load() != "" {
		t.Fatalf("host OPENAI_API_KEY leaked to keyless Ollama: %q", leakedHeader.Load())
	}

	// 1b. Keyless Anthropic and Google ListModels MUST NEVER leak host env keys!
	var antLeak, googLeak, googLeakQuery atomic.Value
	keylessSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "v1/models"):
			antLeak.Store(r.Header.Get("X-Api-Key"))
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "local-claude"}}})
		default:
			googLeak.Store(r.Header.Get("X-Goog-Api-Key"))
			googLeakQuery.Store(r.URL.RawQuery)
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{{"name": "models/local-gem", "supportedGenerationMethods": []string{"generateContent"}}}})
		}
	})
	if _, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetAnthropic, BaseURL: keylessSrv.URL}); err != nil {
		t.Fatalf("keyless Anthropic ListModels failed: %v", err)
	}
	if _, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetGoogle, BaseURL: keylessSrv.URL}); err != nil {
		t.Fatalf("keyless Google ListModels failed: %v", err)
	}
	if antLeak.Load() != "" || googLeak.Load() != "" || googLeakQuery.Load() != "" {
		t.Fatalf("host env key leaked on keyless Anthropic/Google: ant=%q goog=%q query=%q", antLeak.Load(), googLeak.Load(), googLeakQuery.Load())
	}

	// 2. Google Gemini native SSE stream sends x-goog-api-key header (NOT query param) and decodes functionCall + thought.
	var gotGoogKey, gotQuery atomic.Value
	gemSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotGoogKey.Store(r.Header.Get("X-Goog-Api-Key"))
		gotQuery.Store(r.URL.RawQuery)
		w.Header().Set("Content-Type", "text/event-stream")
		chunk1, _ := json.Marshal(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{
					"role":  "model",
					"parts": []map[string]any{{"thought": true, "text": "Gemini 正在推理步骤。"}},
				},
			}},
		})
		chunk2, _ := json.Marshal(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{
					"role": "model",
					"parts": []map[string]any{{
						"functionCall": map[string]any{
							"name": "submit_task_proposal",
							"args": map[string]any{
								"assistantMessage": "Gemini 已生成计划",
								"summary":          "Gemini 捕获",
								"ops":              []map[string]any{{"op": "create_task", "title": "验证 Gemini 原生接入", "priority": 3}},
							},
						},
					}},
				},
				"finishReason": "STOP",
			}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\n", chunk1, chunk2)
	})
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetGoogle,
		BaseURL: gemSrv.URL,
		Model:   "gemini-3.8-flash",
		APIKey:  "gem-explicit-key",
	}); err != nil {
		t.Fatal(err)
	}
	prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "验证 Gemini 原生接入", Timezone: "UTC"})
	if err != nil {
		t.Fatalf("Google Gemini ProposeCapture failed: %v", err)
	}
	if gotGoogKey.Load() != "gem-explicit-key" {
		t.Fatalf("expected x-goog-api-key header, got %v", gotGoogKey.Load())
	}
	if strings.Contains(fmt.Sprint(gotQuery.Load()), "gem-explicit-key") {
		t.Fatalf("Google API key leaked into URL query: %v", gotQuery.Load())
	}
	if !strings.Contains(prop.Reasoning, "Gemini 正在推理") || len(prop.Items) != 1 || prop.Items[0].TargetTitle != "验证 Gemini 原生接入" {
		t.Fatalf("unexpected Gemini proposal: %+v", prop)
	}
}

func TestListModelsAcrossProvidersAndCrossOriginIsolation(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()
	eng := NewEngine(st, sec, nil)

	// 1. DeepSeek/OpenAI /models
	dsSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer sk-ds-models" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "deepseek-v4-pro", "owned_by": "deepseek"},
				{"id": "deepseek-flash", "owned_by": "deepseek"},
			},
		})
	})
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true, Preset: PresetDeepSeek, BaseURL: dsSrv.URL, Model: "deepseek-flash", APIKey: "sk-ds-models",
	}); err != nil {
		t.Fatal(err)
	}
	dsModels, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetDeepSeek, BaseURL: dsSrv.URL})
	if err != nil || len(dsModels) != 2 || dsModels[0].ID != "deepseek-flash" || dsModels[1].ID != "deepseek-v4-pro" {
		t.Fatalf("unexpected DeepSeek models: (%+v, %v)", dsModels, err)
	}

	// 2. Cross-origin ListModels MUST NOT reuse saved sk-ds-models!
	var otherAuth atomic.Value
	otherSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		otherAuth.Store(r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "local-model"}}})
	})
	if _, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetDeepSeek, BaseURL: otherSrv.URL}); err != nil {
		t.Fatalf("cross-origin ListModels failed: %v", err)
	}
	if otherAuth.Load() != "" {
		t.Fatalf("saved DeepSeek key leaked to different origin during ListModels: %q", otherAuth.Load())
	}

	// 3. Ollama falls back from 404 /v1/models to /api/tags
	ollamaSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{{"name": "qwen3:8b"}, {"name": "llama4:scout"}}})
			return
		}
		http.NotFound(w, r)
	})
	olModels, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetOllama, BaseURL: ollamaSrv.URL + "/v1"})
	if err != nil || len(olModels) != 2 || olModels[1].ID != "qwen3:8b" {
		t.Fatalf("unexpected Ollama /api/tags fallback models: (%+v, %v)", olModels, err)
	}

	// 4. Anthropic /v1/models
	antSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("X-Api-Key") != "sk-ant-list" || r.Header.Get("Anthropic-Version") == "" {
			http.Error(w, "bad anthropic request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "claude-sonnet-5-6", "display_name": "Claude Sonnet 5.6"}}})
	})
	antModels, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetAnthropic, BaseURL: antSrv.URL, APIKey: "sk-ant-list"})
	if err != nil || len(antModels) != 1 || antModels[0].ID != "claude-sonnet-5-6" {
		t.Fatalf("unexpected Anthropic models: (%+v, %v)", antModels, err)
	}

	// 5. Google /v1beta/models filters generateContent and sends header-only x-goog-api-key
	googSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.Header.Get("X-Goog-Api-Key") != "gem-list" || r.URL.RawQuery != "" {
			http.Error(w, "bad google request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "models/gemini-3.8-flash", "displayName": "Gemini 3.8 Flash", "supportedGenerationMethods": []string{"generateContent"}},
				{"name": "models/text-embedding-004", "displayName": "Embedding", "supportedGenerationMethods": []string{"embedContent"}},
			},
		})
	})
	googModels, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetGoogle, BaseURL: googSrv.URL, APIKey: "gem-list"})
	if err != nil || len(googModels) != 1 || googModels[0].ID != "gemini-3.8-flash" {
		t.Fatalf("unexpected Google models: (%+v, %v)", googModels, err)
	}
}
