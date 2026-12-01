package mcphttp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLegacySSEClientDiscoverAndCall(t *testing.T) {
	var mu sync.Mutex
	var stream http.ResponseWriter
	var flusher http.Flusher
	sessions := make(map[string]bool)
	messages := make(chan []byte, 8)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			id := "test-session"
			mu.Lock()
			sessions[id] = true
			stream, flusher = w, w.(http.Flusher)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			fmt.Fprintf(w, "event: endpoint\ndata: %s/message?sessionId=%s\n\n", "http://"+r.Host, id)
			flusher.Flush()
			for {
				select {
				case payload := <-messages:
					fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
					flusher.Flush()
				case <-r.Context().Done():
					return
				}
			}
		case "/message":
			mu.Lock()
			knownSession := sessions["test-session"]
			mu.Unlock()
			if r.URL.Query().Get("sessionId") != "test-session" || !knownSession {
				http.Error(w, "unknown session", http.StatusBadRequest)
				return
			}
			var req rpcRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			if req.ID == 0 {
				return
			}
			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "test", "version": "1"}}
			case "tools/list":
				result = map[string]any{"tools": []any{map[string]any{"name": "echo", "description": "echo input", "inputSchema": map[string]any{"type": "object"}}}}
			case "tools/call":
				result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "ok"}}}
			default:
				result = map[string]any{}
			}
			resultJSON, err := json.Marshal(result)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			payload, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(resultJSON)})
			mu.Lock()
			streamReady := stream != nil
			mu.Unlock()
			if streamReady {
				messages <- payload
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := NewSSE(ctx, "test", srv.URL+"/sse", map[string]string{"Authorization ": "Bearer test"}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tools, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || !strings.Contains(tools[0].Name(), "echo") {
		t.Fatalf("unexpected tools: %#v", tools)
	}
	got, err := c.Call(ctx, "echo", map[string]any{"value": "x"})
	if err != nil || got != "ok" {
		t.Fatalf("Call() = %q, %v", got, err)
	}
}

func TestReadSSEEndpointSameOrigin(t *testing.T) {
	base, err := url.Parse("https://mcp.example.com:8443/sse")
	if err != nil {
		t.Fatal(err)
	}
	read := func(line string) (string, error) {
		stream := "event: endpoint\ndata: " + line + "\n\n"
		return readSSEEndpoint(bufio.NewReader(strings.NewReader(stream)), base)
	}
	for _, line := range []string{
		"/message?sessionId=1",
		"https://mcp.example.com:8443/message",
		"HTTPS://MCP.EXAMPLE.COM:8443/message",
		"//mcp.example.com:8443/message",
	} {
		got, err := read(line)
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		u, err := url.Parse(got)
		if err != nil || !sameOrigin(base, u) {
			t.Errorf("%q: resolved to %q, not the configured origin", line, got)
		}
	}
	for _, line := range []string{
		"https://evil.example/message",
		"http://mcp.example.com:8443/message",
		"https://mcp.example.com:444/message",
		"//evil.example/message",
		"http://user:pass@mcp.example.com:8443/message",
		"ftp://mcp.example.com/message",
	} {
		if got, err := read(line); err == nil {
			t.Errorf("%q: accepted as %q, want a refusal", line, got)
		}
	}
}

func TestReadSSEEndpointDefaultPort(t *testing.T) {
	base, err := url.Parse("https://mcp.example.com/sse")
	if err != nil {
		t.Fatal(err)
	}
	stream := "data: https://mcp.example.com:443/message\n\n"
	if _, err := readSSEEndpoint(bufio.NewReader(strings.NewReader(stream)), base); err != nil {
		t.Fatalf("explicit default port refused: %v", err)
	}
}

func TestParseMCPURL(t *testing.T) {
	for _, raw := range []string{"ftp://x/y", "not-a-url", "http:///nohost", ""} {
		if _, err := parseMCPURL(raw); err == nil {
			t.Errorf("%q accepted, want a refusal", raw)
		}
	}
	for _, raw := range []string{"http://x/y", "https://x:8443/y"} {
		if _, err := parseMCPURL(raw); err != nil {
			t.Errorf("%q refused: %v", raw, err)
		}
	}
}

func TestLegacySSERefusesCrossOriginEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: endpoint\ndata: http://evil.invalid/message\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := NewSSE(ctx, "test", srv.URL+"/sse", nil, false); err == nil {
		t.Fatal("cross-origin SSE endpoint accepted")
	}
}

