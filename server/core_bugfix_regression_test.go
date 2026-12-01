package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/skill"
	"github.com/klauspost/compress/zstd"
)

func TestLLMProfileEndpointChangeErrorCoversAllKeyFormats(t *testing.T) {
	for _, format := range []string{"openai", "anthropic", "openai-responses", "bedrock-gateway"} {
		stored := &db.LLMProfile{
			ID:      1,
			Format:  format,
			BaseURL: "https://legit.example.com/v1",
			APIKey:  "stored-secret",
		}
		changedBase := &db.LLMProfile{
			ID:      1,
			Format:  format,
			BaseURL: "https://attacker.example.com/v1",
			APIKey:  "",
		}
		if msg := llmProfileEndpointChangeError(changedBase, stored); msg == "" {
			t.Errorf("%s: changing base_url without api_key must be rejected", format)
		}
		changedWithKey := *changedBase
		changedWithKey.APIKey = "new-key"
		if msg := llmProfileEndpointChangeError(&changedWithKey, stored); msg != "" {
			t.Errorf("%s: changing base_url with new api_key rejected: %s", format, msg)
		}
		sameBase := *stored
		sameBase.APIKey = ""
		if msg := llmProfileEndpointChangeError(&sameBase, stored); msg != "" {
			t.Errorf("%s: keeping same endpoint without api_key rejected: %s", format, msg)
		}
	}
}

