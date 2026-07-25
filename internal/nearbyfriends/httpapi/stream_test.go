package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Streaming responses cannot be observed through a ResponseRecorder (the
// handler never returns), so delivery tests run against a real listener with
// a real client. The client timeout doubles as the test deadline.
func newStreamClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}

// waitConnected consumes lines until the ": connected" comment, proving the
// handler has subscribed — after this, published updates cannot be missed.
func waitConnected(t *testing.T, br *bufio.Reader) {
	t.Helper()
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended before connected comment: %v", err)
		}
		if strings.TrimSpace(line) == ": connected" {
			return
		}
	}
}

// readEvent returns the next non-comment SSE frame as (event, data).
func readEvent(t *testing.T, br *bufio.Reader) (event, data string) {
	t.Helper()
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended mid-frame: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "": // frame boundary
			if event != "" || data != "" {
				return event, data
			}
			// comment-only frame (keepalive); keep reading
		}
	}
}

func putLocationHTTP(t *testing.T, client *http.Client, url, body string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("PUT %s: %v", url, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT %s returned %d, want 204", url, resp.StatusCode)
	}
}

func TestStreamReceivesFriendUpdate(t *testing.T) {
	ts := httptest.NewServer(newTestServer(t))
	defer ts.Close()
	client := newStreamClient()

	resp, err := client.Get(ts.URL + "/v1/users/1/stream")
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream returned %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	br := bufio.NewReader(resp.Body)
	waitConnected(t, br)

	// The stranger reports first, then the friend. Publish delivers in call
	// order, so if the stranger's update wrongly reached user 1, it would be
	// the first event read below — no sleeping needed to assert absence.
	putLocationHTTP(t, client, ts.URL+"/v1/users/4/location", `{"latitude":-6.1760,"longitude":106.8270}`)
	putLocationHTTP(t, client, ts.URL+"/v1/users/2/location", `{"latitude":-6.1702,"longitude":106.8311}`)

	event, data := readEvent(t, br)
	if event != "location" {
		t.Fatalf("event = %q, want location", event)
	}
	var got locationEvent
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("decode event data %q: %v", data, err)
	}
	if got.UserID != "2" || got.Name != "Budi" {
		t.Fatalf("first event = %+v, want the friend's (user 2), never the stranger's", got)
	}
	if got.Latitude != -6.1702 || got.Longitude != 106.8311 {
		t.Errorf("event coordinates = (%v, %v), want the reported ones", got.Latitude, got.Longitude)
	}
	if got.UpdatedAt.IsZero() {
		t.Error("event updated_at is zero")
	}
}

func TestStreamUnknownUser(t *testing.T) {
	ts := httptest.NewServer(newTestServer(t))
	defer ts.Close()

	resp, err := newStreamClient().Get(ts.URL + "/v1/users/ghost/stream")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("stream for unknown user returned %d, want 404", resp.StatusCode)
	}
	// No stream bytes were sent, so the error is still plain JSON.
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

// TestStreamEndsOnContextCancel is the unit-level proof of the shutdown path:
// main wires the signal context in via BaseContext, so canceling the request
// context must make the handler return promptly.
func TestStreamEndsOnContextCancel(t *testing.T) {
	srv := newTestServer(t)

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/v1/users/1/stream", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		srv.ServeHTTP(rec, req)
		close(done)
	}()

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream handler did not return within 1s of context cancellation")
	}
	if !strings.Contains(rec.Body.String(), ": connected") && rec.Body.Len() != 0 {
		t.Errorf("unexpected partial body: %q", rec.Body.String())
	}
}
