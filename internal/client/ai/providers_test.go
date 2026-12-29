package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/fantasy"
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

	var sawReason, sawToolProg bool
	prop, err := eng.ProposeCaptureStream(ctx, CaptureRequest{RawText: "写设计文档", Timezone: "UTC"}, func(ev StreamEvent) {
		if ev.Kind == "reasoning" {
			sawReason = true
		}
		if ev.Kind == "tool_progress" && ev.Chars > 0 {
			sawToolProg = true
		}
	})
	if err != nil {
		t.Fatalf("Anthropic ProposeCaptureStream failed: %v", err)
	}
	if gotKey.Load() != "sk-ant-test-key" {
		t.Fatalf("expected x-api-key header, got %v", gotKey.Load())
	}
	if !sawReason || !sawToolProg || !strings.Contains(prop.Reasoning, "正在评估任务结构") {
		t.Fatalf("expected Anthropic thinking delta and tool_progress, got sawReason=%v sawToolProg=%v reasoning=%q", sawReason, sawToolProg, prop.Reasoning)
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

func TestListModelsRetentionUpToLimit(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	eng := NewEngine(st, newMemSecrets(), nil)

	// 1. OpenRouter-style catalog with 350 models retains later-alphabet flagship families (>200).
	srv350 := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		items := make([]map[string]any, 0, 353)
		for i := 0; i < 350; i++ {
			items = append(items, map[string]any{"id": fmt.Sprintf("a-vendor/model-%03d", i)})
		}
		items = append(items,
			map[string]any{"id": "openai/gpt-5"},
			map[string]any{"id": "qwen/qwen3-coder"},
			map[string]any{"id": "x-ai/grok-4"},
		)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
	})
	got350, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetOpenRouter, BaseURL: srv350.URL + "/api/v1"})
	if err != nil {
		t.Fatalf("ListModels(353) failed: %v", err)
	}
	if len(got350) != 353 {
		t.Fatalf("expected 353 discovered models without 200-cap truncation, got %d", len(got350))
	}
	seen := make(map[string]bool, len(got350))
	for _, m := range got350 {
		seen[m.ID] = true
	}
	for _, want := range []string{"openai/gpt-5", "qwen/qwen3-coder", "x-ai/grok-4"} {
		if !seen[want] {
			t.Fatalf("expected %q to survive catalog discovery, missing from %d models", want, len(got350))
		}
	}

	// 2. Catalog exceeding 1000 models is deterministically bounded at 1000 after sorting.
	srv1050 := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		items := make([]map[string]any, 0, 1050)
		for i := 0; i < 1050; i++ {
			items = append(items, map[string]any{"id": fmt.Sprintf("m-%04d", i)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
	})
	got1050, err := eng.ListModels(ctx, ListModelsInput{Preset: PresetOpenRouter, BaseURL: srv1050.URL + "/api/v1"})
	if err != nil {
		t.Fatalf("ListModels(1050) failed: %v", err)
	}
	if len(got1050) != 1000 || got1050[0].ID != "m-0000" || got1050[999].ID != "m-0999" {
		t.Fatalf("expected deterministic 1000-model ceiling, got len=%d first=%v last=%v",
			len(got1050), got1050[0].ID, got1050[len(got1050)-1].ID)
	}
}