func TestMCPClientRefusesCrossOriginRedirect(t *testing.T) {
	var hits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer target.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusFound)
	}))
	defer src.Close()

	base, err := url.Parse(src.URL + "/sse")
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{CheckRedirect: redirectPolicy(base)}
	resp, err := hc.Get(src.URL + "/sse")
	if err == nil {
		resp.Body.Close()
		t.Fatal("cross-origin redirect accepted")
	}
	if hits != 0 {
		t.Fatalf("redirect target was reached %d times", hits)
	}
}

func TestMCPClientAllowsSameOriginRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/sse2", http.StatusFound)
	})
	mux.HandleFunc("/sse2", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	base, err := url.Parse(srv.URL + "/sse")
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{CheckRedirect: redirectPolicy(base)}
	resp, err := hc.Get(srv.URL + "/sse")
	if err != nil {
		t.Fatalf("same-origin redirect refused: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestNewSSEHandshakeHonorsContextCancellation(t *testing.T) {
	t.Run("cancelled while waiting for endpoint", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			// Never send the endpoint event; wait until client disconnects.
			<-r.Context().Done()
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := NewSSE(ctx, "test", srv.URL+"/sse", nil, false)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("NewSSE did not honor ctx cancellation: took %v", elapsed)
		}
	})

	t.Run("persistent stream outlives handshake context", func(t *testing.T) {
		messages := make(chan []byte, 4)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/sse":
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: endpoint\ndata: http://%s/message\n\n", r.Host)
				w.(http.Flusher).Flush()
				for {
					select {
					case payload := <-messages:
						fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
						w.(http.Flusher).Flush()
					case <-r.Context().Done():
						return
					}
				}
			case "/message":
				var req rpcRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				w.WriteHeader(http.StatusAccepted)
				if req.ID == 0 {
					return
				}
				var res any = map[string]any{"content": []any{map[string]any{"type": "text", "text": "alive"}}}
				if req.Method == "initialize" {
					res = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}}
				}
				raw, _ := json.Marshal(res)
				payload, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: raw})
				messages <- payload
			}
		}))
		defer srv.Close()

		connectCtx, cancelConnect := context.WithTimeout(context.Background(), 5*time.Second)
		c, err := NewSSE(connectCtx, "test", srv.URL+"/sse", nil, false)
		if err != nil {
			cancelConnect()
			t.Fatalf("NewSSE: %v", err)
		}
		defer c.Close()
		// Cancel the connect ctx; the persistent SSE stream must remain usable.
		cancelConnect()

		callCtx, cancelCall := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCall()
		got, err := c.Call(callCtx, "ping", nil)
		if err != nil || got != "alive" {
			t.Fatalf("Call after connectCtx cancel = %q, %v; want alive, nil", got, err)
		}
	})
}

func TestReadSSEBoundsLineLength(t *testing.T) {
	base, err := url.Parse("https://mcp.example.com/sse")
	if err != nil {
		t.Fatal(err)
	}
	oversized := "data: " + strings.Repeat("a", mcpMaxRPCBytes+64) + "\n"
	if _, err := readSSEEndpoint(bufio.NewReader(strings.NewReader(oversized)), base); err == nil {
		t.Fatal("readSSEEndpoint accepted oversized line")
	}

	c := &Client{
		streamDone: make(chan struct{}),
		pending:    make(map[int]chan *rpcResponse),
	}
	c.readLegacySSE(bufio.NewReader(strings.NewReader(oversized)))
	select {
	case <-c.streamDone:
	default:
		t.Fatal("readLegacySSE did not close streamDone")
	}
	if err := c.terminalStreamErr(); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("terminalStreamErr = %v, want line limit error", err)
	}
}

