package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMultiLLMModelConfigAndAnthropicChat(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()

	var anthropicCalls int
	anthropic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		anthropicCalls++
		if r.URL.Path != "/v1/messages" {
			t.Errorf("anthropic path = %q, want /v1/messages", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "sk-ant-test-key" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		if r.Header.Get("anthropic-version") == "" {
			t.Errorf("missing anthropic-version header")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"hello from claude"}]}`))
	}))
	defer anthropic.Close()

	// First model becomes default automatically.
	code, m1, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"name": "DeepSeek Chat", "protocol": "openai-compatible", "base_url": "http://127.0.0.1:1/v1",
		"model": "deepseek-chat", "api_key": "sk-one", "temperature": 0.4,
	})
	if code != 201 || m1["is_default"] != true || m1["name"] != "DeepSeek Chat" {
		t.Fatalf("create model1: %d %s", code, raw)
	}
	model1ID := int64(m1["id"].(float64))

	code, m2, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"name": "Claude", "protocol": "anthropic", "base_url": anthropic.URL,
		"model": "claude-test", "api_key": "sk-ant-test-key", "temperature": 0.2, "is_default": true,
	})
	if code != 201 || m2["is_default"] != true || m2["protocol"] != "anthropic" {
		t.Fatalf("create model2: %d %s", code, raw)
	}
	if strings.Contains(raw, "sk-ant-test-key") {
		t.Fatal("API key leaked in model response")
	}
	if m2["api_key_tail"] != "-key" {
		t.Fatalf("api_key_tail = %v, want t-key", m2["api_key_tail"])
	}
	model2ID := int64(m2["id"].(float64))

	_, list, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/models", cookie, "", nil)
	if len(list["items"].([]any)) != 2 || int64(list["default_id"].(float64)) != model2ID {
		t.Fatalf("list models: %s", raw)
	}
	for _, item := range list["items"].([]any) {
		m := item.(map[string]any)
		if int64(m["id"].(float64)) == model1ID && m["is_default"] != false {
			t.Fatalf("old default not cleared: %s", raw)
		}
	}

	// Update model2 without api_key keeps the stored key.
	code, updated, raw := apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/models/"+itoa(model2ID), cookie, "", map[string]any{
		"name": "Claude Sonnet", "temperature": 0.3,
	})
	if code != 200 || updated["api_key_tail"] != "-key" || updated["name"] != "Claude Sonnet" {
		t.Fatalf("update model2: %d %s", code, raw)
	}

	// Invalid protocol is rejected.
	code, _, _ = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"protocol": "unknown", "base_url": "http://127.0.0.1:1/v1", "model": "x", "api_key": "k",
	})
	if code != 400 {
		t.Fatalf("invalid protocol code = %d, want 400", code)
	}

	// Saved-model test uses the Anthropic protocol.
	code, testRes, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models/"+itoa(model2ID)+"/test", cookie, "", map[string]any{})
	if code != 200 || testRes["ok"] != true {
		t.Fatalf("test model2: %d %s", code, raw)
	}

	// Chat with explicit model_id routes to Anthropic Messages API.
	_, _, chatRaw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{
		"message": "hi", "model_id": model2ID,
	})
	if !strings.Contains(chatRaw, "hello from claude") || anthropicCalls == 0 {
		t.Fatalf("anthropic chat did not stream expected content: %s", chatRaw)
	}

	// Set default back to model1, then delete model1 -> model2 becomes default again.
	code, _, raw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models/"+itoa(model1ID)+"/default", cookie, "", nil)
	if code != 200 {
		t.Fatalf("set default: %d %s", code, raw)
	}
	code, _, raw = apiJSON(t, srv.Config.Handler, "DELETE", "/api/llm/models/"+itoa(model1ID), cookie, "", nil)
	if code != 204 {
		t.Fatalf("delete model1: %d %s", code, raw)
	}
	_, list2, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/models", cookie, "", nil)
	if len(list2["items"].([]any)) != 1 || int64(list2["default_id"].(float64)) != model2ID {
		t.Fatalf("after delete: %s", raw)
	}

	// Legacy config endpoint remains available and mirrors the default model.
	code, cfg, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/config", cookie, "", nil)
	if code != 200 || cfg["configured"] != true || cfg["model"] != "claude-test" {
		t.Fatalf("legacy config view: %d %s", code, raw)
	}
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLLMChannelsEnabledAndTemperature(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()

	var captured struct {
		Model       string  `json:"model"`
		Temperature float64 `json:"temperature"`
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok-response"}}]}`))
	}))
	defer fake.Close()

	// Create a channel (disabled state / protocol / key all belong to the channel).
	code, ch, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/channels", cookie, "", map[string]any{
		"name": "测试渠道", "protocol": "openai-compatible", "base_url": fake.URL + "/v1", "api_key": "sk-channel-secret", "enabled": true,
	})
	if code != 201 || ch["enabled"] != true || ch["protocol"] != "openai-compatible" {
		t.Fatalf("create channel: %d %s", code, raw)
	}
	if strings.Contains(raw, "sk-channel-secret") {
		t.Fatal("channel API key leaked")
	}
	channelID := int64(ch["id"].(float64))

	// Add two models under the same channel, no api_key needed.
	code, m1, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"channel_id": channelID, "name": "模型 A", "model": "fake-a", "temperature": 0.2, "is_default": true,
	})
	if code != 201 || int64(m1["channel_id"].(float64)) != channelID || m1["channel_enabled"] != true || m1["api_key_set"] != true {
		t.Fatalf("create model under channel: %d %s", code, raw)
	}
	modelA := int64(m1["id"].(float64))
	code, m2, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"channel_id": channelID, "name": "模型 B", "model": "fake-b", "temperature": 0.5,
	})
	if code != 201 {
		t.Fatalf("create model2: %d %s", code, raw)
	}
	modelB := int64(m2["id"].(float64))

	// List channels returns nested models.
	_, chList, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/channels", cookie, "", nil)
	items := chList["items"].([]any)
	if len(items) != 1 || len(items[0].(map[string]any)["models"].([]any)) != 2 {
		t.Fatalf("channels list: %s", raw)
	}

	// Channel test endpoint works before/without persisting anything extra.
	code, testRes, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/channels/"+itoa(channelID)+"/test", cookie, "", map[string]any{"model": "fake-a"})
	if code != 200 || testRes["ok"] != true {
		t.Fatalf("test channel: %d %s", code, raw)
	}

	// Chat with temperature override uses the channel's model and persists temperature.
	_, _, chatRaw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{
		"message": "hello", "model_id": modelB, "temperature": 1.3,
	})
	if !strings.Contains(chatRaw, "ok-response") || captured.Model != "fake-b" || captured.Temperature != 1.3 {
		t.Fatalf("chat capture model=%q temp=%v raw=%s", captured.Model, captured.Temperature, chatRaw)
	}
	_, convs, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/conversations", cookie, "", nil)
	conv := convs["items"].([]any)[0].(map[string]any)
	if int64(conv["model_id"].(float64)) != modelB || conv["temperature"].(float64) != 1.3 {
		t.Fatalf("conversation model/temperature: %s", raw)
	}

	// Disable channel: chat must reject it; re-enable works again.
	code, _, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/channels/"+itoa(channelID), cookie, "", map[string]any{"enabled": false})
	if code != 200 {
		t.Fatalf("disable channel: %d %s", code, raw)
	}
	code, _, raw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{"message": "hi", "model_id": modelA})
	if code != 400 || !strings.Contains(raw, "llm_channel_disabled") {
		t.Fatalf("disabled channel chat = %d %s", code, raw)
	}
	// When every channel is disabled, a new unbound chat has no available model.
	code, _, raw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{"message": "hi"})
	if code != 400 || !strings.Contains(raw, "llm_not_configured") {
		t.Fatalf("all channels disabled chat = %d %s", code, raw)
	}
	code, _, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/channels/"+itoa(channelID), cookie, "", map[string]any{"enabled": true})
	if code != 200 {
		t.Fatalf("enable channel: %d %s", code, raw)
	}

	// Deleting the channel removes its models and clears default.
	code, _, raw = apiJSON(t, srv.Config.Handler, "DELETE", "/api/llm/channels/"+itoa(channelID), cookie, "", nil)
	if code != 204 {
		t.Fatalf("delete channel: %d %s", code, raw)
	}
	_, modelsAfter, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/models", cookie, "", nil)
	if len(modelsAfter["items"].([]any)) != 0 {
		t.Fatalf("models after channel delete: %s", raw)
	}
}