func TestOllamaListModelsReverseProxyPathsAndStatusFallback(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	eng := NewEngine(st, newMemSecrets(), nil)

	pathCases := []struct {
		name         string
		basePath     string
		wantTagsPath string
	}{
		{name: "root", basePath: "", wantTagsPath: "/api/tags"},
		{name: "root_slash", basePath: "/", wantTagsPath: "/api/tags"},
		{name: "v1", basePath: "/v1", wantTagsPath: "/api/tags"},
		{name: "v1_models", basePath: "/v1/models", wantTagsPath: "/api/tags"},
		{name: "proxy_v1", basePath: "/ollama/v1", wantTagsPath: "/ollama/api/tags"},
		{name: "proxy_v1_models", basePath: "/ollama/v1/models", wantTagsPath: "/ollama/api/tags"},
		{name: "proxy_root", basePath: "/ollama", wantTagsPath: "/ollama/api/tags"},
		{name: "proxy_api", basePath: "/ollama/api", wantTagsPath: "/ollama/api/tags"},
		{name: "api_v1_no_double_api", basePath: "/api/v1", wantTagsPath: "/api/tags"},
		{name: "proxy_api_v1_no_double_api", basePath: "/ollama/api/v1", wantTagsPath: "/ollama/api/tags"},
		{name: "api_v1_models_no_double_api", basePath: "/api/v1/models", wantTagsPath: "/api/tags"},
		{name: "proxy_api_tags", basePath: "/ollama/api/tags", wantTagsPath: "/ollama/api/tags"},
		{name: "proxy_double_slash_v1", basePath: "/ollama//v1", wantTagsPath: "/ollama/api/tags"},
		{name: "non_segment_myv1", basePath: "/myv1", wantTagsPath: "/myv1/api/tags"},
		{name: "non_segment_myapi", basePath: "/myapi", wantTagsPath: "/myapi/api/tags"},
	}

	for _, tc := range pathCases {
		t.Run(tc.name, func(t *testing.T) {
			var fallbackPath atomic.Value
			srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.wantTagsPath {
					fallbackPath.Store(r.URL.Path)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"models": []map[string]any{{"name": "qwen3:8b"}},
					})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/tags") {
					fallbackPath.Store(r.URL.Path)
				}
				http.NotFound(w, r)
			})
			models, err := eng.ListModels(ctx, ListModelsInput{
				Preset:  PresetOllama,
				BaseURL: srv.URL + tc.basePath,
			})
			if err != nil {
				t.Fatalf("ListModels(%q) failed: %v (observed fallback path=%v)", tc.basePath, err, fallbackPath.Load())
			}
			if fallbackPath.Load() != tc.wantTagsPath {
				t.Fatalf("fallback path = %v, want %q", fallbackPath.Load(), tc.wantTagsPath)
			}
			if len(models) != 1 || models[0].ID != "qwen3:8b" {
				t.Fatalf("unexpected models: %+v", models)
			}
		})
	}

	// Verify 404, 405, and 501 on /v1/models all cleanly fall back to /api/tags and keep same-origin auth header.
	for _, code := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented} {
		t.Run(fmt.Sprintf("status_%d_falls_back", code), func(t *testing.T) {
			var gotAuth atomic.Value
			srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ollama/api/tags" {
					gotAuth.Store(r.Header.Get("Authorization"))
					_ = json.NewEncoder(w).Encode(map[string]any{
						"models": []map[string]any{{"model": "llama4:scout"}},
					})
					return
				}
				http.Error(w, "unsupported route", code)
			})
			models, err := eng.ListModels(ctx, ListModelsInput{
				Preset:  PresetOllama,
				BaseURL: srv.URL + "/ollama/v1",
				APIKey:  "sk-ollama-proxy",
			})
			if err != nil || len(models) != 1 || models[0].ID != "llama4:scout" {
				t.Fatalf("status %d fallback failed: (%+v, %v)", code, models, err)
			}
			if gotAuth.Load() != "Bearer sk-ollama-proxy" {
				t.Fatalf("status %d fallback auth header = %v, want Bearer sk-ollama-proxy", code, gotAuth.Load())
			}
		})
	}

	// Non-empty 200 /v1/models MUST return immediately without probing /api/tags.
	t.Run("non_empty_v1_models_skips_tags", func(t *testing.T) {
		var tagsHits atomic.Int32
		srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/tags") {
				tagsHits.Add(1)
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "qwen3:8b"}},
			})
		})
		models, err := eng.ListModels(ctx, ListModelsInput{
			Preset:  PresetOllama,
			BaseURL: srv.URL + "/ollama/v1",
		})
		if err != nil || len(models) != 1 || models[0].ID != "qwen3:8b" {
			t.Fatalf("unexpected non-empty Ollama models: (%+v, %v)", models, err)
		}
		if tagsHits.Load() != 0 {
			t.Fatalf("expected 0 /api/tags hits when /v1/models returned models, got %d", tagsHits.Load())
		}
	})
}