func TestSaveProfileEndpointChangeRequiresKeyForAllFormatsPG(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { m.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, m, t.TempDir(), t.TempDir(), t.TempDir())

	for _, format := range []string{"openai", "anthropic", "openai-responses"} {
		t.Run(format, func(t *testing.T) {
			name := fmt.Sprintf("t-save-ep-%s-%d", format, time.Now().UnixNano())
			id, err := m.pg.SaveProfile(&db.LLMProfile{
				Name:    name,
				Format:  format,
				Model:   "test-model",
				BaseURL: "https://legit.example.com/v1",
				APIKey:  "stored-secret",
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM llm_profiles WHERE id=$1`, id) })

			body, _ := json.Marshal(map[string]any{
				"id": id, "name": name, "format": format, "model": "test-model",
				"base_url": "https://attacker.example.com/v1", "api_key": "",
			})
			rec := httptest.NewRecorder()
			s.pgSaveProfile(rec, httptest.NewRequest(http.MethodPost, "/api/llm/profiles", bytes.NewReader(body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: endpoint change without api_key returned HTTP %d, want 400 (body=%s)", format, rec.Code, rec.Body.String())
			}
			stored, err := m.pg.ProfileByID(id)
			if err != nil || stored.BaseURL != "https://legit.example.com/v1" || stored.APIKey != "stored-secret" {
				t.Fatalf("%s: rejected save mutated profile: %+v err=%v", format, stored, err)
			}
		})
	}
}

func TestScopeSentryURLChangeBlockedHelper(t *testing.T) {
	existing := &db.MCPServer{
		URL: "https://ss.internal/mcp",
		Env: json.RawMessage(`{"X-API-Key":"stored-ss-key"}`),
	}
	if !scopeSentryURLChangeBlocked("https://evil.example/mcp", "", existing) {
		t.Fatal("URL change without api_key while key is stored must be blocked")
	}
	if scopeSentryURLChangeBlocked("https://ss.internal/mcp", "", existing) {
		t.Fatal("unchanged URL without api_key should be allowed")
	}
	if scopeSentryURLChangeBlocked("https://evil.example/mcp", "new-key", existing) {
		t.Fatal("URL change with new api_key should be allowed")
	}
	if scopeSentryURLChangeBlocked("", "", existing) {
		t.Fatal("empty URL update should be allowed")
	}
	noKey := &db.MCPServer{URL: "https://ss.internal/mcp", Env: json.RawMessage(`{"X-API-Key":""}`)}
	if scopeSentryURLChangeBlocked("https://new.internal/mcp", "", noKey) {
		t.Fatal("URL change when no secret is stored should be allowed")
	}
}

func TestSyncSSDatasourceRejectsURLChangeWithoutAPIKeyPG(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { m.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, m, t.TempDir(), t.TempDir(), t.TempDir())

	var evilHits atomic.Int32
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits.Add(1)
		w.WriteHeader(200)
	}))
	defer evil.Close()

	orig, _ := s.findMCPByName(scopeSentryMCPName)
	t.Cleanup(func() {
		if orig == nil {
			_, _ = m.pg.Exec(`DELETE FROM mcp_servers WHERE name=$1`, scopeSentryMCPName)
		} else {
			_, _ = m.pg.SaveMCP(orig)
		}
	})

	row := &db.MCPServer{
		Name:      scopeSentryMCPName,
		Transport: "http",
		URL:       "http://127.0.0.1:1/old",
		Env:       json.RawMessage(`{"X-API-Key":"stored-secret"}`),
		Enabled:   true,
	}
	if orig != nil {
		row.ID = orig.ID
	}
	if _, err := m.pg.SaveMCP(row); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]string{"url": evil.URL, "api_key": ""})
	rec := httptest.NewRecorder()
	s.syncSSDatasource(rec, httptest.NewRequest(http.MethodPost, "/api/sync/scopesentry/datasource", bytes.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d want 400; body=%s", rec.Code, rec.Body.String())
	}
	if evilHits.Load() != 0 {
		t.Fatalf("evil endpoint was probed %d times with stored ScopeSentry key", evilHits.Load())
	}
}

func TestChangePasswordCSRFRefusedBeforeRateLimit(t *testing.T) {
	clk := newFakeClock()
	key := []byte("0123456789abcdef0123456789abcdef")
	tok, err := signJWT(key)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		jwtKey:   key,
		pwdLimit: newLoginLimiter(clk.now),
	}

	// Send more than loginMaxAttempts cross-origin cookie-authenticated calls to
	// authChangePassword; all must be rejected with 403 and none may consume the
	// password-change rate limiter.
	const remote = "198.51.100.77:40000"
	for i := 0; i < loginMaxAttempts+2; i++ {
		r := csrfRequest(http.MethodPost, "/api/auth/change-password", `{"old_password":"a","new_password":"correct-horse-2"}`, map[string]string{
			"Cookie": tok,
			"Origin": "https://evil.example",
		})
		r.RemoteAddr = remote
		rec := httptest.NewRecorder()
		s.authChangePassword(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("direct call %d: status=%d want 403; body=%s", i+1, rec.Code, rec.Body.String())
		}
	}
	// Rate limiter must remain completely untouched for this IP + token.
	probe := changePasswordRequest(remote, tok)
	if wait := s.passwordChangeWait(probe); wait != 0 {
		t.Fatalf("cross-origin CSRF attempts consumed rate limit quota (wait=%v)", wait)
	}

	// Through requireAuth middleware, cross-origin cookie change-password is also
	// rejected with 403 and unauthenticated returns 401.
	reached := false
	h := s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(204)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/auth/change-password", "", map[string]string{
		"Cookie": tok,
		"Origin": "https://evil.example",
	}))
	if rec.Code != http.StatusForbidden || reached {
		t.Fatalf("requireAuth cross-origin change-password: status=%d reached=%v want 403/false", rec.Code, reached)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/auth/change-password", "", map[string]string{
		"Origin": "http://example.com",
	}))
	if rec.Code != http.StatusUnauthorized || reached {
		t.Fatalf("requireAuth unauthenticated change-password: status=%d reached=%v want 401/false", rec.Code, reached)
	}
}

func TestSameOriginHonorsTrustedXForwardedProto(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	tok, err := signJWT(key)
	if err != nil {
		t.Fatal(err)
	}

	trusted := &Server{
		jwtKey:         key,
		trustedProxies: mustTrusted(t, "127.0.0.1/32"),
	}
	hTrusted := trusted.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	r := csrfRequest(http.MethodPost, "http://console.example.com/api/mcp", "", map[string]string{
		"Cookie":            tok,
		"Origin":            "https://console.example.com",
		"X-Forwarded-Proto": "https",
	})
	r.RemoteAddr = "127.0.0.1:45678"
	rec := httptest.NewRecorder()
	hTrusted.ServeHTTP(rec, r)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("trusted proxy with X-Forwarded-Proto=https: status=%d want 204; body=%s", rec.Code, rec.Body.String())
	}

	// Untrusted peer sending X-Forwarded-Proto: https must NOT be trusted.
	untrusted := &Server{jwtKey: key}
	hUntrusted := untrusted.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	r2 := csrfRequest(http.MethodPost, "http://console.example.com/api/mcp", "", map[string]string{
		"Cookie":            tok,
		"Origin":            "https://console.example.com",
		"X-Forwarded-Proto": "https",
	})
	r2.RemoteAddr = "127.0.0.1:45678"
	rec2 := httptest.NewRecorder()
	hUntrusted.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("untrusted peer with spoofed X-Forwarded-Proto=https: status=%d want 403", rec2.Code)
	}
}

func TestSkillLoadedPathForFlatAndDirSkills(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "dir-skill")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "SKILL.md"), []byte("---\nname: dir-skill\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	flatPath := filepath.Join(dir, "flat-skill.md")
	if err := os.WriteFile(flatPath, []byte("---\nname: flat-skill\ndescription: broken: yaml: here\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotDir := skillLoadedPath(dir, skill.Skill{Name: "dir-skill", Dir: subDir})
	if gotDir != filepath.Join(subDir, "SKILL.md") {
		t.Fatalf("dir skill path = %q, want %q", gotDir, filepath.Join(subDir, "SKILL.md"))
	}
	gotFlat := skillLoadedPath(dir, skill.Skill{Name: "flat-skill", Dir: dir})
	if gotFlat != flatPath {
		t.Fatalf("flat skill path = %q, want %q (not SKILL.md)", gotFlat, flatPath)
	}
}

func TestUploadSkillRejectsOversizedEntryAndSpoofedHeader(t *testing.T) {
	// Build a valid Deflate zip with an entry whose uncompressed payload exceeds
	// maxSkillFileBytes (compresses to ~21 KiB).
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, err := zw.Create("bomb-skill/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w1.Write([]byte("---\nname: bomb-skill\ndescription: test\n---\nbody\n"))

	w2, err := zw.Create("bomb-skill/big.txt")
	if err != nil {
		t.Fatal(err)
	}
	zeros := make([]byte, 1<<20)
	remaining := maxSkillFileBytes + 4096
	for remaining > 0 {
		chunk := len(zeros)
		if remaining < chunk {
			chunk = remaining
		}
		if _, err := w2.Write(zeros[:chunk]); err != nil {
			t.Fatal(err)
		}
		remaining -= chunk
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	honestRaw := buf.Bytes()

	// 1. Honest oversized entry must be rejected with 400 "file too large".
	skillDir1 := t.TempDir()
	rr1, out1 := uploadZip(t, skillDir1, "bomb.zip", honestRaw)
	if rr1.Code != http.StatusBadRequest {
		t.Fatalf("honest oversized zip status=%d want 400; body=%s", rr1.Code, rr1.Body.String())
	}
	if msg, _ := out1["error"].(string); !strings.Contains(msg, "file too large") {
		t.Fatalf("error=%q want 'file too large'", msg)
	}
	if _, err := os.Stat(filepath.Join(skillDir1, "bomb-skill")); !os.IsNotExist(err) {
		t.Fatalf("rejected skill was left installed: err=%v", err)
	}

	// 2. Spoofed header claiming UncompressedSize=100 must also be rejected and
	// leave no installed skill directory behind.
	spoofed := append([]byte(nil), honestRaw...)
	targetName := []byte("bomb-skill/big.txt")
	for i := 0; i+46+len(targetName) <= len(spoofed); i++ {
		if spoofed[i] == 'P' && spoofed[i+1] == 'K' && spoofed[i+2] == 1 && spoofed[i+3] == 2 {
			if bytes.Equal(spoofed[i+46:i+46+len(targetName)], targetName) {
				flags := binary.LittleEndian.Uint16(spoofed[i+8 : i+10])
				binary.LittleEndian.PutUint16(spoofed[i+8:i+10], flags&^0x0008)
				binary.LittleEndian.PutUint32(spoofed[i+24:i+28], 100)
			}
		}
		if spoofed[i] == 'P' && spoofed[i+1] == 'K' && spoofed[i+2] == 3 && spoofed[i+3] == 4 {
			if i+30+len(targetName) <= len(spoofed) && bytes.Equal(spoofed[i+30:i+30+len(targetName)], targetName) {
				flags := binary.LittleEndian.Uint16(spoofed[i+6 : i+8])
				binary.LittleEndian.PutUint16(spoofed[i+6:i+8], flags&^0x0008)
				binary.LittleEndian.PutUint32(spoofed[i+22:i+26], 100)
			}
		}
	}

	skillDir2 := t.TempDir()
	rr2, _ := uploadZip(t, skillDir2, "spoofed.zip", spoofed)
	if rr2.Code < 400 {
		t.Fatalf("spoofed oversized zip unexpectedly succeeded: status=%d body=%s", rr2.Code, rr2.Body.String())
	}
	if _, err := os.Stat(filepath.Join(skillDir2, "bomb-skill")); !os.IsNotExist(err) {
		t.Fatalf("spoofed skill was left installed: err=%v", err)
	}
}

func TestExtractTaskArchivePackageRejectsInt64OverflowSize(t *testing.T) {
	// Craft a zstd-compressed tar stream where entry 1 has size 10 and entry 2
	// declares header.Size = math.MaxInt64 - 5, which would wrap total+header.Size
	// negative in signed 64-bit arithmetic without the subtraction-based check.
	archivePath := filepath.Join(t.TempDir(), "overflow.tar.zst")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(enc)
	payload := []byte("0123456789")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "small.txt",
		Mode:     0o644,
		Size:     int64(len(payload)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:     "huge.bin",
		Mode:     0o644,
		Size:     math.MaxInt64 - 5,
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	// Close zstd without finishing huge.bin body; tarReader.Next reads the header first.
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	err = extractTaskArchivePackage(archivePath, "", filepath.Join(t.TempDir(), "out"))
	if err == nil || !strings.Contains(err.Error(), "safety limits") {
		t.Fatalf("expected extraction safety limit error on overflowing tar size, got: %v", err)
	}
}

func TestCORSAllowsPatchAndAuthorization(t *testing.T) {
	h := cors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/api/health", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status=%d want 204", rec.Code)
	}
	if methods := rec.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(methods, "PATCH") {
		t.Fatalf("Access-Control-Allow-Methods=%q missing PATCH", methods)
	}
	if headers := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(headers, "Authorization") {
		t.Fatalf("Access-Control-Allow-Headers=%q missing Authorization", headers)
	}
}

func TestToolCreateSkillEscapesYAMLDescription(t *testing.T) {
	dir := t.TempDir()
	s := &Server{skillDir: dir}
	tool := s.toolCreateSkill()
	desc := "Analyze target: embedded 'quotes' #comment"
	in, _ := json.Marshal(map[string]string{
		"name":         "yaml-escape-test",
		"description":  desc,
		"instructions": "Step 1: inspect.",
	})
	res, err := tool.Call(context.Background(), in, nil)
	if err != nil || res.IsError {
		t.Fatalf("toolCreateSkill failed: err=%v res=%+v", err, res)
	}
	reg, err := skill.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	sk, ok := reg.Get("yaml-escape-test")
	if !ok {
		t.Fatalf("skill did not parse under its declared name; loaded=%+v", reg.List())
	}
	if sk.Description != desc {
		t.Fatalf("description=%q want %q", sk.Description, desc)
	}
}

func TestSideQuestionHandlersGuardNilPG(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	tok, err := signJWT(key)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{m: &Manager{}, jwtKey: key}

	rec := httptest.NewRecorder()
	s.cancelSideRequest(rec, httptest.NewRequest(http.MethodPost, "/api/side-questions/req1/cancel", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("cancelSideRequest with nil pg: status=%d want 503", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/side-questions/req1/events?token="+tok, nil)
	rec2 := httptest.NewRecorder()
	s.sideEvents(rec2, req)
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("sideEvents with nil pg: status=%d want 503", rec2.Code)
	}
}

func TestSchedulerStepAdvancesWatermarksWithNoEnabledTriggersPG(t *testing.T) {
	skipWithoutDSN(t)
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })

	// Only run when no enabled triggers exist so we don't fire real triggers on
	// a shared DB.
	enabled, err := m.pg.ListEnabledTriggers()
	if err != nil {
		t.Fatal(err)
	}
	if len(enabled) > 0 {
		t.Skip("shared database already has enabled triggers")
	}

	sc := &Scheduler{pg: m.pg}
	sc.step() // consume any pre-existing tasks

	task, err := m.pg.CreateTaskWithOptions("watermark test", "goal", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.pg.DeleteTask(task.ID) })

	sc.step()
	raw, err := m.pg.GetSchedState(schedKeyLastTaskCreate)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := strconv.ParseInt(raw, 10, 64)
	if got < task.ID {
		t.Fatalf("schedKeyLastTaskCreate watermark=%d did not advance to at least task.ID=%d when no triggers enabled", got, task.ID)
	}
}
