package builtins_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

type (
	authorizedTransport struct {
		http.RoundTripper
		token string
	}

	transportFunc func(*http.Request) (*http.Response, error)
)

func TestTruncatedResponse(t *testing.T) {
	body := "{"
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)+1))
			_, err := io.WriteString(w, body)
			assert.NoError(t, err)
		},
	))
	defer srv.Close()
	st := &api.Step{
		ID: "truncated",
		HTTP: &api.HTTPConfig{
			Invoke:     api.HTTPAction{Endpoint: srv.URL},
			Compensate: &api.HTTPAction{Endpoint: srv.URL},
		},
	}
	cl := builtins.NewHTTPClient(time.Second)
	_, err := cl.Invoke(st, nil, nil)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	err = cl.Compensate(st, nil, nil)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestNewHTTPClient(t *testing.T) {
	timeout := 30 * time.Second
	c := builtins.NewHTTPClient(timeout)

	assert.NotNil(t, c)
}

func TestCallbackRedirect(t *testing.T) {
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer dst.Close()
	src := httptest.NewServer(http.RedirectHandler(dst.URL, http.StatusTemporaryRedirect))
	defer src.Close()

	st := &api.Step{
		ID: "redirecting-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: src.URL},
		},
	}
	cl := builtins.NewHTTPClient(time.Second)
	_, err := cl.Invoke(st, nil, api.Metadata{api.MetaWebhookURL: "http://engine/callback"})
	assert.ErrorIs(t, err, api.ErrCrossOriginRedirect)

	_, err = cl.Invoke(st, nil, nil)
	assert.NoError(t, err)
}

func TestSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "POST", r.Method)
			assert.Equal(t, api.JSONContentType, r.Header.Get("Content-Type"))
			assert.Equal(t, engine.UserAgent, r.Header.Get("User-Agent"))

			var req api.Args
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "test-input", req["input"])
			assert.Equal(t, "test-flow", r.Header.Get(api.HeaderFlowID))

			w.Header().Set("Content-Type", api.JSONContentType)
			_ = json.NewEncoder(w).Encode(api.Args{"result": "test-output"})
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}
	args := api.Args{"input": "test-input"}
	meta := api.Metadata{api.MetaFlowID: "test-flow"}

	out, err := cl.Invoke(st, args, meta)
	assert.NoError(t, err)
	assert.Equal(t, "test-output", out["result"])
}

func TestServiceIsolation(t *testing.T) {
	var got string
	record := func(name string) http.RoundTripper {
		return transportFunc(func(*http.Request) (*http.Response, error) {
			got = name
			return httptest.NewRecorder().Result(), nil
		})
	}
	services := builtins.Services{
		"https://example.invalid":        record("default"),
		"https://example.invalid/orders": record("orders"),
	}
	client, err := builtins.NewHTTPClientWithServices(time.Second, services)
	assert.NoError(t, err)
	delete(services, "https://example.invalid/orders")
	_, err = client.Invoke(serviceStep("https://example.invalid/orders/1"), nil, nil)
	assert.NoError(t, err)
	assert.Equal(t, "orders", got)
}

func TestServiceTransport(t *testing.T) {
	_, err := builtins.NewHTTPClientWithServices(time.Second, builtins.Services{
		"https://example.com": nil,
	})
	assert.ErrorIs(t, err, builtins.ErrNoServiceTransport)
}

func TestServiceMatch(t *testing.T) {
	for _, svc := range []string{
		"https://example.com",
		"https://example.com:8443/Orders",
		"https://example.com/a%20b",
		"https://example.com/caf%C3%A9",
		"https://[::1]:8443/orders",
	} {
		t.Run(svc, func(t *testing.T) {
			var got string
			tr := transportFunc(func(req *http.Request) (*http.Response, error) {
				got = req.URL.String()
				return httptest.NewRecorder().Result(), nil
			})
			client, err := builtins.NewHTTPClientWithServices(time.Second, builtins.Services{
				svc: tr,
			})
			assert.NoError(t, err)
			_, err = client.Invoke(serviceStep(svc+"/1"), nil, nil)
			assert.NoError(t, err)
			assert.Equal(t, svc+"/1", got)
		})
	}
}