func TestOllamaListModelsEmptyOpenAIAndParentCancel(t *testing.T) {
	st := openTestStore(t)
	eng := NewEngine(st, newMemSecrets(), nil)

	// 1. Valid 200 {"data":[]} when /api/tags returns 404 yields non-nil empty slice, nil error.
	srvEmpty404 := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		http.NotFound(w, r)
	})
	emptyModels, err := eng.ListModels(context.Background(), ListModelsInput{
		Preset:  PresetOllama,
		BaseURL: srvEmpty404.URL + "/v1",
	})
	if err != nil {
		t.Fatalf("expected nil error on valid empty 200 /v1/models + 404 /api/tags, got: %v", err)
	}
	if emptyModels == nil || len(emptyModels) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", emptyModels)
	}

	// 2. Valid 200 {"data":[]} falls back to /api/tags and returns tag models when available.
	srvEmptyWithTags := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ollama/v1/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		if r.URL.Path == "/ollama/api/tags" {
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{{"name": "gemma3:4b"}}})
			return
		}
		http.NotFound(w, r)
	})
	tagModels, err := eng.ListModels(context.Background(), ListModelsInput{
		Preset:  PresetOllama,
		BaseURL: srvEmptyWithTags.URL + "/ollama/v1",
	})
	if err != nil || len(tagModels) != 1 || tagModels[0].ID != "gemma3:4b" {
		t.Fatalf("expected fallback tag model when /v1/models empty, got (%+v, %v)", tagModels, err)
	}

	// 3. Parent cancellation during /api/tags probe MUST propagate error instead of masking as empty success.
	cancelCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srvCancelInFallback := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		cancel()
		<-r.Context().Done()
	})
	if got, err := eng.ListModels(cancelCtx, ListModelsInput{
		Preset:  PresetOllama,
		BaseURL: srvCancelInFallback.URL + "/v1",
	}); err == nil {
		t.Fatalf("expected cancellation error when parent ctx canceled during /api/tags, got models=%+v", got)
	}
}

