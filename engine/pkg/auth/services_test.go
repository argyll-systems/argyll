package auth_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/auth"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

type (
	messageSigner struct{ failedSigner }

	failedSigner struct{ crypto.Signer }

	signerOnly struct{ crypto.Signer }
)

const (
	privateMode      = 0o600
	wantServiceCalls = 3
	tokenDeadline    = 100 * time.Millisecond
	proxyProcess     = "ARGYLL_TEST_PROXY_PROCESS"
	notCompleted     = "work not completed\n"
)

func TestMain(m *testing.M) {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		_ = os.Unsetenv(name)
	}
	os.Exit(m.Run())
}

func TestServiceAuth(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cert   bool
		oauth  bool
		key    string
		tokens int32
	}{
		{name: "client certificate", cert: true},
		{name: "OAuth", oauth: true, tokens: 1},
		{name: "headers", key: "secret"},
		{name: "all", cert: true, oauth: true, key: "secret", tokens: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var tokens atomic.Int32
			issuer := httptest.NewUnstartedServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					tokens.Add(1)
					assert.Empty(t, r.TLS.PeerCertificates)
					assert.Empty(t, r.Header.Get("X-Api-Key"))
					id, secret, ok := r.BasicAuth()
					assert.True(t, ok)
					assert.Equal(t, "orders", id)
					assert.Equal(t, "key", secret)
					assert.Equal(t, "dispatch", r.FormValue("scope"))
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprint(w, `{"access_token":"access","token_type":"Bearer"}`)
				},
			))
			issuer.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
			issuer.StartTLS()
			defer issuer.Close()

			var calls atomic.Int32
			svc := httptest.NewUnstartedServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					assert.Equal(t, tc.cert, len(r.TLS.VerifiedChains) > 0)
					want := ""
					if tc.oauth {
						want = "Bearer access"
					}
					assert.Equal(t, want, r.Header.Get("Authorization"))
					assert.Equal(t, tc.key, r.Header.Get("X-Api-Key"))
					if r.URL.Path == "/redirect" {
						http.Redirect(w, r, issuer.URL, http.StatusTemporaryRedirect)
					}
				},
			))
			cfg := map[string]any{}
			if tc.cert {
				svc.TLS = &tls.Config{
					ClientAuth: tls.RequireAndVerifyClientCert,
					ClientCAs:  clientCertificate(t, dir),
				}
				cfg["cert_file"] = "client.pem"
				cfg["key_file"] = "client.key"
			}
			svc.StartTLS()
			defer svc.Close()
			if tc.oauth {
				cfg["oauth"] = serviceOAuth(issuer.URL)
			}
			if tc.key != "" {
				cfg["headers"] = map[string]string{"x-api-key": tc.key}
			}
			client := serviceClient(t, dir, svc, cfg)
			st := serviceStep(svc.URL)
			_, err := client.Invoke(st, nil, nil)
			assert.NoError(t, err)
			assert.NoError(t, client.Compensate(st, nil, nil))
			st.HTTP.Invoke.Endpoint = svc.URL + "/redirect"
			_, err = client.Invoke(st, nil, nil)
			assert.ErrorIs(t, err, api.ErrCrossOriginRedirect)
			public := httptest.NewServer(http.HandlerFunc(
				func(_ http.ResponseWriter, r *http.Request) {
					assert.Empty(t, r.Header.Get("Authorization"))
					assert.Empty(t, r.Header.Get("X-Api-Key"))
				},
			))
			defer public.Close()
			st.HTTP.Compensate.Endpoint = public.URL
			assert.NoError(t, client.Compensate(st, nil, nil))
			assert.Equal(t, int32(wantServiceCalls), calls.Load())
			assert.Equal(t, tc.tokens, tokens.Load())
		})
	}
}

func TestNewServices(t *testing.T) {
	dir := t.TempDir()
	svc := httptest.NewUnstartedServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				assert.Empty(t, r.TLS.PeerCertificates)
				assert.Empty(t, r.Header.Get("X-Api-Key"))
				assert.Equal(t, "orders.read", r.FormValue("scope"))
				w.Header().Set("Content-Type", api.JSONContentType)
				_, _ = fmt.Fprint(w, `{"access_token":"access"}`)
				return
			}
			assert.NotEmpty(t, r.TLS.VerifiedChains)
			assert.Equal(t, "staple", string(r.TLS.OCSPResponse))
			assert.Equal(t, [][]byte{[]byte("stamp")}, r.TLS.SignedCertificateTimestamps)
			assert.Equal(t, "Bearer access", r.Header.Get("Authorization"))
			assert.Equal(t, "secret", r.Header.Get("X-Api-Key"))
		},
	))
	svc.TLS = &tls.Config{
		ClientAuth: tls.VerifyClientCertIfGiven,
		ClientCAs:  clientCertificate(t, dir),
	}
	svc.StartTLS()
	defer svc.Close()
	cert := clientKeyPair(t, dir)
	cert.SupportedSignatureAlgorithms = []tls.SignatureScheme{tls.Ed25519}
	cert.OCSPStaple = []byte("staple")
	cert.SignedCertificateTimestamps = [][]byte{[]byte("stamp")}
	roots := x509.NewCertPool()
	roots.AddCert(svc.Certificate())
	scopes := []string{"orders.read"}
	headers := map[string]string{"X-Api-Key": "secret"}
	client := credentialsClient(t, auth.ServiceCredentials{
		URL: svc.URL,
		OAuth: &auth.ClientCredentials{
			TokenURL:     svc.URL + "/token",
			ClientID:     "orders",
			ClientSecret: "key",
			Scopes:       scopes,
		},
		Headers:     headers,
		Certificate: cert,
		RootCAs:     roots,
	})

	scopes[0] = "orders.write"
	headers["X-Api-Key"] = "altered"
	clear(cert.Certificate[0])
	cert.Certificate[0] = nil
	cert.PrivateKey = nil
	cert.SupportedSignatureAlgorithms[0] = tls.PSSWithSHA256
	clear(cert.OCSPStaple)
	clear(cert.SignedCertificateTimestamps[0])
	cert.SignedCertificateTimestamps[0] = nil
	_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
	assert.NoError(t, err)
}