func TestLLMTemperatureSettingsAndOverrides(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()

	var captured struct {
		Model       string  `json:"model"`
		Temperature float64 `json:"temperature"`
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer fake.Close()

	code, settings, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/temperature-settings", cookie, "", nil)
	if code != 200 || settings["default_temperature"].(float64) != 0.2 || settings["min_temperature"].(float64) != 0 || settings["max_temperature"].(float64) != 2 {
		t.Fatalf("default temperature settings: %d %s", code, raw)
	}
	for _, bad := range []map[string]any{
		{"min_temperature": 1.0, "max_temperature": 1.0},
		{"min_temperature": 0.5, "max_temperature": 1.0, "default_temperature": 0.2},
		{"max_temperature": 2.5},
	} {
		code, _, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/temperature-settings", cookie, "", bad)
		if code != 400 {
			t.Fatalf("invalid settings accepted (%v): %d %s", bad, code, raw)
		}
	}
	code, settings, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/temperature-settings", cookie, "", map[string]any{
		"default_temperature": 0.5, "min_temperature": 0.1, "max_temperature": 1.2,
	})
	if code != 200 || settings["default_temperature"].(float64) != 0.5 || settings["min_temperature"].(float64) != 0.1 || settings["max_temperature"].(float64) != 1.2 {
		t.Fatalf("save settings: %d %s", code, raw)
	}

	code, ch, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/channels", cookie, "", map[string]any{
		"name": "温度渠道", "protocol": "openai-compatible", "base_url": fake.URL + "/v1", "api_key": "sk-temp",
	})
	if code != 201 {
		t.Fatalf("create channel: %d %s", code, raw)
	}
	channelID := int64(ch["id"].(float64))

	// Without explicit temperature the model follows the global default.
	code, m1, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"channel_id": channelID, "name": "默认温度模型", "model": "fake-default",
	})
	if code != 201 || m1["temperature_custom"] != false || m1["temperature"].(float64) != 0.5 {
		t.Fatalf("create default-temperature model: %d %s", code, raw)
	}
	modelDefault := int64(m1["id"].(float64))

	// Out-of-range custom temperature is rejected.
	code, _, raw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"channel_id": channelID, "name": "越界模型", "model": "fake-bad", "temperature": 1.5,
	})
	if code != 400 {
		t.Fatalf("out of range model temperature accepted: %d %s", code, raw)
	}

	code, m2, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/models", cookie, "", map[string]any{
		"channel_id": channelID, "name": "单独温度模型", "model": "fake-custom", "temperature": 0.9,
	})
	if code != 201 || m2["temperature_custom"] != true || m2["temperature"].(float64) != 0.9 {
		t.Fatalf("create custom-temperature model: %d %s", code, raw)
	}
	modelCustom := int64(m2["id"].(float64))

	// Chat uses global default for models without custom temperature.
	_, _, chatRaw := apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{
		"message": "hi", "model_id": modelDefault,
	})
	if !strings.Contains(chatRaw, "ok") || captured.Model != "fake-default" || captured.Temperature != 0.5 {
		t.Fatalf("default model chat temp = %v raw=%s", captured.Temperature, chatRaw)
	}
	// Chat uses the model override.
	_, _, chatRaw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{
		"message": "hi", "model_id": modelCustom,
	})
	if !strings.Contains(chatRaw, "ok") || captured.Model != "fake-custom" || captured.Temperature != 0.9 {
		t.Fatalf("custom model chat temp = %v raw=%s", captured.Temperature, chatRaw)
	}
	// Explicit temperature must be within the configured range.
	code, _, raw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{
		"message": "hi", "model_id": modelCustom, "temperature": 1.3,
	})
	if code != 400 || !strings.Contains(raw, "temperature") {
		t.Fatalf("out-of-range chat temp accepted: %d %s", code, raw)
	}
	_, _, chatRaw = apiJSON(t, srv.Config.Handler, "POST", "/api/llm/chat", cookie, "", map[string]any{
		"message": "hi", "model_id": modelCustom, "temperature": 1.2,
	})
	if captured.Temperature != 1.2 {
		t.Fatalf("explicit chat temp = %v raw=%s", captured.Temperature, chatRaw)
	}

	// Switch a model between custom and global default.
	code, m1, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/models/"+itoa(modelDefault), cookie, "", map[string]any{"temperature": 1.1})
	if code != 200 || m1["temperature_custom"] != true || m1["temperature"].(float64) != 1.1 {
		t.Fatalf("set custom temp: %d %s", code, raw)
	}
	code, m1, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/models/"+itoa(modelDefault), cookie, "", map[string]any{"temperature": nil})
	if code != 200 || m1["temperature_custom"] != false || m1["temperature"].(float64) != 0.5 {
		t.Fatalf("revert to default temp: %d %s", code, raw)
	}

	// Changing the global default is reflected by models that follow it.
	code, _, raw = apiJSON(t, srv.Config.Handler, "PUT", "/api/llm/temperature-settings", cookie, "", map[string]any{"default_temperature": 0.4})
	if code != 200 {
		t.Fatalf("update default temp: %d %s", code, raw)
	}
	_, chList, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/channels", cookie, "", nil)
	models := chList["items"].([]any)[0].(map[string]any)["models"].([]any)
	var defaultTemp float64
	for _, item := range models {
		if int64(item.(map[string]any)["id"].(float64)) == modelDefault {
			defaultTemp = item.(map[string]any)["temperature"].(float64)
		}
	}
	if defaultTemp != 0.4 {
		t.Fatalf("global default not applied to follower model: %v %s", defaultTemp, raw)
	}
	code, cfg, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/llm/config", cookie, "", nil)
	if code != 200 || cfg["temperature"].(float64) != 0.4 {
		t.Fatalf("legacy config temperature view: %d %s", code, raw)
	}
}