func TestOllamaListModelsNoFallbackOnAuthSecurityOrServerErrors(t *testing.T) {
	st := openTestStore(t)
	eng := NewEngine(st, newMemSecrets(), nil)

	const secretKey = "sk-ollama-proxy-secret-999"

	cases := []struct {
		name           string
		handler        http.HandlerFunc
		wantErrContain string
	}{
		{
			name: "http_401_preserved_and_redacted",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"invalid bearer ` + secretKey + `"}}`))
			},
			wantErrContain: "HTTP 401",
		},
		{
			name: "http_403_preserved",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "forbidden", http.StatusForbidden)
			},
			wantErrContain: "HTTP 403",
		},
		{
			name: "http_429_preserved",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "rate limited", http.StatusTooManyRequests)
			},
			wantErrContain: "HTTP 429",
		},
		{
			name: "http_500_preserved",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "upstream crash", http.StatusInternalServerError)
			},
			wantErrContain: "HTTP 500",
		},
		{
			name: "http_302_redirect_blocked_no_fallback",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "https://evil.example/steal")
				w.WriteHeader(http.StatusFound)
			},
			wantErrContain: "redirect",
		},
		{
			name: "oversized_2mib_body_no_fallback",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(strings.Repeat("a", MaxResponseBytes+64)))
			},
			wantErrContain: "exceeded",
		},
		{
			name: "malformed_json_no_fallback",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("{not-json"))
			},
			wantErrContain: "parse models response",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tagsHits atomic.Int32
			srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/tags") {
					tagsHits.Add(1)
					http.NotFound(w, r)
					return
				}
				tc.handler(w, r)
			})
			_, err := eng.ListModels(context.Background(), ListModelsInput{
				Preset:  PresetOllama,
				BaseURL: srv.URL + "/ollama/v1",
				APIKey:  secretKey,
			})
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if tagsHits.Load() != 0 {
				t.Fatalf("%s unexpectedly fell back to /api/tags (%d hits); err=%v", tc.name, tagsHits.Load(), err)
			}
			if !strings.Contains(err.Error(), tc.wantErrContain) {
				t.Fatalf("%s error = %q, want substring %q", tc.name, err.Error(), tc.wantErrContain)
			}
			if strings.Contains(err.Error(), secretKey) {
				t.Fatalf("%s error leaked secret API key: %q", tc.name, err.Error())
			}
			if tc.name == "http_401_preserved_and_redacted" && !strings.Contains(err.Error(), "[REDACTED]") {
				t.Fatalf("%s expected [REDACTED] marker in sanitized error, got %q", tc.name, err.Error())
			}
		})
	}

	// Pre-canceled context MUST NOT hit /api/tags either.
	t.Run("pre_canceled_ctx_no_fallback", func(t *testing.T) {
		var totalHits atomic.Int32
		srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
			totalHits.Add(1)
			http.NotFound(w, r)
		})
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := eng.ListModels(canceledCtx, ListModelsInput{
			Preset:  PresetOllama,
			BaseURL: srv.URL + "/v1",
		}); err == nil {
			t.Fatal("expected error for pre-canceled context")
		}
		if totalHits.Load() != 0 {
			t.Fatalf("expected 0 HTTP requests for pre-canceled ctx, got %d", totalHits.Load())
		}
	})
}

func TestStreamRejectsTruncatedFilteredAndErrorFinishesAcrossProviders(t *testing.T) {
	ctx := context.Background()
	// Truncated right after the first valid op — jsonrepair turns this into a valid-looking 1-task proposal if not blocked!
	truncatedToolJSON := `{"assistantMessage":"已整理","summary":"半截提案","ops":[{"op":"create_task","title":"完整任务1"},{"op":"create_task","title":"被截断`

	t.Run("deepseek_tool_call_truncated_length", func(t *testing.T) {
		st := openTestStore(t)
		var attempts atomic.Int32
		srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			chunks := []map[string]any{
				{"id": "ds-len", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"tool_calls": []map[string]any{{"index": 0, "id": "call_1", "type": "function", "function": map[string]any{"name": "submit_task_proposal", "arguments": truncatedToolJSON}}}}}}},
				{"id": "ds-len", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "length"}}},
			}
			for _, c := range chunks {
				b, _ := json.Marshal(c)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		})
		eng := NewEngine(st, newMemSecrets(), nil)
		if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetDeepSeek, BaseURL: srv.URL, Model: "deepseek-chat", APIKey: "sk-test"}); err != nil {
			t.Fatal(err)
		}
		if prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "测试截断", Timezone: "UTC"}); err == nil {
			t.Fatalf("expected truncation error, got silent repaired proposal: %+v", prop)
		} else if !strings.Contains(err.Error(), "finish_reason=length") {
			t.Fatalf("expected finish_reason=length error, got: %v", err)
		}
		if attempts.Load() != 1 {
			t.Fatalf("expected 1 attempt without fallback, got %d", attempts.Load())
		}
	})

	t.Run("deepseek_content_filter_and_error_no_fallback", func(t *testing.T) {
		cases := []struct {
			name         string
			finishReason string
			wantSubstr   string
		}{
			{name: "content_filter_after_reasoning", finishReason: "content_filter", wantSubstr: "finish_reason=content-filter"},
			{name: "insufficient_system_resource_error", finishReason: "insufficient_system_resource", wantSubstr: "finish_reason=error"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				st := openTestStore(t)
				var attempts atomic.Int32
				srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
					attempts.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					chunks := []map[string]any{
						{"id": "ds-abn", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"reasoning_content": "先分析上下文。"}}}},
						{"id": "ds-abn", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": tc.finishReason}}},
					}
					for _, c := range chunks {
						b, _ := json.Marshal(c)
						_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
					}
					_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				})
				eng := NewEngine(st, newMemSecrets(), nil)
				if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetDeepSeek, BaseURL: srv.URL, Model: "deepseek-chat", APIKey: "sk-test"}); err != nil {
					t.Fatal(err)
				}
				if prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "测试异常终止", Timezone: "UTC"}); err == nil {
					t.Fatalf("expected error for %s, got proposal: %+v", tc.finishReason, prop)
				} else if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("error = %q, want %q", err.Error(), tc.wantSubstr)
				}
				if attempts.Load() != 1 {
					t.Fatalf("expected 1 attempt without fallback, got %d", attempts.Load())
				}
			})
		}
	})

	t.Run("anthropic_max_tokens_truncated_tool_use", func(t *testing.T) {
		st := openTestStore(t)
		var attempts atomic.Int32
		srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			writeEv := func(ev string, payload any) {
				b, _ := json.Marshal(payload)
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
			}
			writeEv("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_trunc", "type": "message", "role": "assistant", "model": "claude-sonnet-5-6", "content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 0}}})
			writeEv("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "id": "toolu_1", "name": "submit_task_proposal", "input": map[string]any{}}})
			writeEv("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": truncatedToolJSON}})
			writeEv("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "max_tokens"}, "usage": map[string]any{"output_tokens": 4096}})
			writeEv("message_stop", map[string]any{"type": "message_stop"})
		})
		eng := NewEngine(st, newMemSecrets(), nil)
		if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetAnthropic, BaseURL: srv.URL, Model: "claude-sonnet-5-6", APIKey: "sk-ant"}); err != nil {
			t.Fatal(err)
		}
		if prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "测试 Anthropic 截断", Timezone: "UTC"}); err == nil {
			t.Fatalf("expected Anthropic max_tokens truncation error, got proposal: %+v", prop)
		} else if !strings.Contains(err.Error(), "finish_reason=length") {
			t.Fatalf("expected finish_reason=length error, got: %v", err)
		}
		if attempts.Load() != 1 {
			t.Fatalf("expected 1 attempt without fallback, got %d", attempts.Load())
		}
	})

	t.Run("openai_responses_incomplete_and_midstream_failed_no_fallback", func(t *testing.T) {
		t.Run("incomplete_max_output_tokens", func(t *testing.T) {
			st := openTestStore(t)
			var attempts atomic.Int32
			srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				writeEv := func(ev string, payload any) {
					b, _ := json.Marshal(payload)
					_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
				}
				writeEv("response.created", map[string]any{"type": "response.created", "response": map[string]any{"id": "resp_1", "created_at": 1700000000, "model": "gpt-5"}})
				writeEv("response.output_item.added", map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "fc_1", "type": "function_call", "call_id": "call_1", "name": "submit_task_proposal", "arguments": ""}})
				writeEv("response.function_call_arguments.delta", map[string]any{"type": "response.function_call_arguments.delta", "item_id": "fc_1", "output_index": 0, "delta": truncatedToolJSON})
				writeEv("response.output_item.done", map[string]any{"type": "response.output_item.done", "output_index": 0, "item": map[string]any{"id": "fc_1", "type": "function_call", "call_id": "call_1", "name": "submit_task_proposal", "arguments": truncatedToolJSON}})
				writeEv("response.incomplete", map[string]any{"type": "response.incomplete", "response": map[string]any{"id": "resp_1", "status": "incomplete", "incomplete_details": map[string]any{"reason": "max_output_tokens"}}})
			})
			eng := NewEngine(st, newMemSecrets(), nil)
			if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetOpenAI, BaseURL: srv.URL, Model: "gpt-5", APIKey: "sk-openai"}); err != nil {
				t.Fatal(err)
			}
			if prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "Responses 截断", Timezone: "UTC"}); err == nil {
				t.Fatalf("expected Responses incomplete error, got proposal: %+v", prop)
			} else if !strings.Contains(err.Error(), "finish_reason=length") {
				t.Fatalf("expected finish_reason=length error, got: %v", err)
			}
			if attempts.Load() != 1 {
				t.Fatalf("expected 1 attempt without fallback, got %d", attempts.Load())
			}
		})

		t.Run("midstream_response_failed_after_tool_delta_no_double_billing", func(t *testing.T) {
			st := openTestStore(t)
			var attempts atomic.Int32
			srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				writeEv := func(ev string, payload any) {
					b, _ := json.Marshal(payload)
					_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
				}
				writeEv("response.created", map[string]any{"type": "response.created", "response": map[string]any{"id": "resp_2", "created_at": 1700000000, "model": "gpt-5"}})
				writeEv("response.output_item.added", map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "fc_2", "type": "function_call", "call_id": "call_2", "name": "submit_task_proposal", "arguments": ""}})
				writeEv("response.function_call_arguments.delta", map[string]any{"type": "response.function_call_arguments.delta", "item_id": "fc_2", "output_index": 0, "delta": `{"summary":"in-progress"`})
				writeEv("response.failed", map[string]any{"type": "response.failed", "response": map[string]any{"id": "resp_2", "status": "failed", "error": map[string]any{"code": "server_error", "message": "invalid tool runtime state"}}})
			})
			eng := NewEngine(st, newMemSecrets(), nil)
			if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetOpenAI, BaseURL: srv.URL, Model: "gpt-5", APIKey: "sk-openai"}); err != nil {
				t.Fatal(err)
			}
			if _, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "中途失败防重复计费", Timezone: "UTC"}); err == nil {
				t.Fatal("expected mid-stream response.failed error, got nil")
			}
			if attempts.Load() != 1 {
				t.Fatalf("expected 1 attempt (no fallback after partial tool deltas), got %d", attempts.Load())
			}
		})
	})

	t.Run("google_text_mode_max_tokens_and_safety_rejected", func(t *testing.T) {
		for _, tc := range []struct {
			reason     string
			wantSubstr string
		}{
			{reason: "MAX_TOKENS", wantSubstr: "finish_reason=length"},
			{reason: "SAFETY", wantSubstr: "finish_reason=content-filter"},
		} {
			t.Run(tc.reason, func(t *testing.T) {
				st := openTestStore(t)
				var attempts atomic.Int32
				srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
					attempts.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					chunk, _ := json.Marshal(map[string]any{
						"candidates": []map[string]any{{
							"content": map[string]any{
								"role":  "model",
								"parts": []map[string]any{{"text": truncatedToolJSON}},
							},
							"finishReason": tc.reason,
						}},
					})
					_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
				})
				eng := NewEngine(st, newMemSecrets(), nil)
				if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetGoogle, BaseURL: srv.URL, Model: "gemini-3.8-flash", APIKey: "gem-key"}); err != nil {
					t.Fatal(err)
				}
				if prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "测试 Gemini 截断", Timezone: "UTC"}); err == nil {
					t.Fatalf("expected error for Google %s, got proposal: %+v", tc.reason, prop)
				} else if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("error = %q, want %q", err.Error(), tc.wantSubstr)
				}
				if attempts.Load() != 1 {
					t.Fatalf("expected 1 attempt without fallback, got %d", attempts.Load())
				}
			})
		}
	})

	t.Run("custom_gateway_unknown_finish_reason_allowed", func(t *testing.T) {
		st := openTestStore(t)
		validArgs := `{"assistantMessage":"ok","summary":"自定义网关完成","ops":[{"op":"create_task","title":"网关兼容任务"}]}`
		srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			chunks := []map[string]any{
				{"id": "gw-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{"tool_calls": []map[string]any{{"index": 0, "id": "call_gw", "type": "function", "function": map[string]any{"name": "submit_task_proposal", "arguments": validArgs}}}}}}},
				{"id": "gw-1", "object": "chat.completion.chunk", "choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "eos"}}},
			}
			for _, c := range chunks {
				b, _ := json.Marshal(c)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		})
		eng := NewEngine(st, newMemSecrets(), nil)
		if _, err := eng.SaveConfig(ctx, SaveConfigInput{Enabled: true, Preset: PresetCustom, BaseURL: srv.URL, Model: "local-vllm", APIKey: "sk-gw"}); err != nil {
			t.Fatal(err)
		}
		prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "网关兼容任务", Timezone: "UTC"})
		if err != nil {
			t.Fatalf("expected non-standard 'eos' finish_reason (FinishReasonUnknown) to succeed, got: %v", err)
		}
		if len(prop.Items) != 1 || prop.Items[0].TargetTitle != "网关兼容任务" {
			t.Fatalf("unexpected proposal: %+v", prop.Items)
		}
	})
}