func TestServiceURL(t *testing.T) {
	for _, tc := range []struct {
		url  string
		text string
	}{
		{url: "https://Example.com", text: ": expected https://example.com"},
		{url: "https://example.com/", text: ": expected https://example.com"},
		{url: "https://example.com:443", text: ": expected https://example.com"},
		{url: "https://example.com?secret", text: ": expected https://example.com"},
		{url: "https://example.com/*", text: ": expected https://example.com/%2A"},
		{url: "https://example.com/a%3Fb"},
		{url: "https://example.com/a%23b"},
		{url: "https://user:secret@example.com"},
		{url: "http://example.com"},
		{url: "example.com"},
		{url: ""},
	} {
		t.Run(tc.url, func(t *testing.T) {
			client, err := builtins.NewHTTPClientWithServices(time.Second, builtins.Services{
				tc.url: http.DefaultTransport,
			})
			assert.Nil(t, client)
			assert.ErrorIs(t, err, builtins.ErrInvalidServiceURL)
			assert.EqualError(t, err, builtins.ErrInvalidServiceURL.Error()+tc.text)
		})
	}
}

func TestServiceOrigin(t *testing.T) {
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer svc.Close()
	services := builtins.Services{svc.URL: svc.Client().Transport}
	_, err := services.Do(svc.Client(), svc.URL, &http.Request{})
	assert.ErrorIs(t, err, api.ErrServiceEndpoint)
	for _, endpoint := range []string{
		"https://other.example",
		strings.Replace(svc.URL, "https:", "http:", 1),
		strings.Replace(svc.URL, "://", "://user@", 1),
	} {
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		assert.NoError(t, err)
		_, err = services.Do(svc.Client(), svc.URL, req)
		assert.ErrorIs(t, err, api.ErrServiceEndpoint)
	}
	req, err := http.NewRequest(http.MethodGet, svc.URL, nil)
	assert.NoError(t, err)
	req.Host = "other.example"
	_, err = services.Do(svc.Client(), svc.URL, req)
	assert.ErrorIs(t, err, api.ErrServiceEndpoint)
}