func TestRootIsolation(t *testing.T) {
	svc := httptest.NewTLSServer(nil)
	defer svc.Close()
	roots := x509.NewCertPool()
	client := credentialsClient(t, auth.ServiceCredentials{
		URL:     svc.URL,
		Headers: map[string]string{"X-Api-Key": "secret"},
		RootCAs: roots,
	})
	roots.AddCert(svc.Certificate())
	_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
	_, ok := errors.AsType[x509.UnknownAuthorityError](err)
	assert.True(t, ok)
}

func TestCertificateSigner(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(prev)
	for _, tc := range []struct {
		name    string
		version uint16
		wrap    func(crypto.Signer) crypto.Signer
		fails   bool
	}{
		{name: "standard 1.2", version: tls.VersionTLS12},
		{name: "standard 1.3", version: tls.VersionTLS13},
		{name: "external 1.2", version: tls.VersionTLS12, wrap: externalKey},
		{name: "external 1.3", version: tls.VersionTLS13, wrap: externalKey},
		{name: "message 1.2", version: tls.VersionTLS12, wrap: messageKey},
		{name: "message 1.3", version: tls.VersionTLS13, wrap: messageKey},
		{name: "failed 1.2", version: tls.VersionTLS12, wrap: failedKey, fails: true},
		{name: "failed 1.3", version: tls.VersionTLS13, wrap: failedKey, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			svc := httptest.NewUnstartedServer(http.HandlerFunc(
				func(_ http.ResponseWriter, r *http.Request) {
					assert.Equal(t, tc.version, r.TLS.Version)
					assert.NotEmpty(t, r.TLS.PeerCertificates)
				},
			))
			svc.Config.ErrorLog = log.New(io.Discard, "", 0)
			svc.TLS = &tls.Config{
				ClientAuth: tls.RequireAnyClientCert,
				MaxVersion: tc.version,
			}
			svc.StartTLS()
			defer svc.Close()
			roots := x509.NewCertPool()
			roots.AddCert(svc.Certificate())
			cert := svc.TLS.Certificates[0]
			if tc.wrap != nil {
				cert.PrivateKey = tc.wrap(cert.PrivateKey.(crypto.Signer))
			}
			client := credentialsClient(t, auth.ServiceCredentials{
				URL:         svc.URL,
				Certificate: &cert,
				RootCAs:     roots,
			})
			_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
			if !tc.fails {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
			for _, text := range []string{fmt.Sprint(err), logs.String()} {
				assert.Contains(t, text, auth.ErrServiceSigning.Error())
				assert.NotContains(t, text, "private")
			}
		})
	}
}

func TestSigningFailure(t *testing.T) {
	dir := t.TempDir()
	clientCertificate(t, dir)
	pair := clientKeyPair(t, dir)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	assert.NoError(t, err)
	digest := make([]byte, crypto.SHA256.Size())
	for _, tc := range []struct {
		name string
		key  crypto.Signer
		hash crypto.Hash
	}{
		{name: "error", key: failedKey(key), hash: crypto.SHA256},
		{name: "empty", key: &rsa.PrivateKey{}, hash: crypto.SHA256},
		{name: "no scalar", key: &ecdsa.PrivateKey{PublicKey: key.PublicKey}, hash: crypto.SHA256},
		{name: "short", key: ed25519.PrivateKey{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services, err := auth.NewServices(certificateServices(pair.Certificate, tc.key))
			assert.NoError(t, err)
			tr, ok := services["https://example.com"].(*http.Transport)
			if !assert.True(t, ok) {
				return
			}
			cert, err := tr.TLSClientConfig.GetClientCertificate(nil)
			assert.NoError(t, err)
			signer, ok := cert.PrivateKey.(crypto.MessageSigner)
			if !assert.True(t, ok) {
				return
			}
			assert.NotPanics(t, func() {
				assert.Equal(t, pair.Leaf.PublicKey, signer.Public())
				_, err := signer.Sign(rand.Reader, digest, tc.hash)
				assert.Equal(t, auth.ErrServiceSigning, err)
				_, err = signer.SignMessage(rand.Reader, digest, tc.hash)
				assert.Equal(t, auth.ErrServiceSigning, err)
			})
		})
	}
}

