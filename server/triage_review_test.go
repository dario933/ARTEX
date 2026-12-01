package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
)

// A triage profile is a stored base_url, so the decision endpoint has to pass the
// same guard the model-list path uses: without it, pointing the profile at an
// internal host makes the server dial that host on every report_finding.
func TestTriageHTTPClientGuard(t *testing.T) {
	s := &Server{}
	t.Setenv(LLMPrivateEndpointsEnv, "")
	if c := s.triageHTTPClient("http://127.0.0.1:8099/v1"); c != nil {
		t.Fatal("private triage endpoint was accepted without an allow-list entry")
	}
	if c := s.triageHTTPClient("http://169.254.169.254/latest"); c != nil {
		t.Fatal("metadata address was accepted as a triage endpoint")
	}
	t.Setenv(LLMPrivateEndpointsEnv, "127.0.0.1:8099")
	if c := s.triageHTTPClient("http://127.0.0.1:8099/v1"); c == nil {
		t.Fatal("allow-listed private triage endpoint was refused")
	}
}

// A stored profile id that matches nothing resolves to "off" at run time, which
// reads as a broken dedup instead of a rejected setting; out-of-range thresholds
// are silently ignored by the agent. Both are rejected at save time now.
func TestTriageSettingsValidation(t *testing.T) {
	skipWithoutDSN(t)
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	clear := func() {
		for _, k := range []string{settingTriageProfile, settingTriageMinConfidence} {
			if _, err := m.pg.Exec(`DELETE FROM settings WHERE key=$1`, k); err != nil {
				t.Error(err)
			}
		}
	}
	clear()
	defer clear()

	pid, err := m.pg.SaveProfile(&db.LLMProfile{Name: "triage-test", Format: "openai",
		BaseURL: "http://127.0.0.1:8099/v1", Model: "pplx-decider", APIKey: "sk-test"})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, m, t.TempDir(), t.TempDir(), t.TempDir())
	defer stopTestServer(t, s, cancel)
	token, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatal(err)
	}
	do := func(body string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	for _, bad := range []string{
		`{"triage_profile_id":-5}`,
		`{"triage_profile_id":999888777}`,
		`{"triage_min_confidence":-0.2}`,
		`{"triage_min_confidence":1.7}`,
	} {
		if code := do(bad); code != 400 {
			t.Errorf("PUT %s: %d, want 400", bad, code)
		}
	}
	if v, ok, _ := m.pg.GetSetting(settingTriageProfile); ok {
		t.Fatalf("rejected PUT stored triage_profile_id=%q", v)
	}

	good := `{"triage_profile_id":` + strconv.FormatInt(pid, 10) + `,"triage_min_confidence":0.45}`
	if code := do(good); code != 200 {
		t.Fatalf("PUT %s: %d, want 200", good, code)
	}
	if v, _, _ := m.pg.GetSetting(settingTriageProfile); v != strconv.FormatInt(pid, 10) {
		t.Fatalf("stored triage_profile_id = %q, want %d", v, pid)
	}
	if v, _, _ := m.pg.GetSetting(settingTriageMinConfidence); v != "0.450" {
		t.Fatalf("stored triage_min_confidence = %q, want 0.450", v)
	}
	// 0 is the documented way to turn the check off and must stay accepted.
	if code := do(`{"triage_profile_id":0}`); code != 200 {
		t.Fatalf("PUT triage_profile_id=0: %d, want 200", code)
	}
	var got map[string]any
	req := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if v, _ := got["triage_profile_id"].(float64); int64(v) != 0 {
		t.Fatalf("GET settings triage_profile_id = %v, want 0", got["triage_profile_id"])
	}
}

