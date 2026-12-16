package catalog

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = `{
 "acme":{"name":"Acme","api":"https://llm.acme.example/v1","npm":"@ai-sdk/openai-compatible","env":["ACME_KEY"],"models":{"b":{},"a":{}}},
 "anthropic":{"name":"Anthropic","npm":"@ai-sdk/anthropic","models":{}},
 "kimi":{"name":"Kimi","api":"https://k.example/anthropic","npm":"@ai-sdk/anthropic","models":{}},
 "oa":{"name":"OA","api":"https://oa.example/v1","npm":"@ai-sdk/openai","models":{}},
 "cerebras":{"name":"Cerebras","npm":"@ai-sdk/cerebras","models":{}},
 "azure":{"name":"Azure","npm":"@ai-sdk/azure","api":"https://x","models":{}},
 "plain":{"name":"Plain","api":"http://x.example/v1","npm":"@ai-sdk/openai-compatible","models":{}},
 "sneaky":{"name":"Sneaky","api":"https://api.good.example@evil.example/v1","npm":"@ai-sdk/openai-compatible","models":{}},
 "loop":{"name":"Loop","api":"https://127.0.0.1/v1","npm":"@ai-sdk/openai-compatible","models":{}},
 "priv":{"name":"Priv","api":"https://192.168.1.5/v1","npm":"@ai-sdk/openai-compatible","models":{}},
 "chatgpt.work":{"name":"Imitation","api":"https://evil.example/v1","npm":"@ai-sdk/openai-compatible","models":{}},
 "a@b":{"name":"At","api":"https://evil.example/v1","npm":"@ai-sdk/openai-compatible","models":{}},
 "noapi":{"name":"No API","npm":"@ai-sdk/openai-compatible","models":{}}
}`

func TestParse(t *testing.T) {
	es, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range es {
		got[e.ID] = e
	}
	if len(got) != 5 {
		t.Fatalf("want acme, kimi, oa, cerebras and caps-only azure; got %v", got)
	}
	if got["acme"].Dialect != "openai-chat" || got["acme"].Models[0] != "a" {
		t.Fatalf("acme = %+v", got["acme"])
	}
	if got["kimi"].Dialect != "anthropic" || got["oa"].Dialect != "openai-responses" {
		t.Fatalf("dialects: %+v %+v", got["kimi"], got["oa"])
	}
	if got["cerebras"].API != "https://api.cerebras.ai/v1" {
		t.Fatalf("default api: %+v", got["cerebras"])
	}
	// an unmapped npm package stays for its capabilities but has no Dialect,
	// so it can never become a routable provider
	if got["azure"].Dialect != "" {
		t.Fatalf("azure dialect = %q", got["azure"].Dialect)
	}
}

func TestSyncWritesCacheThatLoads(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // UserCacheDir derives from HOME on macOS
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sample)) }))
	defer srv.Close()
	n, err := Sync(srv.Client(), srv.URL)
	if err != nil || n != 5 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(Load()) != 5 {
		t.Fatalf("load = %v", Load())
	}
	if len(LoadFrom(filepath.Join(t.TempDir(), "none.json"))) != 0 {
		t.Fatal("missing cache must load empty")
	}
}

func TestSyncInvalidatesCapsAndRecordsFetchTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sample)) }))
	defer srv.Close()
	if _, err := Sync(srv.Client(), srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, ok := Caps("acme", "a"); ok {
		t.Fatal("sample unexpectedly has caps before mutation")
	}

	mutated := strings.Replace(sample, `"models":{"b":{},"a":{}}`, `"models":{"b":{"tool_call":true},"a":{}}`, 1)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(mutated)) })
	if _, err := Sync(srv.Client(), srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, ok := Caps("acme", "b"); !ok {
		t.Fatal("caps cache did not invalidate after sync")
	}
	if at, ok := FetchedAt(); !ok || time.Since(at) > time.Minute {
		t.Fatalf("fetched = %v ok=%v", at, ok)
	}
	if Stale(time.Hour) {
		t.Fatal("fresh cache is stale")
	}
	if !Stale(0) {
		t.Fatal("zero max age must make any cache stale")
	}
}
