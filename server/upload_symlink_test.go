package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRefuseUploadSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "secret")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "upload")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := refuseUploadSymlink(link); err == nil {
		t.Fatal("symlink destination was accepted")
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "keep" {
		t.Fatalf("target changed to %q", body)
	}
	missing := filepath.Join(dir, "fresh")
	if err := refuseUploadSymlink(missing); err != nil {
		t.Fatal(err)
	}
}

func TestOpenUploadFileNoFollowRejectsSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("O_NOFOLLOW is Unix-only")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "secret")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if f, err := openUploadFileNoFollow(link); err == nil {
		_ = f.Close()
		t.Fatal("openUploadFileNoFollow accepted a symlink")
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "keep" {
		t.Fatalf("target changed to %q", body)
	}
}

func TestUniqueUploadPathSkipsDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	dangling := filepath.Join(dir, "note.txt")
	if err := os.Symlink(filepath.Join(dir, "nonexistent"), dangling); err != nil {
		t.Skipf("symlink: %v", err)
	}
	got, err := uniqueUploadPath(dir, "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "note-1.txt" {
		t.Fatalf("got %s, want note-1.txt", got)
	}
}

func multipartUploadRequest(t *testing.T, url, field, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, url, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestChatUploadRejectsSymlinkUploadsDir(t *testing.T) {
	workDir := t.TempDir()
	outside := t.TempDir()
	draftDir := filepath.Join(workDir, "drafts", "s1")
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(draftDir, "uploads")); err != nil {
		t.Skipf("symlink: %v", err)
	}

	s := &Server{m: &Manager{dir: workDir}}
	rec := httptest.NewRecorder()
	s.chatUpload(rec, multipartUploadRequest(t, "/api/chat/upload?scope=staging&id=s1", "file", "pwn.txt", []byte("secret")))
	if rec.Code == http.StatusOK {
		t.Fatalf("chatUpload followed symlinked uploads dir: status=%d body=%s", rec.Code, rec.Body.String())
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("chatUpload wrote into symlink target outside workDir: %v", entries)
	}
}

func TestChatUploadRejectsSymlinkBaseDir(t *testing.T) {
	workDir := t.TempDir()
	outside := t.TempDir()
	sessionsDir := filepath.Join(workDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(sessionsDir, "sess1")); err != nil {
		t.Skipf("symlink: %v", err)
	}

	s := &Server{m: &Manager{dir: workDir}}
	rec := httptest.NewRecorder()
	s.chatUpload(rec, multipartUploadRequest(t, "/api/chat/upload?scope=session&id=sess1", "file", "pwn.txt", []byte("secret")))
	if rec.Code == http.StatusOK {
		t.Fatalf("chatUpload followed symlinked session base dir: status=%d body=%s", rec.Code, rec.Body.String())
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("chatUpload wrote into symlinked base target: %v", entries)
	}
}

func TestChatUploadActiveUsesResolvedTaskIDForDeleteBarrier(t *testing.T) {
	workDir := t.TempDir()
	m := &Manager{
		dir:    workDir,
		active: "42",
		tasks:  map[string]*Task{"42": {ID: "42"}},
	}
	eng := &Engine{}
	eng.deleting.Store("42", true)
	s := &Server{m: m, engine: eng}

	rec := httptest.NewRecorder()
	s.chatUpload(rec, multipartUploadRequest(t, "/api/chat/upload?scope=task&id=active", "file", "note.txt", []byte("hi")))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d want 409 Conflict when active task 42 is deleting; body=%s", rec.Code, rec.Body.String())
	}
}

func TestWorkspaceUploadRemovesMultipartTempFiles(t *testing.T) {
	workDir := t.TempDir()
	spillDir := t.TempDir()
	t.Setenv("TMPDIR", spillDir)

	// Upload slightly over the 32 MiB in-memory ParseMultipartForm threshold so
	// Go spills the part to a temporary file under TMPDIR.
	const uploadSize = (32 << 20) + (64 << 10)
	body, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	done := make(chan error, 1)
	go func() {
		fw, err := mw.CreateFormFile("file", "big.bin")
		if err == nil {
			_, err = io.CopyN(fw, uploadLimitZeroReader{}, uploadSize)
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
		done <- err
	}()

	s := &Server{m: &Manager{dir: workDir}}
	req := httptest.NewRequest(http.MethodPost, "/api/workspace/upload?path=", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	s.wsUpload(rec, req)
	_ = body.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("wsUpload status=%d body=%s", rec.Code, rec.Body.String())
	}
	spillEntries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(spillEntries) != 0 {
		t.Fatalf("wsUpload leaked multipart temp files: %v", spillEntries)
	}
}