func TestServiceSelection(t *testing.T) {
	var got string
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Host + " " + r.Header.Get("Authorization")
	}))
	defer svc.Close()
	src := httptest.NewServer(http.RedirectHandler(
		"https://example.com", http.StatusTemporaryRedirect,
	))
	defer src.Close()
	tr := authorizedTransport{
		RoundTripper: svc.Client().Transport,
		token:        "access",
	}
	services := builtins.Services{
		"https://example.com": tr,
		"https://127.0.0.1":   tr,
	}
	for _, tc := range []struct {
		name     string
		endpoint string
		url      string
		want     string
	}{
		{
			name:     "configured origin",
			endpoint: "https://example.com/{id}",
			url:      "https://example.com/1",
			want:     "example.com Bearer access",
		},
		{
			name:     "equivalent origin",
			endpoint: "https://Example.com:443/{id}",
			url:      "https://Example.com:443/1",
			want:     "example.com Bearer access",
		},
		{
			name:     "other port",
			endpoint: svc.URL,
			url:      svc.URL,
			want:     strings.TrimPrefix(svc.URL, "https://") + " ",
		},
		{
			name:     "host placeholder",
			endpoint: "https://{host}/1",
			url:      "https://example.com/1",
			want:     "example.com ",
		},
		{
			name:     "anonymous redirect",
			endpoint: src.URL,
			url:      src.URL,
			want:     "example.com ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got = ""
			req, err := http.NewRequest(http.MethodGet, tc.url, nil)
			assert.NoError(t, err)
			resp, err := services.Do(svc.Client(), tc.endpoint, req)
			if assert.NoError(t, err) {
				assert.NoError(t, resp.Body.Close())
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestServicePath(t *testing.T) {
	var got []string
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		got = append(got, token+" "+r.URL.EscapedPath())
		if to := r.URL.Query().Get("to"); to != "" {
			w.Header().Set("Location", to)
			w.WriteHeader(http.StatusTemporaryRedirect)
		}
	}))
	defer svc.Close()
	host := strings.TrimPrefix(svc.URL, "https://")
	gateway := builtins.Services{}
	for path, token := range map[string]string{
		"":                "default",
		"/payments":       "payments",
		"/payments/admin": "admin",
		"/payments;v=1":   "version",
	} {
		gateway[svc.URL+path] = authorizedTransport{
			RoundTripper: svc.Client().Transport,
			token:        token,
		}
	}
	client, err := builtins.NewHTTPClientWithServices(time.Second, gateway)
	assert.NoError(t, err)
	for _, tc := range []struct {
		name string
		path string
		args api.Args
		want []string
		err  error
	}{
		{
			name: "exact",
			path: "/payments",
			want: []string{"payments /payments"},
		},
		{
			name: "beneath",
			path: "/payments/refunds",
			want: []string{"payments /payments/refunds"},
		},
		{
			name: "longest",
			path: "/payments/admin/x",
			want: []string{"admin /payments/admin/x"},
		},
		{
			name: "sibling",
			path: "/payments-admin",
			want: []string{"default /payments-admin"},
		},
		{
			name: "case",
			path: "/Payments",
			want: []string{"default /Payments"},
		},
		{
			name: "encoded letter",
			path: "/%70ayments/x",
			want: []string{"payments /%70ayments/x"},
		},
		{
			name: "encoded slash",
			path: "/payments/a%2Fb/c%2fd",
			want: []string{"payments /payments/a%2Fb/c%2fd"},
		},
		{
			name: "leading slash",
			path: "/%2Fpayments/x",
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "joined slash",
			path: "/payments%2fx",
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "nested slash",
			path: "/payments/admin%2Fx",
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "reserved",
			path: "/payments;v=1/a%3Bb%3dc",
			want: []string{"version /payments;v=1/a%3Bb%3dc"},
		},
		{
			name: "encoded semicolon",
			path: "/payments%3bv=1/2",
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "encoded equals",
			path: "/payments;v%3D1/4",
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "placeholder",
			path: "/payments/{id}",
			args: api.Args{"id": "a/b;c,d?e#f%"},
			want: []string{"payments /payments/a%2Fb%3Bc%2Cd%3Fe%23f%25"},
		},
		{
			name: "placeholder percent",
			path: "/payments/{tax%}",
			args: api.Args{"tax%": 15},
			want: []string{"payments /payments/15"},
		},
		{
			name: "placeholder slash",
			path: "/payments/{admin/x}",
			args: api.Args{"admin/x": 15},
			want: []string{"payments /payments/15"},
		},
		{
			name: "placeholder query",
			path: "/{a?b}/x",
			args: api.Args{"a?b": "orders"},
			want: []string{"default /orders/x"},
		},
		{
			name: "placeholder fragment",
			path: "/payments/{a#b}/x",
			args: api.Args{"a#b": 15},
			want: []string{"payments /payments/15/x"},
		},
		{
			name: "other entry",
			path: "/{service}/x",
			args: api.Args{"service": "payments"},
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "other entry slash",
			path: "/{service}/x",
			args: api.Args{"service": "/payments"},
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "nested entry",
			path: "/payments/{id}",
			args: api.Args{"id": "admin/x"},
			err:  api.ErrServiceEndpoint,
		},
		{
			name: "redirect within",
			path: "/payments/1?to=/payments/a%252Fb",
			want: []string{"payments /payments/1", "payments /payments/a%2Fb"},
		},
		{
			name: "redirect outside",
			path: "/payments/1?to=/orders",
			want: []string{"payments /payments/1"},
			err:  builtins.ErrServiceRedirect,
		},
		{
			name: "redirect nested",
			path: "/payments/1?to=/payments/admin",
			want: []string{"payments /payments/1"},
			err:  builtins.ErrServiceRedirect,
		},
		{
			name: "redirect leading slash",
			path: "/payments/1?to=/%252Fpayments/5",
			want: []string{"payments /payments/1"},
			err:  builtins.ErrServiceRedirect,
		},
		{
			name: "redirect joined slash",
			path: "/payments/1?to=/payments%252fx",
			want: []string{"payments /payments/1"},
			err:  builtins.ErrServiceRedirect,
		},
		{
			name: "redirect reserved",
			path: "/payments;v=1/1?to=/payments%3Bv=1/a%253Bb",
			want: []string{"version /payments;v=1/1", "version /payments;v=1/a%3Bb"},
		},
		{
			name: "redirect encoded semicolon",
			path: "/payments;v=1/1?to=/payments%253Bv=1/2",
			want: []string{"version /payments;v=1/1"},
			err:  builtins.ErrServiceRedirect,
		},
		{
			name: "redirect encoded equals",
			path: "/payments;v=1/1?to=/payments%3Bv%253d1/2",
			want: []string{"version /payments;v=1/1"},
			err:  builtins.ErrServiceRedirect,
		},
		{
			name: "redirect relative",
			path: "/payments/1?to=/payments/%252e%252e/payments",
			want: []string{"payments /payments/1"},
			err:  builtins.ErrServiceRedirect,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := serviceStep(svc.URL + tc.path)
			for _, call := range []func() error{
				func() error {
					_, err := client.Invoke(st, tc.args, nil)
					return err
				},
				func() error { return client.Compensate(st, tc.args, nil) },
			} {
				got = nil
				err := call()
				assert.ErrorIs(t, err, tc.err)
				retry := errors.Is(err, api.ErrWorkNotCompleted)
				assert.Equal(t, errors.Is(err, builtins.ErrServiceRedirect), retry)
				assert.Equal(t, tc.want, got)
			}
		})
	}
	for _, name := range []api.Name{"host", "host%", "a/b"} {
		t.Run("host placeholder "+string(name), func(t *testing.T) {
			got = nil
			st := serviceStep("https://{" + string(name) + "}/payments/1")
			_, err := client.Invoke(st, api.Args{name: host}, nil)
			_, ok := errors.AsType[*tls.CertificateVerificationError](err)
			assert.True(t, ok)
			assert.Empty(t, got)
		})
	}
}

