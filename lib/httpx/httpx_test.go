package httpx_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/scyna/impl/lib/httpx"
)

func TestServerLoggingMiddleware(t *testing.T) {
	var got httpx.Event
	obs := httpx.ObserverFunc(func(e httpx.Event) { got = e })

	h := httpx.Logging(obs)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/foo", nil)
	h.ServeHTTP(rec, req)

	if got.Side != "server" || got.Method != "GET" || got.Path != "/foo" || got.Status != http.StatusCreated {
		t.Fatalf("event sai: %+v", got)
	}
	if got.RequestID == "" {
		t.Fatal("phải sinh request-id")
	}
	if rec.Header().Get(httpx.HeaderRequestID) == "" {
		t.Fatal("request-id phải có trong header phản hồi")
	}
}

func TestServerDefaultStatus200(t *testing.T) {
	var got httpx.Event
	obs := httpx.ObserverFunc(func(e httpx.Event) { got = e })
	h := httpx.Logging(obs)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hi")) // không gọi WriteHeader -> mặc định 200
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if got.Status != http.StatusOK {
		t.Fatalf("mặc định phải 200, got %d", got.Status)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClientRoundTripper(t *testing.T) {
	var got httpx.Event
	obs := httpx.ObserverFunc(func(e httpx.Event) { got = e })

	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		// request-id phải được gắn trước khi gửi đi.
		if r.Header.Get(httpx.HeaderRequestID) == "" {
			t.Error("client phải gắn request-id")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     http.Header{},
		}, nil
	})

	rt := &httpx.RoundTripper{Base: base, Obs: obs}
	req := httptest.NewRequest(http.MethodGet, "http://svc/bar", nil)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if got.Side != "client" || got.Method != "GET" || got.Path != "/bar" || got.Status != http.StatusOK {
		t.Fatalf("event client sai: %+v", got)
	}
}
