package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/go/httpclient/v2"
)

func TestGet(t *testing.T) {
	t.Parallel()
	const limit = 1 << 10
	var flaky, missing, cut atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/echo":
			_, _ = w.Write([]byte(r.Header.Get("Authorization")))
		case "/missing":
			missing.Add(1)
			http.NotFound(w, r)
		case "/flaky":
			if flaky.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte("ok"))
		case "/cut":
			if cut.Add(1) == 1 {
				w.Header().Set("Content-Length", "2")
				_, _ = w.Write([]byte("o"))
				return
			}
			_, _ = w.Write([]byte("ok"))
		case "/max":
			_, _ = w.Write(make([]byte, limit))
		case "/endless":
			_, _ = w.Write(make([]byte, limit+1))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)

	t.Run("header", func(t *testing.T) {
		t.Parallel()
		body, err := Get(t.Context(), srv.URL+"/echo", http.Header{"Authorization": {"Bearer test-token"}}, limit)
		if err != nil || string(body) != "Bearer test-token" {
			t.Errorf("Get with an Authorization header = %q, %v; want the server to read it", body, err)
		}
	})
	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		if _, err := Get(t.Context(), srv.URL+"/missing", nil, limit); err == nil || !strings.Contains(err.Error(), "404") {
			t.Errorf("Get of a 404 = %v, want an error naming the status", err)
		}
		if n := missing.Load(); n != 1 {
			t.Errorf("Get of a 404 asked %d times, want once: a 404 is not transient", n)
		}
	})
	t.Run("transient", func(t *testing.T) {
		t.Parallel()
		body, err := Get(t.Context(), srv.URL+"/flaky", nil, limit)
		if err != nil || string(body) != "ok" {
			t.Errorf("Get after one 503 = %q, %v; want the retried body", body, err)
		}
	})
	t.Run("cut short", func(t *testing.T) {
		t.Parallel()
		body, err := Get(t.Context(), srv.URL+"/cut", nil, limit)
		if err != nil || string(body) != "ok" {
			t.Errorf("Get after one body cut short = %q, %v; want the whole body of the next answer", body, err)
		}
	})
	t.Run("at the bound", func(t *testing.T) {
		t.Parallel()
		body, err := Get(t.Context(), srv.URL+"/max", nil, limit)
		if err != nil || len(body) != limit {
			t.Errorf("Get of %d bytes = %d bytes, %v; want them all", limit, len(body), err)
		}
	})
	t.Run("over the bound", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		_, err := Get(ctx, srv.URL+"/endless", nil, limit)
		var tooLarge *httpclient.ResponseTooLargeError
		if !errors.As(err, &tooLarge) || tooLarge.Limit() != limit {
			t.Errorf("Get of an endless body = %v, want the size refusal at %d bytes", err, limit)
		}
	})
}

// TestGetRefusesARedirectToAnotherHost checks the client refuses a redirect
// that leaves the requested host, so a header such as the refresh's GitHub
// token never reaches it. localhost and 127.0.0.1 are different hosts to the
// policy, which follows one host on any port.
func TestGetRefusesARedirectToAnotherHost(t *testing.T) {
	t.Parallel()
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	t.Cleanup(other.Close)
	u, err := url.Parse(other.URL)
	if err != nil {
		t.Fatal(err)
	}
	target := "http://localhost:" + u.Port() + "/"
	srv := httptest.NewServer(http.RedirectHandler(target, http.StatusFound))
	t.Cleanup(srv.Close)
	_, err = Get(t.Context(), srv.URL+"/", http.Header{"Authorization": {"Bearer test-token"}}, 1<<10)
	if _, ok := errors.AsType[*httpclient.RedirectRefusedError](err); !ok {
		t.Errorf("Get redirected to %s = %v, want the redirect refusal", target, err)
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the other host was asked %d times, want none", n)
	}
}
