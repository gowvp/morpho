package seedance

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubmissionDoesNotRetryOrFollowRedirect(t *testing.T) {
	var calls atomic.Int32
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("generation redirected") }))
	defer redirect.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, redirect.URL, http.StatusTemporaryRedirect)
	}))
	defer upstream.Close()
	c, e := New(upstream.URL, upstream.Client())
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.Create(t.Context(), "synthetic-key", Request{Model: "ep-test", Operation: TextToVideo, Prompt: "p", Duration: 5})
	if e == nil || calls.Load() != 1 || strings.Contains(e.Error(), "synthetic-key") {
		t.Fatalf("unexpected submit result or duplicate: %v count=%d", e, calls.Load())
	}
}

func TestSubmissionCancellationIsNotSuccess(t *testing.T) {
	var calls atomic.Int32
	arrived := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		arrived <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer upstream.Close()
	c, e := New(upstream.URL, upstream.Client())
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, e := c.Create(ctx, "synthetic-key", Request{Model: "ep-test", Operation: TextToVideo, Prompt: "p", Duration: 5})
		done <- e
	}()
	select {
	case <-arrived:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP request never arrived")
	}
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) || calls.Load() != 1 {
			t.Fatalf("unexpected cancellation result %v count=%d", e, calls.Load())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled request did not exit")
	}
}

func TestOversizedProviderResponseIsNotSuccess(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", (4<<20)+1))
	}))
	defer upstream.Close()
	c, e := New(upstream.URL, upstream.Client())
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.Create(t.Context(), "synthetic-key", Request{Model: "ep-test", Operation: TextToVideo, Prompt: "p", Duration: 5})
	if e == nil || strings.Contains(e.Error(), "synthetic-key") {
		t.Fatalf("accepted or leaked invalid response: %v", e)
	}
}