func TestTriageClientCacheReusesFallbackPure(t *testing.T) {
	var systemOneCalls, chatCalls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/systemone"):
			systemOneCalls.Add(1)
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			chatCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": `{"duplicate_of": 98, "confidence": 0.9}`}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()

	u, err := url.Parse(mock.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(LLMPrivateEndpointsEnv, u.Host)

	s := &Server{}
	c1 := s.cachedTriageClient(77, mock.URL+"/v1", "hyperqwen", "sk-cache")
	c2 := s.cachedTriageClient(77, mock.URL+"/v1", "hyperqwen", "sk-cache")
	if c1 == nil || c2 == nil {
		t.Fatalf("expected non-nil triage clients, got %v / %v", c1, c2)
	}
	if c1 != c2 {
		t.Fatal("expected cachedTriageClient to return identical *agent.SystemOneClient for same key")
	}

	// Changing model or key produces a new client.
	c3 := s.cachedTriageClient(77, mock.URL+"/v1", "strata-mini", "sk-cache")
	if c3 == nil || c3 == c1 {
		t.Fatal("expected distinct cached client when model changes")
	}

	cand := agent.TriageCandidate{VulnClass: "sqli", Severity: "high", Name: "SQLi", Summary: "GET /api/items?q= injectable"}
	existing := []agent.TriageCandidate{{FindingID: 98, NodeID: 501, VulnClass: "sqli", Severity: "high", Name: "SQLi", Summary: "GET /api/items?q= injectable"}}
	if ans, err := c1.Duplicate(context.Background(), cand, existing); err != nil || ans.DuplicateOf != 98 || ans.DuplicateOfNode != 501 {
		t.Fatalf("first Duplicate = %+v, err=%v", ans, err)
	}
	// Fetching again from cache keeps the /chat/completions fallback without another 404.
	if ans, err := s.cachedTriageClient(77, mock.URL+"/v1", "hyperqwen", "sk-cache").Duplicate(context.Background(), cand, existing); err != nil || ans.DuplicateOf != 98 || ans.DuplicateOfNode != 501 {
		t.Fatalf("second Duplicate = %+v, err=%v", ans, err)
	}
	if gotSys, gotChat := systemOneCalls.Load(), chatCalls.Load(); gotSys != 1 || gotChat != 2 {
		t.Fatalf("calls = systemone:%d chat:%d, want 1/2", gotSys, gotChat)
	}

	// Removing host from allow-list invalidates cache lookup and refuses endpoint.
	t.Setenv(LLMPrivateEndpointsEnv, "")
	if refused := s.cachedTriageClient(77, mock.URL+"/v1", "hyperqwen", "sk-cache"); refused != nil {
		t.Fatal("expected nil triage client when allow-list no longer permits host")
	}
}

func TestTriageClientCachesFallbackStateAcrossCalls(t *testing.T) {
	skipWithoutDSN(t)
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	var systemOneCalls, chatCalls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/systemone"):
			systemOneCalls.Add(1)
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			chatCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": `{"duplicate_of": 98, "confidence": 0.9}`}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()

	u, err := url.Parse(mock.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(LLMPrivateEndpointsEnv, u.Host)

	pid, err := m.pg.SaveProfile(&db.LLMProfile{
		Name:    "triage-cache-test",
		Format:  "openai",
		BaseURL: mock.URL + "/v1",
		Model:   "hyperqwen",
		APIKey:  "sk-cache",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.pg.Exec(`DELETE FROM settings WHERE key=$1`, settingTriageProfile)
		_ = m.pg.DeleteProfile(pid)
	})
	if err := m.pg.SetSetting(settingTriageProfile, strconv.FormatInt(pid, 10)); err != nil {
		t.Fatal(err)
	}

	s := &Server{m: m}
	c1 := s.triageClient()
	c2 := s.triageClient()
	if c1 == nil || c2 == nil {
		t.Fatalf("expected non-nil triage clients, got %v / %v", c1, c2)
	}
	if c1 != c2 {
		t.Fatal("expected triageClient() to reuse cached *agent.SystemOneClient for identical profile config")
	}

	cand := agent.TriageCandidate{VulnClass: "sqli", Severity: "high", Name: "SQLi", Summary: "GET /api/items?q= injectable"}
	existing := []agent.TriageCandidate{{FindingID: 98, NodeID: 501, VulnClass: "sqli", Severity: "high", Name: "SQLi", Summary: "GET /api/items?q= injectable"}}
	ans1, err := c1.Duplicate(context.Background(), cand, existing)
	if err != nil || ans1.DuplicateOf != 98 || ans1.DuplicateOfNode != 501 {
		t.Fatalf("first Duplicate = %+v, err=%v", ans1, err)
	}
	ans2, err := s.triageClient().Duplicate(context.Background(), cand, existing)
	if err != nil || ans2.DuplicateOf != 98 || ans2.DuplicateOfNode != 501 {
		t.Fatalf("second Duplicate = %+v, err=%v", ans2, err)
	}
	if gotSys, gotChat := systemOneCalls.Load(), chatCalls.Load(); gotSys != 1 || gotChat != 2 {
		t.Fatalf("calls = systemone:%d chat:%d, want 1/2 (cached fallback across triageClient() calls)", gotSys, gotChat)
	}
}
