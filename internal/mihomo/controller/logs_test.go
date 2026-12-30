package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"
)

func TestLogStreamAuthenticatesRedactsAndCancels(t *testing.T) {
	finished := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		if r.Method != "GET" || r.URL.Path != "/logs" || r.URL.Query().Get("level") != "info" || r.Header.Get("Authorization") != "Bearer private-controller-secret" {
			t.Error("log request did not use the authenticated live endpoint")
		}
		conn := acceptTestWebSocket(t, w, r)
		if conn == nil {
			return
		}
		defer conn.CloseNow()
		raw, _ := json.Marshal(map[string]string{"type": "warning", "payload": "\x1b]52;c;dG9rZW4=\a request https://user:private-url-token@example.invalid/private-path?unknown=private-query-token failed; private-controller-secret Authorization: Bearer private-bearer-token"})
		_ = conn.Write(t.Context(), websocket.MessageText, raw)
		_, _, _ = conn.Read(t.Context())
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var entries []LogEntry
	err := (Client{BaseURL: server.URL, Secret: "private-controller-secret"}).StreamLogs(ctx, func(entry LogEntry) {
		entries = append(entries, entry)
		cancel()
	})
	if !errors.Is(err, context.Canceled) || len(entries) != 1 || entries[0].Level != "warning" || entries[0].Time.IsZero() {
		t.Fatalf("stream observation/cancel failed: %+v %v", entries, err)
	}
	for _, private := range []string{"private-", "\x1b", "dG9rZW4="} {
		if strings.Contains(entries[0].Message, private) {
			t.Fatalf("log entry retained private data %q", private)
		}
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("cancelled stream left its HTTP request open")
	}
}

func TestLogStreamRejectsBadOrOversizedEventsWithoutEchoingBody(t *testing.T) {
	for name, payload := range map[string]string{
		"html": "<html>private-body</html>", "null": "null", "missing": `{"type":"info"}`,
		"bad-type":    `{"type":"private-body","payload":"message"}`,
		"bad-payload": `{"type":"info","payload":123}`,
		"oversized":   `{"type":"info","payload":"private-body` + strings.Repeat("x", maxLogFrame) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn := acceptTestWebSocket(t, w, r)
				if conn == nil {
					return
				}
				defer conn.CloseNow()
				_ = conn.Write(t.Context(), websocket.MessageText, []byte(payload))
				_, _, _ = conn.Read(t.Context())
			}))
			defer server.Close()
			called := false
			err := (Client{BaseURL: server.URL}).StreamLogs(t.Context(), func(LogEntry) { called = true })
			if err == nil || called || strings.Contains(err.Error(), "private-body") {
				t.Fatalf("invalid response was published or exposed: called=%v error=%v", called, err)
			}
		})
	}
}

func TestQuietLogStreamHasNoWholeResponseTimeoutAndStillCancels(t *testing.T) {
	started, finished := make(chan struct{}), make(chan struct{})
	ready := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		conn := acceptTestWebSocket(t, w, r)
		if conn == nil {
			return
		}
		defer conn.CloseNow()
		close(started)
		_, _, _ = conn.Read(t.Context())
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- (Client{BaseURL: server.URL, HTTP: &http.Client{Timeout: 10 * time.Millisecond}, StreamReady: func() { ready <- struct{}{} }}).StreamLogs(ctx, func(LogEntry) { t.Error("quiet stream fabricated a log event") })
	}()
	<-started
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("quiet WebSocket did not publish its successful handshake")
	}
	select {
	case err := <-done:
		t.Fatalf("quiet live connection inherited buffered API timeout: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("quiet stream did not cancel")
	}
	<-finished
	if len(ready) != 0 {
		t.Fatal("live stream published more than one handshake")
	}
}

func TestLogStreamNeverRedirectsCredentials(t *testing.T) {
	called := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/private-redirect-token", http.StatusFound)
	}))
	defer server.Close()
	err := (Client{BaseURL: server.URL, Secret: "private-controller-secret"}).StreamLogs(t.Context(), func(LogEntry) {})
	if called || err == nil || strings.Contains(err.Error(), "private-") {
		t.Fatalf("unsafe redirect handling: called=%v error=%v", called, err)
	}
}