func TestServiceReserved(t *testing.T) {
	for _, c := range "!$&'()+,;=:@[]" {
		t.Run(string(c), func(t *testing.T) {
			var calls int
			tr := transportFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return httptest.NewRecorder().Result(), nil
			})
			entry := "https://example.com/a" + string(c) + "b"
			svc, err := api.ParseServiceURL(entry)
			assert.NoError(t, err)
			services := builtins.Services{
				"https://example.com": tr,
				svc.String():          tr,
			}
			client, err := builtins.NewHTTPClientWithServices(time.Second, services)
			assert.NoError(t, err)
			escaped := fmt.Sprintf("%%%02X", c)
			_, err = client.Invoke(serviceStep(entry+"/x"+escaped), nil, nil)
			assert.NoError(t, err)
			assert.Equal(t, 1, calls)
			_, err = client.Invoke(serviceStep("https://example.com/a"+escaped+"b/x"), nil, nil)
			assert.ErrorIs(t, err, api.ErrServiceEndpoint)
			assert.Equal(t, 1, calls)
		})
	}
}

func TestServiceRelative(t *testing.T) {
	tr := transportFunc(func(*http.Request) (*http.Response, error) { return nil, io.EOF })
	services := builtins.Services{"https://example.com": tr}
	for _, endpoint := range []string{
		"https://example.com/payments/../payments",
		"https://example.com/payments/%2e%2E/x",
		"https://example.com/payments/a%2F..%2Fb",
	} {
		t.Run(endpoint, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, endpoint, nil)
			assert.NoError(t, err)
			_, err = services.Do(&http.Client{Transport: tr}, endpoint, req)
			assert.ErrorIs(t, err, api.ErrServiceEndpoint)
		})
	}
}