type stubStreamModel struct {
	fantasy.LanguageModel
	streamFn func(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error)
}

func (m *stubStreamModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	return m.streamFn(ctx, call)
}

func TestConsumeModelStreamDirectEdgeCasesAndFallbackGuards(t *testing.T) {
	// 1. FinishReasonOther with complete ToolCall succeeds; partial ToolInputDelta without ToolCall is NOT promoted.
	t.Run("finish_reason_other_and_no_toolbuf_promotion", func(t *testing.T) {
		completeModel := &stubStreamModel{
			streamFn: func(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
				return func(yield func(fantasy.StreamPart) bool) {
					if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeToolInputDelta, Delta: `{"ok":true}`}) {
						return
					}
					if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ToolCallInput: `{"ok":true}`}) {
						return
					}
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonOther})
				}, nil
			},
		}
		out, err := consumeModelStream(context.Background(), completeModel, fantasy.Call{}, nil)
		if err != nil || out.toolInput != `{"ok":true}` || out.toolChars != len(`{"ok":true}`) {
			t.Fatalf("expected FinishReasonOther with ToolCall to succeed, got out=%+v err=%v", out, err)
		}

		deltaOnlyModel := &stubStreamModel{
			streamFn: func(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
				return func(yield func(fantasy.StreamPart) bool) {
					if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeToolInputDelta, Delta: `{"ops":[{"op":"create_task"`}) {
						return
					}
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonOther})
				}, nil
			},
		}
		var progressChars int
		out, err = consumeModelStream(context.Background(), deltaOnlyModel, fantasy.Call{}, func(ev StreamEvent) {
			if ev.Kind == "tool_progress" {
				progressChars = ev.Chars
			}
		})
		if err != nil {
			t.Fatalf("unexpected error on FinishReasonOther delta-only stream: %v", err)
		}
		if out.toolInput != "" {
			t.Fatalf("expected no toolBuf promotion when StreamPartTypeToolCall absent, got %q", out.toolInput)
		}
		if out.toolChars == 0 || progressChars != out.toolChars {
			t.Fatalf("expected toolChars and tool_progress to be tracked, got toolChars=%d progress=%d", out.toolChars, progressChars)
		}
	})

	// 2. Stream ending cleanly without StreamPartTypeFinish returns errStreamIncomplete.
	t.Run("missing_finish_returns_incomplete_error", func(t *testing.T) {
		m := &stubStreamModel{
			streamFn: func(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
				return func(yield func(fantasy.StreamPart) bool) {
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, Delta: `{"summary":"no-finish"}`})
				}, nil
			},
		}
		if _, err := consumeModelStream(context.Background(), m, fantasy.Call{}, nil); !errors.Is(err, errStreamIncomplete) {
			t.Fatalf("expected errStreamIncomplete, got %v", err)
		}
	})

	// 3. Post-loop ctx.Err() takes precedence over !sawFinish when context cancels on final part.
	t.Run("post_loop_ctx_cancel_precedes_incomplete", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		m := &stubStreamModel{
			streamFn: func(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
				return func(yield func(fantasy.StreamPart) bool) {
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeReasoningDelta, Delta: "thinking"})
					cancel()
				}, nil
			},
		}
		if _, err := consumeModelStream(ctx, m, fantasy.Call{}, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from post-loop check, got %v", err)
		}
	})

	// 4. StreamPartTypeError with nil Error returns errStreamFinishError instead of silently continuing.
	t.Run("nil_error_stream_part_fails_closed", func(t *testing.T) {
		m := &stubStreamModel{
			streamFn: func(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
				return func(yield func(fantasy.StreamPart) bool) {
					if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: nil}) {
						return
					}
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
				}, nil
			},
		}
		if _, err := consumeModelStream(context.Background(), m, fantasy.Call{}, nil); !errors.Is(err, errStreamFinishError) {
			t.Fatalf("expected errStreamFinishError on nil StreamPartTypeError, got %v", err)
		}
	})

	// 5. TestConnection intentionally passes MaxOutputTokens=16 and MUST NOT reject finish_reason=length.
	t.Run("test_connection_permits_finish_reason_length", func(t *testing.T) {
		st := openTestStore(t)
		srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "ping-len",
				"object": "chat.completion",
				"choices": []map[string]any{{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": "ok"},
					"finish_reason": "length",
				}},
			})
		})
		eng := NewEngine(st, newMemSecrets(), nil)
		res, err := eng.TestConnection(context.Background(), ConnectionTestInput{
			Preset:  PresetDeepSeek,
			BaseURL: srv.URL,
			Model:   "deepseek-reasoner",
			APIKey:  "sk-ping",
		})
		if err != nil || !res.OK {
			t.Fatalf("expected TestConnection to succeed when finish_reason=length under MaxOutputTokens=16, got (%+v, %v)", res, err)
		}
	})

	// 5. shouldFallbackWithoutTools structural guards.
	t.Run("should_fallback_without_tools_guards", func(t *testing.T) {
		bg := context.Background()
		for _, blockedErr := range []error{
			errStreamTruncated,
			errStreamContentFiltered,
			errStreamFinishError,
			errStreamIncomplete,
			fantasy.NewIncompleteStreamError(),
			fmt.Errorf("wrapped: %w", io.ErrUnexpectedEOF),
		} {
			if shouldFallbackWithoutTools(bg, blockedErr, streamOutcome{}) {
				t.Fatalf("expected no fallback for %v", blockedErr)
			}
		}
		toolInvalidErr := errors.New("tool choice is invalid")
		if shouldFallbackWithoutTools(bg, toolInvalidErr, streamOutcome{reasoning: "partial"}) {
			t.Fatal("expected no fallback once reasoning was emitted")
		}
		if shouldFallbackWithoutTools(bg, toolInvalidErr, streamOutcome{toolChars: 12}) {
			t.Fatal("expected no fallback once toolChars > 0")
		}
		badReq := &fantasy.ProviderError{StatusCode: http.StatusBadRequest, Message: "tool_choice rejected"}
		if !shouldFallbackWithoutTools(bg, badReq, streamOutcome{}) {
			t.Fatal("expected 400 ProviderError on empty streamOutcome to allow fallback")
		}
		if shouldFallbackWithoutTools(bg, &fantasy.ProviderError{StatusCode: http.StatusUnauthorized}, streamOutcome{}) {
			t.Fatal("expected 401 ProviderError to never fall back")
		}
	})
}