func TestLegacyRoundTripDoesNotHangAfterCloseOrDisconnect(t *testing.T) {
	t.Run("after Close", func(t *testing.T) {
		messages := make(chan []byte, 4)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/sse":
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: endpoint\ndata: http://%s/message\n\n", r.Host)
				w.(http.Flusher).Flush()
				for {
					select {
					case payload := <-messages:
						fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
						w.(http.Flusher).Flush()
					case <-r.Context().Done():
						return
					}
				}
			case "/message":
				var req rpcRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				w.WriteHeader(http.StatusAccepted)
				if req.Method == "initialize" {
					raw, _ := json.Marshal(map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}})
					payload, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: raw})
					messages <- payload
				}
				// Intentionally never answer other methods.
			}
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, err := NewSSE(ctx, "test", srv.URL+"/sse", nil, false)
		if err != nil {
			t.Fatal(err)
		}

		// Close while a call is in flight, then issue another call after Close.
		inFlightDone := make(chan error, 1)
		go func() {
			_, callErr := c.Call(ctx, "hang", nil)
			inFlightDone <- callErr
		}()
		time.Sleep(50 * time.Millisecond)
		_ = c.Close()

		select {
		case err := <-inFlightDone:
			if err == nil {
				t.Fatal("in-flight call should fail after Close()")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("in-flight legacyRoundTrip hung after Close()")
		}

		// A subsequent call after Close must also fail immediately without hanging.
		subDone := make(chan error, 1)
		go func() {
			_, callErr := c.Call(ctx, "after_close", nil)
			subDone <- callErr
		}()
		select {
		case err := <-subDone:
			if err == nil {
				t.Fatal("subsequent call after Close() should fail")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("subsequent legacyRoundTrip hung after Close()")
		}
	})

	t.Run("multiple calls after server disconnect", func(t *testing.T) {
		dropStream := make(chan struct{})
		messages := make(chan []byte, 4)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/sse":
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: endpoint\ndata: http://%s/message\n\n", r.Host)
				w.(http.Flusher).Flush()
				for {
					select {
					case payload := <-messages:
						fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
						w.(http.Flusher).Flush()
					case <-dropStream:
						return
					case <-r.Context().Done():
						return
					}
				}
			case "/message":
				var req rpcRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				w.WriteHeader(http.StatusAccepted)
				if req.Method == "initialize" {
					raw, _ := json.Marshal(map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}})
					payload, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: raw})
					messages <- payload
				}
			}
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, err := NewSSE(ctx, "test", srv.URL+"/sse", nil, false)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()

		close(dropStream)
		<-c.streamDone

		for i := range 2 {
			done := make(chan error, 1)
			go func() {
				_, callErr := c.Call(ctx, "after_drop", nil)
				done <- callErr
			}()
			select {
			case err := <-done:
				if err == nil || !errors.Is(err, io.EOF) {
					t.Fatalf("call #%d err = %v, want wrapped io.EOF", i+1, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("call #%d hung after stream disconnect", i+1)
			}
		}
	})
}

func TestSSEContentTypeCaseInsensitiveAndMultilineData(t *testing.T) {
	if !isEventStream("Text/Event-Stream; charset=utf-8") || !isEventStream("TEXT/EVENT-STREAM") {
		t.Fatal("isEventStream must match text/event-stream case-insensitively")
	}
	if isEventStream("application/json") {
		t.Fatal("application/json misclassified as event stream")
	}
	multiline := "data: {\"jsonrpc\":\"2.0\",\n" +
		"data: \"id\":7,\n" +
		"data: \"result\":{\"ok\":true}}\n\n"
	resp, err := parseSSE(strings.NewReader(multiline), 7)
	if err != nil || resp == nil || resp.ID != 7 {
		t.Fatalf("parseSSE multiline = %+v, %v", resp, err)
	}
}
