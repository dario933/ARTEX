package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeAcceptsSmallBody(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"x":"ok"}`))
	var v map[string]string
	if err := decode(w, r, &v); err != nil || v["x"] != "ok" {
		t.Fatalf("decode: %v %+v", err, v)
	}
}

func TestDecodeCapsBody(t *testing.T) {
	w := httptest.NewRecorder()
	body := strings.NewReader(`{"x":"` + strings.Repeat("a", decodeMaxBytes) + `"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	var v map[string]string
	err := decode(w, r, &v)
	var tooLarge *http.MaxBytesError
	if !errors.As(err, &tooLarge) {
		t.Fatalf("err=%v, want the body cap", err)
	}
}

func TestRawJSONBodyOverTheCapIs413(t *testing.T) {
	h := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]string
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, v)
	}))
	small := httptest.NewRecorder()
	h.ServeHTTP(small, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"x":"ok"}`)))
	if small.Code != 200 {
		t.Fatalf("small body status=%d", small.Code)
	}
	large := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"x":"`+strings.Repeat("a", decodeMaxBytes)+`"}`))
	h.ServeHTTP(large, req)
	if large.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s, want 413", large.Code, large.Body.String())
	}
}

func TestMultipartBodyIsNotGivenTheJSONCap(t *testing.T) {
	for _, path := range []string{"/api/workspace/upload", "/api/chat/upload", "/api/skills/upload"} {
		t.Run(path, func(t *testing.T) {
			h := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, ok := r.Body.(*limitedBody); ok {
					t.Errorf("multipart upload route %s was given the JSON cap", path)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader("not-read"))
			r.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusNoContent {
				t.Fatalf("status=%d", w.Code)
			}
		})
	}
}

func TestMultipartContentTypeOnJSONEndpointIsCapped(t *testing.T) {
	h := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]string
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, v)
	}))
	large := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(`{"x":"`+strings.Repeat("a", decodeMaxBytes)+`"}`))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
	h.ServeHTTP(large, req)
	if large.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("JSON endpoint with multipart Content-Type status=%d want 413; body=%s", large.Code, large.Body.String())
	}
}
