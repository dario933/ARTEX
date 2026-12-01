package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
)

const (
	// maxChatUpload caps the combined file data in one attachment upload.
	maxChatUpload = 512 << 20 // 512 MiB
	// Allow multipart headers and boundaries in addition to the file data.
	chatUploadMultipartOverhead = 1 << 20 // 1 MiB
	chatUploadLimitMessage      = "files exceed the 512 MiB upload limit"
	// maxUploadNameTries bounds the name-1, name-2, … search. A Stat error that
	// is not "not exist" (a component the filesystem rejects) must stop the
	// search instead of spinning.
	maxUploadNameTries = 10000
)

// safeChatID guards the {id} path segment against traversal — task ids are numeric,
// session ids are alnum/_/- ; anything with "/" or ".." is rejected.
var safeChatID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// chatAttachment is one uploaded file as the frontend + agent see it. Path is relative
// to the chat's working dir (e.g. "uploads/report.txt"), which is the agent's CWD, so
// it can Read/Bash the file directly; Name/Size drive the UI card.
type chatAttachment struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Abs is the absolute on-disk path (m.dir is already absolute). For pre-task staging
	// (scope=staging) the frontend uses it to write the prompt into the description; task/session use composeAgentMessage, which builds the path in the backend.
	Abs string `json:"abs,omitempty"`
}

// chatUpload implements method-1 file support: it saves one or more files into a chat's
// working dir under uploads/, so the agent opens them with its existing Read/Bash tools
// and the sent message carries their paths. No LLM-layer change, no multimodal.
//
// POST /api/chat/upload?scope=task|session|staging&id=<id>, multipart field "file"
// (repeatable). Returns {attachments:[{name,path,size,abs}]}. Target dir mirrors the
// agent CWD layout (the run directory is created like the agent creates it):
//
//	scope=task    → <workDir>/tasks/<id>/main/uploads/   (the main agent's run directory)
//	scope=session → <workDir>/sessions/<id>/uploads/
//	scope=staging → <workDir>/drafts/<id>/uploads/   (pre-task staging: the task has no ID yet;
//	                files land here first and the frontend writes their abs paths into the task description)
func (s *Server) chatUpload(w http.ResponseWriter, r *http.Request) {
	var sub string
	taskScoped := false
	switch r.URL.Query().Get("scope") {
	case "task":
		sub = "tasks"
		taskScoped = true
	case "session":
		sub = "sessions"
	case "staging":
		sub = "drafts"
	default:
		writeErr(w, 400, "scope must be task / session / staging")
		return
	}
	id := r.URL.Query().Get("id")
	if !safeChatID.MatchString(id) {
		writeErr(w, 400, "invalid id")
		return
	}
	var baseSegs []string
	if taskScoped {
		t := s.m.ResolveTask(id)
		if t == nil {
			writeErr(w, 404, "task not found")
			return
		}
		if !s.engine.beginTaskOperation(t.ID) {
			writeErr(w, http.StatusConflict, "Task is being deleted; cannot upload attachments")
			return
		}
		defer s.engine.decInflight(t.ID)
		taskID, _ := strconv.ParseInt(t.ID, 10, 64)
		baseSegs = []string{"tasks", strconv.FormatInt(taskID, 10), "main"}
		if err := checkNoSymlinkPrefix(s.m.dir, baseSegs...); err != nil {
			writeErr(w, 500, "failed to create directory: "+err.Error())
			return
		}
		agent.EnsureRunDir(s.m.dir, taskID, 0)
	} else if sub == "sessions" {
		baseSegs = []string{"sessions", id}
		if err := checkNoSymlinkPrefix(s.m.dir, baseSegs...); err != nil {
			writeErr(w, 500, "failed to create directory: "+err.Error())
			return
		}
		agent.EnsureSessionDir(s.m.dir, id)
	} else {
		baseSegs = []string{sub, id}
	}
	uploadsRoot, dir, err := openConfinedChatUploadsDir(s.m.dir, append(baseSegs, "uploads")...)
	if err != nil {
		writeErr(w, 500, "failed to create directory: "+err.Error())
		return
	}
	defer uploadsRoot.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxChatUpload+chatUploadMultipartOverhead)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			writeErr(w, http.StatusRequestEntityTooLarge, chatUploadLimitMessage)
			return
		}
		writeErr(w, 400, "failed to parse the upload: "+err.Error())
		return
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		writeErr(w, 400, "missing upload file (form field file)")
		return
	}
	var totalSize int64
	for _, hdr := range files {
		totalSize += hdr.Size
	}
	if totalSize > maxChatUpload {
		writeErr(w, http.StatusRequestEntityTooLarge, chatUploadLimitMessage)
		return
	}
	out := make([]chatAttachment, 0, len(files))
	for _, hdr := range files {
		name := filepath.Base(hdr.Filename) // strip any path component
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			continue
		}
		savedName, err := saveUploadInRoot(uploadsRoot, name, hdr)
		if err != nil {
			writeErr(w, 500, "Save failed: "+err.Error())
			return
		}
		dest := filepath.Join(dir, savedName)
		out = append(out, chatAttachment{Name: savedName, Path: "uploads/" + savedName, Size: hdr.Size, Abs: dest})
	}
	writeJSON(w, 200, map[string]any{"attachments": out})
}