func TestRedirectOrigin(t *testing.T) {
	for _, tc := range []struct {
		name     string
		endpoint string
		location string
		want     string
		err      error
	}{
		{
			name:     "same spelling",
			endpoint: "https://Example.com:443/start",
			location: "https://Example.com:443/done",
			want:     "https://example.com/done",
		},
		{
			name:     "other spelling",
			endpoint: "https://example.com/start",
			location: "https://EXAMPLE.com:0443/done",
			want:     "https://example.com/done",
		},
		{
			name:     "localhost",
			endpoint: "https://LocalHost/start",
			location: "https://LOCALHOST:443/done",
			want:     "https://localhost/done",
		},
		{
			name:     "port",
			endpoint: "https://example.com:8443/start",
			location: "https://Example.com:8443/done",
			want:     "https://example.com:8443/done",
		},
		{
			name:     "other port",
			endpoint: "https://example.com/start",
			location: "https://example.com:8443/done",
			err:      api.ErrCrossOriginRedirect,
		},
		{
			name:     "other host",
			endpoint: "https://example.com/start",
			location: "https://localhost/done",
			err:      api.ErrCrossOriginRedirect,
		},
		{
			name:     "plaintext",
			endpoint: "https://example.com/start",
			location: "http://example.com/done",
			err:      api.ErrCrossOriginRedirect,
		},
		{
			name:     "userinfo",
			endpoint: "https://example.com/start",
			location: "https://user@example.com/done",
			err:      builtins.ErrServiceRedirect,
		},
		{
			name:     "other entry",
			endpoint: "https://example.com/start",
			location: "https://Example.com:443/admin",
			err:      builtins.ErrServiceRedirect,
		},
		{
			name:     "loop",
			endpoint: "https://example.com/start",
			location: "https://Example.com:443/start",
			want:     "https://example.com/start",
			err:      api.ErrTooManyRedirects,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			tr := transportFunc(func(req *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				if req.URL.Path == "/start" {
					w.Header().Set("Location", tc.location)
					w.WriteHeader(http.StatusTemporaryRedirect)
				}
				if req.Response != nil {
					got = req.URL.String()
				}
				return w.Result(), nil
			})
			client, err := builtins.NewHTTPClientWithServices(time.Second, builtins.Services{
				"https://example.com":       tr,
				"https://example.com/admin": tr,
				"https://example.com:8443":  tr,
				"https://localhost":         tr,
			})
			assert.NoError(t, err)
			_, err = client.Invoke(serviceStep(tc.endpoint), nil, nil)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestAnonymousErrorText(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(prev)
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			w.Header().Set("Location", to)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if assert.NoError(t, err) {
			assert.NoError(t, conn.Close())
		}
	}))
	defer svc.Close()
	client := builtins.NewHTTPClient(time.Second)
	for _, tc := range []struct {
		name     string
		endpoint string
		err      error
		retry    bool
	}{
		{
			name:     "invalid host",
			endpoint: "https://{host}/orders?tenant={id}",
			err:      builtins.ErrInvalidEndpoint,
		},
		{
			name:     "closed connection",
			endpoint: svc.URL + "/orders?tenant={id}",
			err:      io.EOF,
			retry:    true,
		},
		{
			name:     "closed redirect",
			endpoint: svc.URL + "/orders?to=/next%3Fsignature={id}",
			err:      io.EOF,
			retry:    true,
		},
		{
			name:     "malformed redirect",
			endpoint: svc.URL + "/orders?to=https://bad%20url/%3Fsignature={id}",
			err:      builtins.ErrServiceRedirect,
			retry:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			args := api.Args{
				"host": "private host",
				"id":   "private",
			}
			_, err := client.Invoke(serviceStep(tc.endpoint), args, nil)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, tc.retry, errors.Is(err, api.ErrWorkNotCompleted))
			assert.NotContains(t, fmt.Sprint(err), "private")
			assert.NotEmpty(t, logs.String())
			assert.NotContains(t, logs.String(), "private")
		})
	}
}

func TestServiceFailure(t *testing.T) {
	var calls atomic.Int32
	svc := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer svc.Close()
	req, err := http.NewRequest(http.MethodGet, svc.URL, nil)
	assert.NoError(t, err)
	_, err = builtins.Services{svc.URL: &http.Transport{}}.Do(svc.Client(), svc.URL, req)
	assert.Error(t, err)
	assert.Zero(t, calls.Load())
}

func TestServiceRedirect(t *testing.T) {
	for _, tc := range []struct {
		status int
		err    error
	}{
		{status: http.StatusMultipleChoices, err: builtins.ErrHTTPError},
		{status: http.StatusMovedPermanently, err: builtins.ErrServiceRedirect},
		{status: http.StatusFound, err: builtins.ErrServiceRedirect},
		{status: http.StatusSeeOther, err: builtins.ErrServiceRedirect},
		{status: http.StatusNotModified, err: builtins.ErrHTTPError},
		{status: http.StatusTemporaryRedirect, err: builtins.ErrServiceRedirect},
		{status: http.StatusPermanentRedirect, err: builtins.ErrServiceRedirect},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			svc := httptest.NewTLSServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/malformed":
						w.Header().Set("Location", "https://bad url/?private")
					case "/valid":
						w.Header().Set("Location", "/done")
					case "/done":
						return
					}
					w.WriteHeader(tc.status)
				},
			))
			defer svc.Close()
			client, err := builtins.NewHTTPClientWithServices(time.Second, builtins.Services{
				svc.URL: svc.Client().Transport,
			})
			assert.NoError(t, err)
			invoke := func(path string) error {
				_, err := client.Invoke(&api.Step{HTTP: &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: svc.URL + path},
				}}, nil, nil)
				return err
			}
			followed := errors.Is(tc.err, builtins.ErrServiceRedirect)

			err = invoke("/malformed")
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, followed, errors.Is(err, api.ErrWorkNotCompleted))
			assert.NotContains(t, fmt.Sprint(err), "private")

			err = invoke("/valid")
			if followed {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, builtins.ErrHTTPError)
				assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
			}

			err = invoke("/missing")
			assert.ErrorIs(t, err, builtins.ErrHTTPError)
			assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
		})
	}
}

