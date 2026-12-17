package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silent9669/tsunagi/internal/catalog"
	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/events"
	"github.com/silent9669/tsunagi/internal/provider"
	"github.com/silent9669/tsunagi/internal/tui/app"
)

func tempConfigHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Dir(config.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSaveChainClaudeFirstUsesClaudeFallback(t *testing.T) {
	tempConfigHome(t)
	err := (backend{}).SaveChain([]string{app.ClaudeModel, "groq/llama", "google/gemini"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "" {
		t.Fatalf("model = %q, want Claude default", cfg.Model)
	}
	if cfg.ClaudeFallback != "claude/auto" {
		t.Fatalf("claude_fallback = %q", cfg.ClaudeFallback)
	}
	got := cfg.Combos["claude/auto"].Targets
	if len(got) != 2 || got[0] != "groq/llama" || got[1] != "google/gemini" {
		t.Fatalf("fallback combo targets = %v", got)
	}
}

func TestSaveChainClaudeWithOneFallbackStoresDirectTarget(t *testing.T) {
	tempConfigHome(t)
	if err := (backend{}).SaveChain([]string{app.ClaudeModel, "groq/llama"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "" || cfg.ClaudeFallback != "groq/llama" {
		t.Fatalf("model=%q fallback=%q", cfg.Model, cfg.ClaudeFallback)
	}
	if _, ok := cfg.Combos["claude/auto"]; ok {
		t.Fatal("a single fallback must not become a combo")
	}
}

func TestSaveChainNonClaudeComboAndPlainModel(t *testing.T) {
	tempConfigHome(t)
	if err := (backend{}).SaveChain([]string{"groq/llama", "google/gemini"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "groq/auto" {
		t.Fatalf("model = %q", cfg.Model)
	}
	got := cfg.Combos["groq/auto"].Targets
	if len(got) != 2 || got[0] != "groq/llama" {
		t.Fatalf("targets = %v", got)
	}

	if err := (backend{}).SaveChain([]string{"groq/llama"}); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "groq/llama" {
		t.Fatalf("single-target model = %q", cfg.Model)
	}
}

func TestSaveChainDropsEmptyAndDuplicateTargets(t *testing.T) {
	tempConfigHome(t)
	if err := (backend{}).SaveChain([]string{"groq/llama", "", "groq/llama"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "groq/llama" {
		t.Fatalf("model = %q", cfg.Model)
	}
	if len(cfg.Combos) != 0 {
		t.Fatalf("unexpected combos: %+v", cfg.Combos)
	}
}

func TestSaveChainRejectsGenericClaudeFallback(t *testing.T) {
	tempConfigHome(t)
	if err := (backend{}).SaveChain([]string{"groq/llama", app.ClaudeModel}); err == nil {
		t.Fatal("generic Claude fallback accepted")
	}
}

func TestDetectModelsFindsLocalProviderModels(t *testing.T) {
	tempConfigHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Write([]byte(`{"data":[{"id":"tiny-local"},{"id":"big-local"}]}`))
	}))
	defer srv.Close()
	body := `{"providers":[{"name":"localtest","base_url":"` + srv.URL + `/v1","dialect":"openai-chat","local":true}]}`
	if err := os.WriteFile(config.Path(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ch := (backend{}).DetectModels(context.Background())
	if ch == nil {
		t.Fatal("no detection channel")
	}
	got, ok := <-ch
	if !ok || len(got["localtest"]) != 2 || got["localtest"][0] != "tiny-local" {
		t.Fatalf("detected = %+v ok=%v", got, ok)
	}
}

func TestCodingCapableModelFiltersNonChatModels(t *testing.T) {
	for _, bad := range []string{"codestral-embed", "mistral-ocr-latest", "voxtral-mini-tts-3", "voxtral-mini-transcribe-3", "mistral-moderation-2603"} {
		if codingCapableModel("mistral", bad) {
			t.Fatalf("%s was treated as coding-capable", bad)
		}
	}
	for _, good := range []string{"mistral-large-latest", "codestral-latest", "glm-5", "tiny-local"} {
		if !codingCapableModel("mistral", good) {
			t.Fatalf("%s was filtered out", good)
		}
	}
}

func TestPickModelsRanksRecentlyUsedModelHigher(t *testing.T) {
	tempConfigHome(t)
	if err := os.WriteFile(config.Path(), []byte(`{"providers":[{"name":"localtest","base_url":"http://127.0.0.1/v1","dialect":"openai-chat","local":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(catalog.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.Path(), []byte(`{"providers":[{"id":"localtest","name":"Local","api":"http://127.0.0.1/v1","dialect":"openai-chat","models":["big","tiny"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	lines := `{"t":"` + now + `","provider":"localtest","model":"localtest/big","path":"/v1/messages","status":200}` + "\n" +
		`{"t":"` + now + `","provider":"localtest","model":"localtest/tiny","path":"/v1/messages","status":200}` + "\n"
	eventsDir, err := events.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(eventsDir, "events-1.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := (backend{}).PickModels()
	used := map[string]int{}
	for _, r := range rows {
		used[r.Name] = r.Used
	}
	if used["localtest/tiny"] <= used["localtest/big"] {
		t.Fatalf("recency rank tiny=%d big=%d rows=%+v", used["localtest/tiny"], used["localtest/big"], rows)
	}
}

func TestSaveChainRejectsNestedCombo(t *testing.T) {
	tempConfigHome(t)
	if err := config.SetCombo(config.Path(), "free/auto", []string{"groq/one"}); err != nil {
		t.Fatal(err)
	}
	err := (backend{}).SaveChain([]string{"free/auto", "google/two"})
	if err == nil || !strings.Contains(err.Error(), "cannot be nested") {
		t.Fatalf("err = %v", err)
	}
}

func TestSaveChainAvoidsSelfTargetNamedAuto(t *testing.T) {
	tempConfigHome(t)
	if err := (backend{}).SaveChain([]string{"free/auto", "google/two"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	combo := cfg.Combos["free/auto-2"]
	if len(combo.Targets) != 2 || combo.Targets[0] != "free/auto" {
		t.Fatalf("combos = %+v", cfg.Combos)
	}
	if cfg.Model != "free/auto-2" {
		t.Fatalf("model = %q", cfg.Model)
	}
}

func TestPickProvidersKeepsPlanAndFreeAPIIdentitySeparate(t *testing.T) {
	tempConfigHome(t)
	stubs := (backend{}).PickProviders()
	kinds := map[string]string{}
	for _, stub := range stubs {
		kinds[stub.Name] = stub.Kind
	}
	if kinds["zai"] != "plan" {
		t.Fatalf("zai kind = %q", kinds["zai"])
	}
	if kinds["zai-api"] != "free" {
		t.Fatalf("zai-api kind = %q", kinds["zai-api"])
	}
}

func TestKeylessCatalogueModelsRankBelowKeyedAndLiveRows(t *testing.T) {
	tempConfigHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.Path(), []byte(`{"providers":[{"id":"kilo","name":"Kilo","api":"https://kilo.example/v1","dialect":"openai-chat","models":["free-1"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := (backend{}).PickModels()
	for _, row := range rows {
		if row.Name == "kilo/free-1" && row.Used >= 20 {
			t.Fatalf("keyless row outranks keyed/live rows: %+v", row)
		}
	}
}

func TestPickProvidersCarriesSignInAuth(t *testing.T) {
	tempConfigHome(t)
	for _, stub := range (backend{}).PickProviders() {
		if stub.Name == "chatgpt" {
			if stub.Auth != "chatgpt" {
				t.Fatalf("chatgpt auth = %q", stub.Auth)
			}
			return
		}
	}
	t.Fatal("chatgpt provider missing")
}

func TestCheckKeyProviderRejectsKnownMismatchWithoutLeakingKey(t *testing.T) {
	if err := checkKeyProvider("groq", "sk-or-v1-secret"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
	if err := checkKeyProvider("openrouter", "sk-or-v1-secret"); err != nil {
		t.Fatalf("matching key rejected: %v", err)
	}
	if err := checkKeyProvider("tokenharbor", "thk_live_secret"); err != nil {
		t.Fatalf("Token Harbor key rejected: %v", err)
	}
	if err := checkKeyProvider("mistral", "sk-ant-secret"); err == nil {
		t.Fatal("Claude key accepted for a provider")
	}
	if err := checkKeyProvider("mistral", "unrecognised"); err != nil {
		t.Fatalf("unknown prefix rejected: %v", err)
	}
	if err := checkKeyProvider("openrouter-proxy", "gsk_custom_gateway_key"); err != nil {
		t.Fatalf("custom gateway key rejected: %v", err)
	}
}

func TestPickModelsDoesNotOfferTheAnthropicAccount(t *testing.T) {
	tempConfigHome(t)
	claudeDir := filepath.Join(os.Getenv("HOME"), ".claude")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	before := `{"model":"sonnet","other":true}`
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, row := range (backend{}).PickModels() {
		if row.Name == app.ClaudeModel || row.Prov == "claude" || row.Prov == "anthropic" {
			t.Fatalf("Anthropic/Claude account offered in picker: %+v", row)
		}
	}
	after, _ := os.ReadFile(filepath.Join(claudeDir, "settings.json"))
	if string(after) != before {
		t.Fatalf("Claude settings changed: %s", after)
	}
}

func TestSaveChainDoesNotOverwriteADifferentAutoCombo(t *testing.T) {
	tempConfigHome(t)
	if err := config.SetCombo(config.Path(), "groq/auto", []string{"groq/other"}); err != nil {
		t.Fatal(err)
	}
	if err := (backend{}).SaveChain([]string{"groq/llama", "google/gemini"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Combos["groq/auto"].Targets; len(got) != 1 || got[0] != "groq/other" {
		t.Fatalf("existing combo overwritten: %+v", cfg.Combos["groq/auto"])
	}
	if cfg.Model != "groq/auto-2" {
		t.Fatalf("model = %q combos=%+v", cfg.Model, cfg.Combos)
	}
}

func TestSaveChainClaudeFallbackDoesNotOverwriteDifferentAutoCombo(t *testing.T) {
	tempConfigHome(t)
	if err := config.SetCombo(config.Path(), "claude/auto", []string{"groq/other"}); err != nil {
		t.Fatal(err)
	}
	if err := (backend{}).SaveChain([]string{app.ClaudeModel, "groq/llama", "google/gemini"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Combos["claude/auto"].Targets; len(got) != 1 || got[0] != "groq/other" {
		t.Fatalf("existing combo overwritten: %+v", cfg.Combos["claude/auto"])
	}
	if cfg.ClaudeFallback != "claude/auto-2" {
		t.Fatalf("claude_fallback = %q combos=%+v", cfg.ClaudeFallback, cfg.Combos)
	}
}

func TestKeylessRowsShowTheirDataPolicy(t *testing.T) {
	tempConfigHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.Path(), []byte(`{"providers":[{"id":"kilo","name":"Kilo","api":"https://kilo.example/v1","dialect":"openai-chat","models":["free-1"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, row := range (backend{}).PickModels() {
		if row.Name == "kilo/free-1" {
			if !strings.Contains(row.Note, "trains") {
				t.Fatalf("keyless trains row hides data policy: %+v", row)
			}
			return
		}
	}
	t.Fatal("kilo row missing")
}

func TestPickProvidersUsesCatalogueDisplayNames(t *testing.T) {
	tempConfigHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.Path(), []byte(`{"providers":[{"id":"cerebras","name":"Cerebras","api":"https://api.cerebras.ai/v1","dialect":"openai-chat","models":["llama3.1-8b"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, stub := range (backend{}).PickProviders() {
		if stub.Name == "cerebras" {
			if stub.Label != "Cerebras" {
				t.Fatalf("catalogue display label = %q", stub.Label)
			}
			return
		}
	}
	t.Fatal("cerebras provider missing")
}

func TestPickProvidersLabelsBuiltins(t *testing.T) {
	tempConfigHome(t)
	labels := map[string]string{}
	for _, stub := range (backend{}).PickProviders() {
		labels[stub.Name] = stub.Label
	}
	if labels["chatgpt"] != "ChatGPT" || labels["mistral"] != "Mistral" || labels["tokenharbor"] != "Token Harbor" {
		t.Fatalf("built-in labels = %+v", labels)
	}
}

func TestTokenHarborBuiltinUsesTheAnthropicEndpoint(t *testing.T) {
	for _, p := range provider.Builtin() {
		if p.Name != "tokenharbor" {
			continue
		}
		if p.BaseURL != "https://tokenharbor.ai" || p.Dialect != provider.Anthropic {
			t.Fatalf("tokenharbor = %+v", p)
		}
		return
	}
	t.Fatal("tokenharbor missing from provider.Builtin")
}