// checkNoSymlinkPrefix walks existing path components below rootDir using
// os.OpenRoot and refuses any component that is a symlink or non-directory.
// Missing components stop the check cleanly so the caller can create them.
func checkNoSymlinkPrefix(rootDir string, segs ...string) error {
	cur, err := os.OpenRoot(rootDir)
	if err != nil {
		return err
	}
	defer func() {
		if cur != nil {
			_ = cur.Close()
		}
	}()
	for _, seg := range segs {
		lfi, err := cur.Lstat(seg)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if lfi.Mode()&os.ModeSymlink != 0 || !lfi.IsDir() {
			return fmt.Errorf("upload path component %q is not a directory", seg)
		}
		next, err := cur.OpenRoot(seg)
		if err != nil {
			return err
		}
		sfi, err := next.Stat(".")
		if err != nil || !os.SameFile(lfi, sfi) {
			_ = next.Close()
			return fmt.Errorf("upload path component %q changed while opening", seg)
		}
		_ = cur.Close()
		cur = next
	}
	return nil
}

// openConfinedChatUploadsDir creates and opens each directory component under
// rootDir step-by-step via os.OpenRoot, verifying via Lstat + SameFile that no
// component is a symlink. Callers write files through the returned *os.Root so
// writes stay pinned to the opened uploads directory descriptor.
func openConfinedChatUploadsDir(rootDir string, segs ...string) (*os.Root, string, error) {
	cur, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, "", err
	}
	parts := make([]string, 0, len(segs)+1)
	parts = append(parts, rootDir)
	for _, seg := range segs {
		if err := cur.Mkdir(seg, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			_ = cur.Close()
			return nil, "", err
		}
		lfi, err := cur.Lstat(seg)
		if err != nil {
			_ = cur.Close()
			return nil, "", err
		}
		if lfi.Mode()&os.ModeSymlink != 0 || !lfi.IsDir() {
			_ = cur.Close()
			return nil, "", fmt.Errorf("upload path component %q is not a directory", seg)
		}
		next, err := cur.OpenRoot(seg)
		if err != nil {
			_ = cur.Close()
			return nil, "", err
		}
		sfi, err := next.Stat(".")
		if err != nil || !os.SameFile(lfi, sfi) {
			_ = next.Close()
			_ = cur.Close()
			return nil, "", fmt.Errorf("upload path component %q changed while opening", seg)
		}
		_ = cur.Close()
		cur = next
		parts = append(parts, seg)
	}
	return cur, filepath.Join(parts...), nil
}

// saveUploadInRoot atomically creates a uniquely named file directly inside
// root using O_CREATE|O_EXCL so existing files and symlinks (including dangling
// ones) are never clobbered or followed.
func saveUploadInRoot(root *os.Root, name string, hdr *multipart.FileHeader) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	var (
		chosen string
		dst    *os.File
	)
	for i := 0; i <= maxUploadNameTries; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		f, err := root.OpenFile(cand, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			chosen = cand
			dst = f
			break
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return "", err
	}
	if dst == nil {
		return "", fmt.Errorf("no free name for upload %q", name)
	}
	src, err := hdr.Open()
	if err != nil {
		_ = dst.Close()
		_ = root.Remove(chosen)
		return "", err
	}
	_, copyErr := io.Copy(dst, src)
	closeSrcErr := src.Close()
	closeDstErr := dst.Close()
	if err := errors.Join(copyErr, closeSrcErr, closeDstErr); err != nil {
		_ = root.Remove(chosen)
		return "", err
	}
	return chosen, nil
}

// uniqueUploadPath returns dir/name, or dir/name-1, dir/name-2… when it already exists,
// so re-uploading the same filename never clobbers a prior attachment.
func uniqueUploadPath(dir, name string) (string, error) {
	if dest, ok, err := uploadPathFree(filepath.Join(dir, name)); err != nil || ok {
		return dest, err
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i <= maxUploadNameTries; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s-%d%s", stem, i, ext))
		dest, ok, err := uploadPathFree(cand)
		if err != nil || ok {
			return dest, err
		}
	}
	return "", fmt.Errorf("no free name for upload %q", name)
}

// uploadPathFree reports whether path can be created. ok is false when a file
// or a symlink (including a dangling one) is already there. Any other Lstat
// error is returned so the caller stops.
func uploadPathFree(path string) (dest string, ok bool, err error) {
	_, err = os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, true, nil
	}
	if err != nil {
		return "", false, err
	}
	return "", false, nil
}

// composeAgentMessage appends an attachment manifest to the user's message so the agent
// knows which files were uploaded and where to Read them. baseDir is the agent's working
// dir (its CWD); we emit ABSOLUTE paths (baseDir + relative) so the agent can Read/Bash
// them unambiguously regardless of how it interprets relative paths.
func composeAgentMessage(msg string, atts []chatAttachment, baseDir string) string {
	if len(atts) == 0 {
		return msg
	}
	var b strings.Builder
	b.WriteString(msg)
	b.WriteString("\n\n[User-uploaded attachments] (absolute paths; use Read/Bash to view them):")
	for _, a := range atts {
		fmt.Fprintf(&b, "\n- %s (%s)", filepath.Join(baseDir, a.Path), humanBytes(a.Size))
	}
	return b.String()
}

// userActivityWithAttachments builds the persisted 'user' activity. With attachments,
// Detail holds JSON {text, attachments} so the transcript renders text + attachment
// cards; Summary stays the plain text (the list payload omits Detail, lazy-loaded).
func userActivityWithAttachments(worker, text string, atts []chatAttachment) db.Activity {
	a := db.Activity{Worker: worker, Kind: "user", Summary: text}
	if len(atts) > 0 {
		blob, _ := json.Marshal(map[string]any{"text": text, "attachments": atts})
		a.Detail = string(blob)
	}
	return a
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