func TestSafeLogMessageConservativelyRedactsCredentialsAndBoundsUTF8(t *testing.T) {
	for _, message := range []string{
		`password = "private-password" other=value`, `{"token":"private-token","other":"value"}`,
		`{\"token\":\"private-escaped\"}`, `https:\/\/example.invalid\/private-path`,
		"custom+transport://user:private-custom@host.invalid/path?unknown=value", "wss://host.invalid/private-path",
		"Bearer private-bearer-token", "Basic cHJpdmF0ZS1iYXNpYw==", "user:private-userinfo@example.invalid:8080",
		"subscription https://example.invalid/private-path?unknown=private-query", "ss://private-encoded@host.invalid",
		"private-controller-secret", "private-controller-\x1b[31msecret", "api_key: private-api-key",
	} {
		got := SafeLogMessage(message, "private-controller-secret")
		if strings.Contains(got, "private-") || strings.Contains(got, "cHJpdmF0ZS1iYXNpYw==") {
			t.Fatalf("unredacted secret in %q", got)
		}
	}
	got := SafeLogMessage(strings.Repeat("中文", 3000)+"\n\x1b[31m\u202e", "")
	if len(got) > MaxLogMessage+len("…") || !utf8.ValidString(got) || strings.IndexFunc(got, unicode.IsControl) >= 0 || strings.ContainsRune(got, '\u202e') {
		t.Fatal("display message was unbounded, invalid UTF-8 or retained controls")
	}
}

func TestSafeLogMessageRedactsApostrophesInsideURLs(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"path", "GET https://example.invalid/item'one/index?mark=blue done", "GET [URL redacted] done"},
		{"query", "value=https://example.invalid/?q=it's&mark=blue", "value=[URL redacted]"},
		{"single quoted", "url='https://example.invalid/item'one?mark=blue', ok", "url='[URL redacted]', ok"},
		{"double quoted", `{"url":"https://example.invalid/a'b?mark=blue","status":"ok"}`, `{"url":"[URL redacted]","status":"ok"}`},
		{"adjacent", `["https://example.invalid/a'b","https://example.invalid/c'd?mark=blue"]`, `["[URL redacted]","[URL redacted]"]`},
		{"query punctuation", "https://example.invalid/a'b?mark=,,", "[URL redacted]"},
		{"adjacent field", "url='https://example.invalid/a'b?mark=blue',password= yellow", "url='[URL redacted]',[credentials redacted]"},
		{"adjacent bearer", "url='https://example.invalid/a'b',Bearer yellow done", "url='[URL redacted]',[authorization redacted] done"},
		{"plain text", "it's 'ready' for example.invalid", "it's 'ready' for example.invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SafeLogMessage(tc.input, ""); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSafeLogMessageRedactsURLsAfterAuthorization(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"basic", "Basic https://example.invalid/sub?mark=demo", "Basic [URL redacted]"},
		{"bearer", "retry bEaReR custom+transport://example.invalid/a'b?next=https://other.invalid/x?mark=demo done", "retry bEaReR [URL redacted] done"},
		{"nested token", "Basic https://example.invalid/?next=https://other.invalid/sub?token=blue retry complete", "Basic [URL redacted] retry complete"},
		{"query and notes", "Bearer https://example.invalid/?mark=demo&api_key=blue saved notes for later", "Bearer [URL redacted] saved notes for later"},
		{"spaced value", "Basic https://example.invalid/?token= yellow", "Basic [URL redacted]?[credentials redacted]"},
		{"quoted", "Bearer 'https://example.invalid/a'b?mark=demo' done", "Bearer '[URL redacted]' done"},
		{"adjacent authorization", "Basic https://example.invalid/a'b,Bearer yellow done", "Basic [URL redacted][authorization redacted] done"},
		{"adjacent password", "Bearer https://example.invalid/a'b,password= yellow", "Bearer [URL redacted][credentials redacted]"},
		{"separate fields", "Bearer yellow url=https://example.invalid/a'b?mark=demo done", "[authorization redacted] url=[URL redacted] done"},
		{"standalone", "Basic YWJjZA== and Bearer yellow done", "[authorization redacted] and [authorization redacted] done"},
		{"controls", "Bea\x1b[32mrer\x1b[0m\thtt\x1b[31mps://example.invalid/path?mark=demo done", "Bearer [URL redacted] done"},
		{"escaped JSON", `{\"event\":\"Basic https:\/\/example.invalid\/a'b?mark=demo\",\"status\":\"ok\"}`, `{"event":"Basic [URL redacted]","status":"ok"}`},
		{"notes", "notes: it's ready, next check in five minutes", "notes: it's ready, next check in five minutes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SafeLogMessage(tc.input, ""); got != tc.want {
				t.Error("redaction left part of a credential or URL, or dropped surrounding text")
			}
		})
	}
}