func TestNoHTTPConfig(t *testing.T) {
	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID:   "test-step",
		HTTP: nil,
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
}

func TestHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("internal error"))
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.Contains(t, err.Error(), "500")
}

func TestPermanentProblem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", api.ProblemJSONContentType)
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(api.NewProblem(
				http.StatusUnprocessableEntity, "validation failed",
			))
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.Contains(t, err.Error(), "validation failed")
}

func TestProblemMediaParams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", api.ProblemJSONContentType+"; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(api.NewProblem(
				http.StatusUnprocessableEntity, "validation failed",
			))
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.Contains(t, err.Error(), "validation failed")
}

func TestProblemMediaRequired(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", api.JSONContentType)
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(api.NewProblem(
				http.StatusUnprocessableEntity, "validation failed",
			))
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.NotContains(t, err.Error(), "validation failed")
}

func TestRetryableProblem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", api.ProblemJSONContentType)
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(api.NewProblem(
				http.StatusServiceUnavailable, "custom error message",
			))
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.Contains(t, err.Error(), "custom error message")
}

func TestInvalidJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "not JSON", body: "invalid json"},
		{name: "unquoted value", body: `{"value":private}`},
		{name: "number out of range", body: `{"/orders?signature=private": 1e999}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", api.JSONContentType)
					_, _ = w.Write([]byte(tc.body))
				},
			))
			defer server.Close()

			cl := builtins.NewHTTPClient(5 * time.Second)
			st := &api.Step{
				ID: "test-step",
				HTTP: &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: server.URL},
				},
			}

			_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
			assert.ErrorIs(t, err, builtins.ErrInvalidOutputJSON)
			assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
			assert.EqualError(t, err, builtins.ErrInvalidOutputJSON.Error())
		})
	}
}

func TestTimeout(t *testing.T) {
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-serverDone:
			}
		},
	))
	defer server.Close()
	defer close(serverDone)

	cl := builtins.NewHTTPClient(50 * time.Millisecond)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
}

func TestStepTimeoutOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(100 * time.Millisecond)
			w.Header().Set("Content-Type", api.JSONContentType)
			_ = json.NewEncoder(w).Encode(api.Args{"result": "ok"})
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(50 * time.Millisecond)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: server.URL,
				Timeout:  250,
			},
		},
	}

	outputs, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.NoError(t, err)
	assert.Equal(t, "ok", outputs["result"])
}

func TestStepTimeoutShorter(t *testing.T) {
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-serverDone:
			}
		},
	))
	defer server.Close()
	defer close(serverDone)

	cl := builtins.NewHTTPClient(1 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: server.URL,
				Timeout:  10,
			},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
}

func TestEmptyOutputs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", api.JSONContentType)
			w.WriteHeader(http.StatusNoContent)
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	outputs, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.NoError(t, err)
	assert.Nil(t, outputs)
}

func TestMultipleOutputs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", api.JSONContentType)
			_ = json.NewEncoder(w).Encode(api.Args{
				"result1": "value1",
				"result2": 42,
				"result3": true,
			})
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	outputs, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.NoError(t, err)
	assert.Len(t, outputs, 3)
	assert.Equal(t, "value1", outputs["result1"])
}

func TestHTTP4xxError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("bad request"))
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "test-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.Contains(t, err.Error(), "400")
}

func TestHTTPStatusRetry(t *testing.T) {
	tests := []struct {
		status int
		retry  bool
	}{
		{status: http.StatusBadRequest, retry: false},
		{status: http.StatusNotFound, retry: false},
		{status: http.StatusUnprocessableEntity, retry: false},
		{status: http.StatusRequestHeaderFieldsTooLarge, retry: false},
		{status: http.StatusTooManyRequests, retry: true},
		{status: http.StatusRequestTimeout, retry: true},
		{status: http.StatusConflict, retry: false},
		{status: http.StatusPreconditionFailed, retry: false},
		{status: http.StatusInternalServerError, retry: true},
	}
	for _, tc := range tests {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.status)
				},
			))
			defer server.Close()

			cl := builtins.NewHTTPClient(5 * time.Second)
			st := &api.Step{
				ID: "test-step",
				HTTP: &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: server.URL},
				},
			}

			_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
			assert.ErrorIs(t, err, builtins.ErrHTTPError)
			assert.Equal(t, tc.retry, errors.Is(err, api.ErrWorkNotCompleted))
		})
	}
}

func TestGETURLParams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "GET", r.Method)
			assert.Equal(t, "/items/abc%20123", r.URL.EscapedPath())
			assert.Empty(t, r.Header.Get("Content-Type"))

			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Empty(t, body)

			w.Header().Set("Content-Type", api.JSONContentType)
			_ = json.NewEncoder(w).Encode(api.Args{"result": "ok"})
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "get-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: server.URL + "/items/{item_id}",
				Method:   "GET",
			},
		},
	}

	outputs, err := cl.Invoke(st, api.Args{"item_id": "abc 123"}, api.Metadata{})
	assert.NoError(t, err)
	assert.Equal(t, "ok", outputs["result"])
}

func TestURLArgEscaping(t *testing.T) {
	for _, tc := range []struct {
		name     string
		endpoint string
		arg      string
		want     string
		err      error
	}{
		{
			name:     "query value",
			endpoint: "/items?id={id}&kind=a",
			arg:      "1&admin=true",
			want:     "/items?id=1%26admin%3Dtrue&kind=a",
		},
		{
			name:     "nested path value",
			endpoint: "/items/{id}",
			arg:      "v1..2/a",
			want:     "/items/v1..2%2Fa",
		},
		{
			name:     "parent segment",
			endpoint: "/items/{id}/status",
			arg:      "..",
			err:      builtins.ErrRelativeEndpoint,
		},
		{
			name:     "escaped parent segment",
			endpoint: "/items/{id}",
			arg:      "../admin",
			err:      builtins.ErrRelativeEndpoint,
		},
		{
			name:     "joined parent segment",
			endpoint: "/items/.{id}",
			arg:      ".",
			err:      builtins.ErrRelativeEndpoint,
		},
		{
			name:     "empty last segment",
			endpoint: "/items/{id}",
			err:      builtins.ErrEmptyEndpointArg,
		},
		{
			name:     "empty middle segment",
			endpoint: "/items/{id}/cancel?force=1",
			err:      builtins.ErrEmptyEndpointArg,
		},
		{
			name:     "adjacent empty values",
			endpoint: "/items/{id}{id}",
			err:      builtins.ErrEmptyEndpointArg,
		},
		{
			name:     "slash only",
			endpoint: "/items/{id}",
			arg:      "/",
			err:      builtins.ErrEmptyEndpointArg,
		},
		{
			name:     "empty value in a named segment",
			endpoint: "/items/v{id}/",
			want:     "/items/v/",
		},
		{
			name:     "empty query value",
			endpoint: "/items/?id={id}",
			want:     "/items/?id=",
		},
		{
			name:     "whitespace value",
			endpoint: "/items/{id}",
			arg:      " ",
			want:     "/items/%20",
		},
		{
			name:     "path and query",
			endpoint: "/items/{id}/x?id={id}&again={id}",
			arg:      "a b+c&d=e",
			want:     "/items/a%20b+c&d=e/x?id=a+b%2Bc%26d%3De&again=a+b%2Bc%26d%3De",
		},
		{
			name:     "question mark in a name",
			endpoint: "/{a?b}/{id}",
			arg:      "two words",
			want:     "/v/two%20words",
		},
		{
			name:     "slash in a name",
			endpoint: "/{a/b}{id}/x",
			arg:      "two words",
			want:     "/vtwo%20words/x",
		},
		{
			name:     "hash in a name",
			endpoint: "/{a#b}/{id}#{id}",
			arg:      "two words",
			want:     "/v/two%20words",
		},
		{
			name:     "static parent segment",
			endpoint: "/items/../admin",
			err:      builtins.ErrRelativeEndpoint,
		},
		{
			name:     "static escaped segment",
			endpoint: "/items/%2e%2E%2Fadmin",
			err:      builtins.ErrRelativeEndpoint,
		},
		{
			name:     "static path",
			endpoint: "/items//a%20b/?up=../..",
			want:     "/items//a%20b/?up=../..",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			server := httptest.NewServer(http.HandlerFunc(
				func(_ http.ResponseWriter, r *http.Request) {
					got = r.RequestURI
				},
			))
			defer server.Close()
			st := &api.Step{HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: server.URL + tc.endpoint},
			}}
			args := api.Args{
				"id":  tc.arg,
				"a?b": "v",
				"a/b": "v",
				"a#b": "v",
			}
			_, err := builtins.NewHTTPClient(time.Second).Invoke(st, args, nil)
			assert.ErrorIs(t, err, tc.err)
			assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMissingURLArg(t *testing.T) {
	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID: "missing-arg-step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: "https://example.com/items/{item_id}",
				Method:   "GET",
			},
		},
	}

	_, err := cl.Invoke(st, api.Args{}, api.Metadata{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, builtins.ErrMissingEndpointArg)
}

func TestCompensateMethod(t *testing.T) {
	var gotMethod string
	var gotPath string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotBody, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusNoContent)
		},
	))
	defer server.Close()

	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID:       "charge",
		Handling: api.HandlingCompensated,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: server.URL},
			Compensate: &api.HTTPAction{
				Endpoint: server.URL + "/refund/{charge_id}",
				Method:   "PUT",
			},
		},
		Attributes: api.AttributeSpecs{
			"amount": {
				Role:        api.RoleRequired,
				Compensated: true,
			},
			"charge_id": {
				Role:        api.RoleOutput,
				Compensated: true,
			},
		},
	}

	args := api.Args{
		"amount":    10,
		"charge_id": "ch_1",
	}
	err := cl.Compensate(st, args, api.Metadata{})
	assert.NoError(t, err)
	assert.Equal(t, "PUT", gotMethod)
	assert.Equal(t, "/refund/ch_1", gotPath)

	var body api.Args
	assert.NoError(t, json.Unmarshal(gotBody, &body))
	assert.Equal(t, float64(10), body["amount"])
	assert.Equal(t, "ch_1", body["charge_id"])
}

func TestInvokeBody(t *testing.T) {
	for _, method := range []string{"GET", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			var gotBody []byte
			server := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, method, r.Method)
					assert.Empty(t, r.Header.Get("Content-Type"))
					gotBody, _ = io.ReadAll(r.Body)
					w.WriteHeader(http.StatusNoContent)
				},
			))
			defer server.Close()

			cl := builtins.NewHTTPClient(5 * time.Second)
			st := &api.Step{
				ID: "step",
				HTTP: &api.HTTPConfig{
					Invoke: api.HTTPAction{
						Endpoint: server.URL,
						Method:   method,
					},
				},
			}

			_, err := cl.Invoke(st, api.Args{"value": "x"}, nil)
			assert.NoError(t, err)
			assert.Empty(t, gotBody)
		})
	}
}

func TestCompensateBody(t *testing.T) {
	for _, method := range []string{"GET", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			var gotBody []byte
			server := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, method, r.Method)
					assert.Empty(t, r.Header.Get("Content-Type"))
					gotBody, _ = io.ReadAll(r.Body)
					w.WriteHeader(http.StatusNoContent)
				},
			))
			defer server.Close()

			cl := builtins.NewHTTPClient(5 * time.Second)
			st := &api.Step{
				ID: "step",
				HTTP: &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: server.URL},
					Compensate: &api.HTTPAction{
						Endpoint: server.URL + "/undo",
						Method:   method,
					},
				},
			}

			err := cl.Compensate(st, nil, nil)
			assert.NoError(t, err)
			assert.Empty(t, gotBody)
		})
	}
}

func TestCompensateTimeout(t *testing.T) {
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(
		func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-serverDone:
			}
		},
	))
	defer server.Close()
	defer close(serverDone)

	cl := builtins.NewHTTPClient(1 * time.Second)
	st := &api.Step{
		ID: "step",
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: server.URL,
				Timeout:  10,
			},
			Compensate: &api.HTTPAction{Endpoint: server.URL + "/undo"},
		},
	}

	err := cl.Compensate(st, nil, nil)
	assert.Error(t, err)
}

func TestCompensateMissing(t *testing.T) {
	cl := builtins.NewHTTPClient(5 * time.Second)
	st := &api.Step{
		ID:   "step",
		HTTP: &api.HTTPConfig{Invoke: api.HTTPAction{Endpoint: "http://x"}},
	}

	err := cl.Compensate(st, nil, nil)
	assert.ErrorIs(t, err, builtins.ErrNoHTTPConfig)
}

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func (a authorizedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+a.token)
	return a.RoundTripper.RoundTrip(r)
}

func serviceStep(endpoint string) *api.Step {
	return &api.Step{HTTP: &api.HTTPConfig{
		Invoke:     api.HTTPAction{Endpoint: endpoint},
		Compensate: &api.HTTPAction{Endpoint: endpoint},
	}}
}