func TestIncompletePair(t *testing.T) {
	dir := t.TempDir()
	clientCertificate(t, dir)
	path := filepath.Join(dir, "config.json")
	for _, field := range []string{
		`"cert_file":"client.pem"`,
		`"key_file":"client.key"`,
	} {
		t.Run(field, func(t *testing.T) {
			src := `[{"url":"https://example.com","headers":{"X-Api-Key":"secret"},` + field + `}]`
			assert.NoError(t, os.WriteFile(path, []byte(src), privateMode))
			_, err := auth.LoadServices(path)
			assert.ErrorIs(t, err, auth.ErrServiceIdentity)
		})
	}
}

func TestNewServicesError(t *testing.T) {
	dir := t.TempDir()
	clientCertificate(t, dir)
	pair := clientKeyPair(t, dir)
	headers := map[string]string{"X-Api-Key": "secret"}
	for _, tc := range []struct {
		name     string
		services []auth.ServiceCredentials
		err      error
	}{
		{
			name:     "no credentials",
			services: []auth.ServiceCredentials{{URL: "https://example.com"}},
			err:      auth.ErrServiceIdentity,
		},
		{
			name:     "no certificate chain",
			services: certificateServices(nil, pair.PrivateKey),
			err:      auth.ErrServiceIdentity,
		},
		{
			name:     "empty leaf",
			services: certificateServices([][]byte{{}}, pair.PrivateKey),
			err:      auth.ErrServiceConfig,
		},
		{
			name:     "no private key",
			services: certificateServices(pair.Certificate, nil),
			err:      auth.ErrServiceIdentity,
		},
		{
			name: "invalid URL",
			services: []auth.ServiceCredentials{{
				URL:     "https://user:secret@example.com",
				Headers: headers,
			}},
			err: auth.ErrServiceConfig,
		},
		{
			name: "repeated URL",
			services: []auth.ServiceCredentials{
				{
					URL:     "https://example.com",
					Headers: headers,
				},
				{
					URL:     "https://Example.com:443",
					Headers: headers,
				},
			},
			err: auth.ErrServiceConfig,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services, err := auth.NewServices(tc.services)
			assert.Nil(t, services)
			assert.ErrorIs(t, err, auth.ErrServiceConfig)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t,
				tc.err == auth.ErrServiceIdentity, errors.Is(err, auth.ErrServiceIdentity))
			assert.NotContains(t, fmt.Sprint(err), "secret")
		})
	}
}

func TestServiceHeaders(t *testing.T) {
	var got []http.Header
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header)
		if r.URL.Path == "/invoke" {
			http.Redirect(w, r, "/done", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer svc.Close()
	client := serviceClient(t, t.TempDir(), svc, map[string]any{
		"headers": map[string]string{
			"authorization": "Basic secret",
			"X-Api-Key":     "secret",
		},
	})
	meta := api.Metadata{api.MetaFlowID: "flow"}
	_, err := client.Invoke(serviceStep(svc.URL), nil, meta)
	assert.ErrorIs(t, err, builtins.ErrHTTPError)
	assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.NotContains(t, err.Error(), "secret")
	assert.Len(t, got, 2)
	for _, header := range got {
		assert.Equal(t, []string{"Basic secret"}, header["Authorization"])
		assert.Equal(t, []string{"secret"}, header["X-Api-Key"])
		assert.Equal(t, "flow", header.Get(api.HeaderFlowID))
		assert.Equal(t, api.JSONContentType, header.Get("Accept"))
	}
}

func TestHeaderIsolation(t *testing.T) {
	svc := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "secret", r.Header.Get("X-Api-Key"))
	}))
	defer svc.Close()
	services, err := auth.LoadServices(writeServices(t, t.TempDir(), svc, map[string]any{
		"url":     svc.URL,
		"headers": map[string]string{"X-Api-Key": "secret"},
	}))
	assert.NoError(t, err)
	for range 2 {
		req, err := http.NewRequest(http.MethodGet, svc.URL, nil)
		assert.NoError(t, err)
		resp, err := services[svc.URL].RoundTrip(req)
		assert.NoError(t, err)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, req.Header)
		resp.Request.Header["X-Api-Key"][0] = "altered"
	}
}

func TestHeaderConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		headers string
		oauth   bool
		err     error
	}{
		{headers: `{"X-Api-Key":"secret"}`},
		{headers: `{"X-Api-Key":"secret","Authorization":"Bearer secret"}`},
		{headers: `{"X-Api-Key":"secret"}`, oauth: true},
		{headers: `{"authorization":"secret"}`, oauth: true, err: auth.ErrServiceHeader},
		{headers: `{}`, err: auth.ErrServiceIdentity},
		{headers: `{"":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"X Api Key":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"X-Api-Key":""}`, err: auth.ErrServiceHeader},
		{headers: `{"X-Api-Key":"   "}`, err: auth.ErrServiceHeader},
		{headers: `{"X-Api-Key":" secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"X-Api-Key":"secret "}`, err: auth.ErrServiceHeader},
		{headers: `{"X-Api-Key":"secret\r\nHost: other"}`, err: auth.ErrServiceHeader},
		{headers: `{"X-Api-Key":"secret","x-api-key":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"host":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"TE":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"content-type":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"Accept-Encoding":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"Content-Encoding":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"Expect":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"Range":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"Proxy-Authorization":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `{"argyll-flow-id":"secret"}`, err: auth.ErrServiceHeader},
		{headers: `["secret"]`, err: auth.ErrServiceConfig},
	} {
		t.Run(tc.headers, func(t *testing.T) {
			src := `[{"url":"https://example.com","headers":` + tc.headers
			if tc.oauth {
				src += `,"oauth":{"token_url":"https://idp","client_id":"a","client_secret":"b"}`
			}
			assert.NoError(t, os.WriteFile(path, []byte(src+`}]`), privateMode))
			_, err := auth.LoadServices(path)
			assert.ErrorIs(t, err, tc.err)
			assert.NotContains(t, fmt.Sprint(err), "secret")
		})
	}
}

func TestTokenDeadline(t *testing.T) {
	canceled := make(chan struct{})
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/token", r.URL.Path)
		_ = r.ParseForm()
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(time.Second):
			http.Error(w, "late", http.StatusRequestTimeout)
		}
	}))
	defer svc.Close()
	client := serviceClient(t, t.TempDir(), svc, map[string]any{
		"oauth": serviceOAuth(svc.URL + "/token"),
	})
	st := serviceStep(svc.URL)
	st.HTTP.Invoke.Timeout = tokenDeadline.Milliseconds()
	_, err := client.Invoke(st, nil, nil)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Error("token request outlived the Step deadline")
	}
}

func TestConcurrentRefresh(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var tokens atomic.Int32
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			assert.Equal(t, "Bearer access", r.Header.Get("Authorization"))
			return
		}
		if tokens.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			w.Header().Set("Content-Type", api.JSONContentType)
			_, _ = fmt.Fprint(w, `{"access_token":"access"}`)
		case <-r.Context().Done():
		}
	}))
	defer svc.Close()
	client := serviceClient(t, t.TempDir(), svc, map[string]any{
		"oauth": serviceOAuth(svc.URL + "/token"),
	})
	st := serviceStep(svc.URL)
	st.HTTP.Compensate.Timeout = tokenDeadline.Milliseconds()
	done := make(chan error, 1)
	go func() {
		_, err := client.Invoke(st, nil, nil)
		done <- err
	}()
	select {
	case <-started:
		assert.ErrorIs(t, client.Compensate(st, nil, nil), context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Error("token request never started")
	}
	close(release)
	assert.NoError(t, <-done)
	assert.NoError(t, client.Compensate(st, nil, nil))
	assert.Equal(t, int32(1), tokens.Load())
}

func TestTokenFailure(t *testing.T) {
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/token", r.URL.Path)
		http.Error(w, "sensitive response", http.StatusBadRequest)
	}))
	defer svc.Close()
	client := serviceClient(t, t.TempDir(), svc, map[string]any{
		"oauth": serviceOAuth(svc.URL + "/token"),
	})
	_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
	assert.ErrorIs(t, err, auth.ErrServiceToken)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	if err != nil {
		assert.NotContains(t, err.Error(), "sensitive response")
	}
}

func TestTokenErrorText(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		location string
		body     string
		want     string
	}{
		{
			name:   "standard code",
			status: http.StatusBadRequest,
			body:   `{"error":"invalid_client","error_description":"private"}`,
			want:   ": status 400 invalid_client",
		},
		{
			name:   "other code",
			status: http.StatusBadRequest,
			body:   `{"error":"invalid_client (private)"}`,
			want:   ": status 400",
		},
		{
			name:     "malformed redirect",
			status:   http.StatusFound,
			location: "https://bad url/?token=private",
		},
		{
			name:     "cross-origin redirect",
			status:   http.StatusFound,
			location: "https://private.example",
			want:     ": " + api.ErrCrossOriginRedirect.Error(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := httptest.NewTLSServer(http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", api.JSONContentType)
					w.Header().Set("Location", tc.location)
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprint(w, tc.body)
				},
			))
			defer svc.Close()
			client := serviceClient(t, t.TempDir(), svc, map[string]any{
				"oauth": serviceOAuth(svc.URL + "/token"),
			})
			st := serviceStep(svc.URL)
			st.HTTP.Invoke.Endpoint = svc.URL + "/orders/{id}?signature={id}"
			_, err := client.Invoke(st, api.Args{"id": "private"}, nil)
			assert.ErrorIs(t, err, auth.ErrServiceToken)
			assert.EqualError(t, err, notCompleted+auth.ErrServiceToken.Error()+tc.want)
		})
	}
}

func TestRedirectErrorText(t *testing.T) {
	for _, tc := range []struct {
		name     string
		location string
		want     string
	}{
		{
			name:     "token failure",
			location: "/other?signature=private",
			want:     auth.ErrServiceToken.Error() + ": status 400 invalid_client",
		},
		{
			name:     "malformed location",
			location: "https://bad url/?signature=private",
			want:     builtins.ErrServiceRedirect.Error(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tokens atomic.Int32
			svc := httptest.NewTLSServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", api.JSONContentType)
					switch {
					case r.URL.Path != "/token":
						w.Header().Set("Location", tc.location)
						w.WriteHeader(http.StatusTemporaryRedirect)
					case tokens.Add(1) == 1:
						_, _ = fmt.Fprint(w, `{"access_token":"access","expires_in":1}`)
					default:
						w.WriteHeader(http.StatusBadRequest)
						_, _ = fmt.Fprint(w, `{"error":"invalid_client"}`)
					}
				},
			))
			defer svc.Close()
			client := serviceClient(t, t.TempDir(), svc, map[string]any{
				"oauth": serviceOAuth(svc.URL + "/token"),
			})
			_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
			assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
			assert.EqualError(t, err, notCompleted+tc.want)
		})
	}
}

func TestIssuerUnreachable(t *testing.T) {
	issuer := httptest.NewTLSServer(nil)
	issuer.Close()
	svc := httptest.NewTLSServer(nil)
	defer svc.Close()
	for _, tc := range []struct {
		name   string
		issuer string
		want   error
	}{
		{name: "refused", issuer: issuer.URL, want: syscall.ECONNREFUSED},
		{name: "unresolved", issuer: "https://private..invalid", want: auth.ErrServiceLookup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := serviceClient(t, t.TempDir(), svc, map[string]any{
				"oauth": serviceOAuth(tc.issuer),
			})
			_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
			assert.ErrorIs(t, err, tc.want)
			assert.EqualError(t,
				err, notCompleted+auth.ErrServiceToken.Error()+": "+tc.want.Error())
		})
	}
}

func TestTokenRenewal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		expires int
		reject  bool
		tokens  int32
	}{
		{name: "expired", expires: 1, tokens: 2},
		{name: "rejected", reject: true, tokens: 2},
		{name: "valid", tokens: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tokens atomic.Int32
			svc := httptest.NewTLSServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/token" {
						w.Header().Set("Content-Type", api.JSONContentType)
						_, _ = fmt.Fprintf(
							w, `{"access_token":"t%d","expires_in":%d}`, tokens.Add(1), tc.expires,
						)
						return
					}
					if tc.reject && r.Header.Get("Authorization") == "Bearer t1" {
						w.WriteHeader(http.StatusUnauthorized)
					}
				},
			))
			defer svc.Close()
			client := serviceClient(t, t.TempDir(), svc, map[string]any{
				"oauth": serviceOAuth(svc.URL + "/token"),
			})
			st := serviceStep(svc.URL)
			_, err := client.Invoke(st, nil, nil)
			assert.Equal(t, tc.reject, errors.Is(err, builtins.ErrHTTPError))
			_, err = client.Invoke(st, nil, nil)
			assert.NoError(t, err)
			assert.Equal(t, tc.tokens, tokens.Load())
		})
	}
}

func TestLateRejection(t *testing.T) {
	var tokens, calls atomic.Int32
	arrived := make(chan struct{}, 2)
	refreshing := make(chan struct{}, 1)
	gates := map[string]chan struct{}{
		"/token":  make(chan struct{}),
		"/during": make(chan struct{}),
		"/late":   make(chan struct{}),
	}
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		var n int32
		if r.URL.Path == "/token" {
			n = tokens.Add(1)
		} else {
			calls.Add(1)
		}
		gate := gates[r.URL.Path]
		switch {
		case n == 1:
			gate = nil
		case n > 1:
			notify(refreshing)
		case gate != nil:
			notify(arrived)
		}
		if gate != nil {
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
		}
		if n > 0 {
			w.Header().Set("Content-Type", api.JSONContentType)
			_, _ = fmt.Fprintf(w, `{"access_token":"t%d"}`, n)
			return
		}
		if r.Header.Get("Authorization") == "Bearer t1" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer svc.Close()
	client := serviceClient(t, t.TempDir(), svc, map[string]any{
		"oauth": serviceOAuth(svc.URL + "/token"),
	})
	invoke := func(path string) <-chan error {
		st := serviceStep(svc.URL)
		st.HTTP.Invoke.Endpoint = svc.URL + path
		done := make(chan error, 1)
		go func() {
			_, err := client.Invoke(st, nil, nil)
			done <- err
		}()
		return done
	}
	rejected := func(done <-chan error) {
		err := await(t, done)
		assert.ErrorIs(t, err, builtins.ErrHTTPError)
		assert.NotErrorIs(t, err, api.ErrWorkNotCompleted)
	}

	during := invoke("/during")
	late := invoke("/late")
	await(t, arrived)
	await(t, arrived)
	rejected(invoke("/first"))
	renewed := invoke("/renewed")
	await(t, refreshing)
	close(gates["/during"])
	rejected(during)
	close(gates["/token"])
	assert.NoError(t, await(t, renewed))
	close(gates["/late"])
	rejected(late)
	assert.NoError(t, await(t, invoke("/last")))
	assert.Equal(t, int32(2), tokens.Load())
	assert.Equal(t, int32(5), calls.Load())
}

func TestServiceProxy(t *testing.T) {
	for _, tc := range []struct {
		name     string
		env      map[string]string
		url      string
		endpoint string
		cert     bool
		tunnels  int32
		err      error
	}{
		{
			name: "certificate",
			env:  map[string]string{"HTTPS_PROXY": "https://PROXY"},
			cert: true,
			err:  auth.ErrServiceProxy,
		},
		{
			name:     "loopback",
			env:      map[string]string{"HTTPS_PROXY": "https://PROXY"},
			url:      "https://LocalHost:443/invoke",
			endpoint: "https://LOCALHOST",
			cert:     true,
		},
		{
			name: "bypassed",
			env: map[string]string{
				"HTTPS_PROXY": "https://PROXY",
				"NO_PROXY":    "example.com",
			},
			cert: true,
		},
		{
			name:     "plaintext",
			env:      map[string]string{"HTTPS_PROXY": "http://PROXY"},
			endpoint: "https://example.com",
			cert:     true,
			tunnels:  1,
		},
		{
			name:     "token",
			env:      map[string]string{"HTTPS_PROXY": "https://PROXY"},
			endpoint: "https://example.com",
			tunnels:  2,
		},
		{
			name:     "shorthand",
			env:      map[string]string{"https_proxy": "PROXY"},
			endpoint: "https://example.com",
			cert:     true,
			tunnels:  1,
		},
		{
			name: "precedence",
			env: map[string]string{
				"HTTPS_PROXY": "http://PROXY",
				"https_proxy": "bad proxy",
			},
			endpoint: "https://example.com",
			cert:     true,
			tunnels:  1,
		},
		{
			name: "socks",
			env:  map[string]string{"HTTPS_PROXY": "socks5://user:private@PROXY"},
			cert: true,
		},
		{
			name: "ipv6",
			env:  map[string]string{"HTTPS_PROXY": "[::1]:3128"},
			cert: true,
		},
		{
			name: "hostless",
			env:  map[string]string{"HTTPS_PROXY": "http://user:private@:3128"},
			cert: true,
			err:  auth.ErrProxyAddress,
		},
		{
			name: "malformed",
			env:  map[string]string{"HTTPS_PROXY": "user:private@bad proxy:3128"},
			cert: true,
			err:  auth.ErrProxyAddress,
		},
		{
			name: "invalid_url",
			env:  map[string]string{"https_proxy": "http://user:private@bad proxy:3128"},
			err:  auth.ErrProxyAddress,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if os.Getenv(proxyProcess) == "" {
				t.Parallel()
				// Go reads the proxy environment once per process
				cmd := exec.Command(
					os.Args[0], "-test.v", "-test.timeout=30s", "-test.run", t.Name(),
				)
				cmd.Env = append(os.Environ(), proxyProcess+"=1")
				out, err := cmd.CombinedOutput()
				assert.NoError(t, err)
				assert.Contains(t, string(out), "--- PASS: "+t.Name())
				return
			}
			dir := t.TempDir()
			roots := clientCertificate(t, dir)
			svc := httptest.NewUnstartedServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, tc.cert, len(r.TLS.VerifiedChains) > 0)
					if r.URL.Path == "/token" {
						w.Header().Set("Content-Type", api.JSONContentType)
						_, _ = fmt.Fprint(w, `{"access_token":"access"}`)
					}
				},
			))
			svc.TLS = &tls.Config{
				ClientAuth: tls.VerifyClientCertIfGiven,
				ClientCAs:  roots,
			}
			svc.StartTLS()
			defer svc.Close()

			var tunnels atomic.Int32
			proxy := httptest.NewUnstartedServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					tunnels.Add(1)
					assert.Equal(t, http.MethodConnect, r.Method)
					assert.True(t, r.TLS == nil || len(r.TLS.PeerCertificates) == 0)
					openTunnel(t, w, svc.Listener.Addr().String())
				},
			))
			proxy.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
			if strings.HasPrefix(tc.env["HTTPS_PROXY"], "https:") {
				proxy.StartTLS()
			} else {
				proxy.Start()
			}
			defer proxy.Close()
			for name, value := range tc.env {
				addr := proxy.Listener.Addr().String()
				t.Setenv(name, strings.ReplaceAll(value, "PROXY", addr))
			}

			cfg := map[string]any{"url": cmp.Or(tc.url, "https://example.com")}
			if tc.cert {
				cfg["cert_file"] = "client.pem"
				cfg["key_file"] = "client.key"
			} else {
				cfg["oauth"] = serviceOAuth("https://example.com/token")
			}
			services, err := auth.LoadServices(writeServices(t, dir, svc, cfg))
			assert.ErrorIs(t, err, tc.err)
			assert.NotContains(t, fmt.Sprint(err), "private")
			if tc.endpoint != "" {
				client, err := builtins.NewHTTPClientWithServices(time.Second, services)
				assert.NoError(t, err)
				_, err = client.Invoke(serviceStep(tc.endpoint), nil, nil)
				assert.Equal(t, tc.tunnels == 0, err != nil)
			}
			assert.Equal(t, tc.tunnels, tunnels.Load())
		})
	}
}

func TestUnlistedAuthority(t *testing.T) {
	dir := t.TempDir()
	clientCertificate(t, dir)
	var calls atomic.Int32
	svc := httptest.NewUnstartedServer(http.HandlerFunc(
		func(http.ResponseWriter, *http.Request) {
			calls.Add(1)
		},
	))
	svc.TLS = &tls.Config{
		ClientAuth: tls.VerifyClientCertIfGiven,
		ClientCAs:  clientCertificate(t, t.TempDir()),
	}
	svc.StartTLS()
	defer svc.Close()
	client := serviceClient(t, dir, svc, map[string]any{
		"cert_file": "client.pem",
		"key_file":  "client.key",
	})
	_, err := client.Invoke(serviceStep(svc.URL), nil, nil)
	assert.ErrorIs(t, err, api.ErrWorkNotCompleted)
	assert.Zero(t, calls.Load())
}

func TestUntrustedServer(t *testing.T) {
	for _, name := range []string{"service", "issuer"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			svc := httptest.NewTLSServer(http.HandlerFunc(
				func(http.ResponseWriter, *http.Request) {
					calls.Add(1)
				},
			))
			defer svc.Close()
			dir := t.TempDir()
			clientCertificate(t, dir)
			cfg := map[string]any{
				"ca_file":   "client.pem",
				"cert_file": "client.pem",
				"key_file":  "client.key",
			}
			if name == "issuer" {
				cfg["oauth"] = serviceOAuth(svc.URL + "/token")
			}
			_, err := serviceClient(t, dir, svc, cfg).Invoke(serviceStep(svc.URL), nil, nil)
			_, ok := errors.AsType[x509.UnknownAuthorityError](err)
			assert.Equal(t, name == "service", ok)
			assert.Equal(t, name == "issuer", errors.Is(err, auth.ErrServiceToken))
			assert.Equal(t, name == "issuer", errors.Is(err, auth.ErrServiceIssuer))
			assert.Zero(t, calls.Load())
		})
	}
}

func TestServiceTransport(t *testing.T) {
	dir := t.TempDir()
	clientCertificate(t, dir)
	path := filepath.Join(dir, "config.json")
	src := `[{"url":"https://127.0.0.1","cert_file":"client.pem","key_file":"client.key"}]`
	assert.NoError(t, os.WriteFile(path, []byte(src), privateMode))
	services, err := auth.LoadServices(path)
	assert.NoError(t, err)
	tr, ok := services["https://127.0.0.1"].(*http.Transport)
	if assert.True(t, ok) {
		assert.NotNil(t, tr.Proxy)
		assert.Positive(t, tr.TLSHandshakeTimeout)
	}
}

func TestServiceConfig(t *testing.T) {
	clients, err := auth.LoadServices("")
	assert.NoError(t, err)
	assert.Empty(t, clients)
	path := filepath.Join(t.TempDir(), "config.json")
	_, err = auth.LoadServices(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
	valid := func(url string) string {
		return `{"url":"` + url + `","oauth":{"token_url":"https://idp",` +
			`"client_id":"orders","client_secret":"key"}}`
	}
	src := `[` + valid("https://Example.com:443") + `,` + valid("https://example.com:8443") + `,` +
		valid("https://Example.com:443/Orders/v1") + `,` + valid("https://example.com/orders") + `]`
	assert.NoError(t, os.WriteFile(path, []byte(src), privateMode))
	clients, err = auth.LoadServices(path)
	assert.NoError(t, err)
	assert.Len(t, clients, 4)
	assert.Contains(t, clients, "https://example.com")
	assert.Contains(t, clients, "https://example.com:8443")
	assert.Contains(t, clients, "https://example.com/Orders/v1")
	assert.Contains(t, clients, "https://example.com/orders")
	for _, src := range []string{
		`null`,
		`[] []`,
		`[{"bad":true}]`,
		`[{"url":"https://example.com"}]`,
		`[` + valid("http://example.com") + `]`,
		`[` + valid("https://example.com:443/") + `]`,
		`[` + valid("https://example.com/orders/") + `]`,
		`[` + valid("https://example.com//orders") + `]`,
		`[` + valid("https://example.com/orders/../admin") + `]`,
		`[` + valid("https://example.com/%6Frders") + `]`,
		`[` + valid("https://example.com/orders/*") + `]`,
		`[` + valid("https://example.com/{name}") + `]`,
		`[` + valid("https://example.com/orders?id=1") + `]`,
		`[` + valid("https://example.com?:443") + `]`,
		`[` + valid("https://example.com#:443") + `]`,
		`[` + valid("https://user@example.com") + `]`,
		`[` + valid("https://example.com:0") + `]`,
		`[` + valid("https://example.com:65536") + `]`,
		`[` + valid("https://example.com") + `,` + valid("https://Example.com:443") + `]`,
		`[` + valid("https://example.com") + `,` + valid("https://example.com:0443") + `]`,
		`[` + valid("https://[::1]/orders") + `,` + valid("https://[::1]:/orders") + `]`,
		`[` + valid("https://example.com/orders") + `,` + valid("https://Example.com/orders") + `]`,
		`[{"url":"https://example.com","cert_file":"a"}]`,
		`[{"url":"https://example.com","cert_file":"a","key_file":"b"}]`,
		`[{"url":"https://example.com","cert_file":"c","key_file":"k","ca_file":"missing"}]`,
		`[{"url":"https://example.com","oauth":{},"ca_file":"config.json"}]`,
		`[{"url":"https://example.com","oauth":{"token_url":"http://idp"}}]`,
	} {
		t.Run(src, func(t *testing.T) {
			assert.NoError(t, os.WriteFile(path, []byte(src), privateMode))
			_, err := auth.LoadServices(path)
			assert.ErrorIs(t, err, auth.ErrServiceConfig)
		})
	}
}

func (m messageSigner) SignMessage(
	random io.Reader, msg []byte, opts crypto.SignerOpts,
) ([]byte, error) {
	return crypto.SignMessage(m.Signer, random, msg, opts)
}

func (failedSigner) Sign(io.Reader, []byte, crypto.SignerOpts) ([]byte, error) {
	return nil, errors.New("signing failed: https://user:private@keys.example.com?token=private")
}

func serviceOAuth(endpoint string) map[string]any {
	return map[string]any{
		"token_url":     endpoint,
		"client_id":     "orders",
		"client_secret": "key",
		"scopes":        []string{"dispatch"},
	}
}

func serviceStep(origin string) *api.Step {
	return &api.Step{HTTP: &api.HTTPConfig{
		Invoke:     api.HTTPAction{Endpoint: origin + "/invoke"},
		Compensate: &api.HTTPAction{Endpoint: origin + "/undo"},
	}}
}

func serviceClient(
	t *testing.T, dir string, svc *httptest.Server, cfg map[string]any,
) builtins.Client {
	t.Helper()
	cfg["url"] = svc.URL
	services, err := auth.LoadServices(writeServices(t, dir, svc, cfg))
	assert.NoError(t, err)
	client, err := builtins.NewHTTPClientWithServices(time.Second, services)
	assert.NoError(t, err)
	return client
}

func credentialsClient(t *testing.T, svc auth.ServiceCredentials) builtins.Client {
	t.Helper()
	services, err := auth.NewServices([]auth.ServiceCredentials{svc})
	assert.NoError(t, err)
	client, err := builtins.NewHTTPClientWithServices(time.Second, services)
	assert.NoError(t, err)
	return client
}

func certificateServices(chain [][]byte, key crypto.PrivateKey) []auth.ServiceCredentials {
	return []auth.ServiceCredentials{{
		URL: "https://example.com",
		Certificate: &tls.Certificate{
			Certificate: chain,
			PrivateKey:  key,
		},
	}}
}

func externalKey(key crypto.Signer) crypto.Signer {
	return signerOnly{key}
}

func messageKey(key crypto.Signer) crypto.Signer {
	return messageSigner{Signer: key}
}

func failedKey(key crypto.Signer) crypto.Signer {
	return failedSigner{key}
}

func writeServices(t *testing.T, dir string, svc *httptest.Server, cfg map[string]any) string {
	t.Helper()
	if cfg["ca_file"] == nil {
		cfg["ca_file"] = "ca.pem"
	}
	writePEM(t, filepath.Join(dir, "ca.pem"), &pem.Block{
		Type:  "CERTIFICATE",
		Bytes: svc.Certificate().Raw,
	})
	path := filepath.Join(dir, "config.json")
	data, err := json.Marshal([]any{cfg})
	assert.NoError(t, err)
	assert.NoError(t, os.WriteFile(path, data, privateMode))
	return path
}

func openTunnel(t *testing.T, w http.ResponseWriter, addr string) {
	t.Helper()
	upstream, err := net.Dial("tcp", addr)
	if !assert.NoError(t, err) {
		return
	}
	defer func() { _ = upstream.Close() }()
	conn, _, err := http.NewResponseController(w).Hijack()
	if !assert.NoError(t, err) {
		return
	}
	defer func() { _ = conn.Close() }()
	_, err = io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
	assert.NoError(t, err)
	go func() { _, _ = io.Copy(upstream, conn) }()
	_, _ = io.Copy(conn, upstream)
}

func notify(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Error("nothing received")
		var zero T
		return zero
	}
}

func clientCertificate(t *testing.T, dir string) *x509.CertPool {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	assert.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: dir},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	assert.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	assert.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	writePEM(t, filepath.Join(dir, "client.pem"), &pem.Block{
		Type:  "CERTIFICATE",
		Bytes: der,
	})
	data, err := x509.MarshalPKCS8PrivateKey(key)
	assert.NoError(t, err)
	writePEM(t, filepath.Join(dir, "client.key"), &pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: data,
	})
	return pool
}

func clientKeyPair(t *testing.T, dir string) *tls.Certificate {
	t.Helper()
	cert, err := tls.LoadX509KeyPair(
		filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key"),
	)
	assert.NoError(t, err)
	return &cert
}

func writePEM(t *testing.T, path string, block *pem.Block) {
	t.Helper()
	assert.NoError(t, os.WriteFile(path, pem.EncodeToMemory(block), privateMode))
}
