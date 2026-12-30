package auth

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	service struct {
		URL      string            `json:"url"`
		CAFile   string            `json:"ca_file"`
		CertFile string            `json:"cert_file"`
		KeyFile  string            `json:"key_file"`
		OAuth    *credentials      `json:"oauth"`
		Headers  map[string]string `json:"headers"`
	}

	credentials struct {
		TokenURL     string   `json:"token_url"`
		ClientID     string   `json:"client_id"`
		ClientSecret string   `json:"client_secret"`
		Scopes       []string `json:"scopes"`
	}

	serviceTransport struct {
		base        *http.Transport
		issuer      *http.Client
		credentials *clientcredentials.Config
		refresh     chan struct{}
		token       atomic.Pointer[oauth2.Token]
	}

	headerTransport struct {
		http.RoundTripper
		headers map[string]string
	}
)

const (
	serviceDialTimeout      = 30 * time.Second
	serviceHandshakeTimeout = 10 * time.Second
	serviceIdleTimeout      = 90 * time.Second
)

var (
	_ http.RoundTripper = (*serviceTransport)(nil)
	_ http.RoundTripper = (*headerTransport)(nil)

	ErrServiceConfig   = errors.New("invalid service authentication configuration")
	ErrServiceCA       = errors.New("no certificates in ca_file")
	ErrServiceIdentity = errors.New("expected OAuth, headers or a certificate and key pair")
	ErrServiceHeader   = errors.New("header name or value not allowed")
	ErrServiceOAuth    = errors.New("expected HTTPS token URL, client ID and client secret")
	ErrServiceProxy    = errors.New("client certificate not allowed with an HTTPS proxy")
	ErrServiceToken    = errors.New("could not obtain service token")
	ErrServiceIssuer   = errors.New("token endpoint certificate not trusted")
	ErrServiceLookup   = errors.New("token endpoint or proxy host not resolved")
	ErrProxyAddress    = errors.New("invalid HTTPS_PROXY address")

	tokenErrorCodes = util.SetOf(
		"invalid_request", "invalid_client", "invalid_grant", "unauthorized_client",
		"unsupported_grant_type", "invalid_scope",
	)

	headerNamePattern = regexp.MustCompile("^[\\w!#$%&'*+.^`|~-]+$")

	reservedHeaders = util.SetOf(
		"Accept", "Accept-Encoding", "Connection", "Content-Encoding", "Content-Length",
		"Content-Type", "Expect", "Host", "Keep-Alive", "Proxy-Authorization", "Proxy-Connection",
		"Range", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "User-Agent",
	)
)

// LoadServices builds a separate transport for each trusted service URL. An empty path disables
// authenticated service dispatch
func LoadServices(path string) (map[string]http.RoundTripper, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var services []service
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&services) != nil || services == nil || dec.Decode(new(any)) != io.EOF {
		return nil, ErrServiceConfig
	}
	if err := checkProxyAddress(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrServiceConfig, err)
	}
	res := make(map[string]http.RoundTripper, len(services))
	dir := filepath.Dir(path)
	for i := range services {
		svc := &services[i]
		err := svc.normalizeURL()
		if _, ok := res[svc.URL]; err != nil || ok {
			return nil, fmt.Errorf("%w: url at index %d", ErrServiceConfig, i)
		}
		tr, err := svc.newTransport(dir)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrServiceConfig, svc.URL, err)
		}
		res[svc.URL] = tr
	}
	return res, nil
}

// RoundTrip sends a service request with a bearer token obtained within the request deadline
func (s *serviceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := s.fetchToken(req.Context())
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	r := req.Clone(req.Context())
	token.SetAuthHeader(r)
	resp, err := s.base.RoundTrip(r)
	if err == nil && resp.StatusCode == http.StatusUnauthorized {
		s.token.CompareAndSwap(token, nil)
	}
	return resp, err
}

// RoundTrip sends a service request with the configured headers
func (h *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	for name, value := range h.headers {
		r.Header.Set(name, value)
	}
	return h.RoundTripper.RoundTrip(r)
}

// A health probe or Work Item can time out while another request refreshes the shared token
func (s *serviceTransport) fetchToken(ctx context.Context) (*oauth2.Token, error) {
	select {
	case s.refresh <- struct{}{}:
		defer func() { <-s.refresh }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if token := s.token.Load(); token.Valid() {
		return token, nil
	}
	token, err := s.credentials.Token(context.WithValue(ctx, oauth2.HTTPClient, s.issuer))
	if err != nil {
		return nil, tokenError(errors.Join(ctx.Err(), err))
	}
	s.token.Store(token)
	return token, nil
}

func (s *service) normalizeURL() error {
	res, err := api.ParseServiceURL(s.URL)
	if err != nil {
		return err
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Path != res.Path || strings.ContainsAny(s.URL, "?#%{}*") {
		return api.ErrServiceEndpoint
	}
	s.URL = res.String()
	return nil
}

func (s *service) newTransport(dir string) (http.RoundTripper, error) {
	cfg, err := s.loadTLSConfig(dir)
	if err != nil {
		return nil, err
	}
	if err := s.checkProxy(); err != nil {
		return nil, err
	}
	headers, err := s.parseHeaders()
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: serviceDialTimeout}).DialContext,
		TLSClientConfig:     cfg,
		TLSHandshakeTimeout: serviceHandshakeTimeout,
		IdleConnTimeout:     serviceIdleTimeout,
		ForceAttemptHTTP2:   true,
	}
	var res http.RoundTripper = tr
	if s.OAuth != nil {
		res, err = s.OAuth.newTransport(tr)
	}
	if err != nil || len(headers) == 0 {
		return res, err
	}
	return &headerTransport{
		RoundTripper: res,
		headers:      headers,
	}, nil
}

func (s *service) parseHeaders() (map[string]string, error) {
	res := make(map[string]string, len(s.Headers))
	for name, value := range s.Headers {
		key := http.CanonicalHeaderKey(name)
		if !headerNamePattern.MatchString(name) || res[key] != "" ||
			reservedHeaders.Contains(key) || strings.HasPrefix(key, "Argyll-") ||
			s.OAuth != nil && key == "Authorization" {
			return nil, ErrServiceHeader
		}
		if value == "" || strings.Trim(value, " ") != value ||
			strings.ContainsFunc(value, unicode.IsControl) {
			return nil, ErrServiceHeader
		}
		res[key] = value
	}
	return res, nil
}

func (s *service) loadTLSConfig(dir string) (*tls.Config, error) {
	if (s.CertFile == "") != (s.KeyFile == "") ||
		s.CertFile == "" && s.OAuth == nil && len(s.Headers) == 0 {
		return nil, ErrServiceIdentity
	}
	path := func(name string) string {
		if name == "" || filepath.IsAbs(name) {
			return name
		}
		return filepath.Join(dir, name)
	}
	roots, err := loadRoots(path(s.CAFile))
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
	}
	if s.CertFile == "" {
		return cfg, nil
	}
	cert, err := tls.LoadX509KeyPair(path(s.CertFile), path(s.KeyFile))
	if err != nil {
		return nil, err
	}
	cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return &cert, nil
	}
	return cfg, nil
}

// An HTTPS proxy can request the certificate in its own handshake before the service does
func (s *service) checkProxy() error {
	if s.CertFile == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, s.URL, nil)
	if err != nil {
		return err
	}
	proxy, err := http.ProxyFromEnvironment(req)
	if err != nil || proxy != nil && proxy.Scheme == "https" {
		return ErrServiceProxy
	}
	return nil
}

func (c *credentials) newTransport(base *http.Transport) (http.RoundTripper, error) {
	_, err := api.ParseServiceURL(c.TokenURL)
	if err != nil || c.ClientID == "" || c.ClientSecret == "" {
		return nil, ErrServiceOAuth
	}
	tr := base.Clone()
	tr.TLSClientConfig.GetClientCertificate = nil
	client := &http.Client{
		Transport:     tr,
		Timeout:       defaultTokenTimeout,
		CheckRedirect: api.SameOriginRedirect,
	}
	cfg := &clientcredentials.Config{
		TokenURL:     c.TokenURL,
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		Scopes:       c.Scopes,
	}
	return &serviceTransport{
		base:        base,
		issuer:      client,
		credentials: cfg,
		refresh:     make(chan struct{}, 1),
	}, nil
}

// Go ignores a malformed proxy address and connects directly
func checkProxyAddress() error {
	addr := cmp.Or(os.Getenv("HTTPS_PROXY"), os.Getenv("https_proxy"))
	if addr == "" {
		return nil
	}
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	if u, err := url.Parse(addr); err != nil || u.Hostname() == "" {
		return ErrProxyAddress
	}
	return nil
}

// tokenError reports only fixed text, since OAuth, redirect and certificate errors can quote what
// the token endpoint sent
func tokenError(err error) error {
	for _, cause := range []error{
		context.Canceled, context.DeadlineExceeded, api.ErrCrossOriginRedirect,
		api.ErrTooManyRedirects,
	} {
		if errors.Is(err, cause) {
			return fmt.Errorf("%w: %w", ErrServiceToken, cause)
		}
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return fmt.Errorf("%w: %w", ErrServiceToken, ErrServiceIssuer)
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return fmt.Errorf("%w: %w", ErrServiceToken, ErrServiceLookup)
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return fmt.Errorf("%w: %w", ErrServiceToken, errno)
	}
	re, ok := errors.AsType[*oauth2.RetrieveError](err)
	if !ok {
		return ErrServiceToken
	}
	if tokenErrorCodes.Contains(re.ErrorCode) {
		return fmt.Errorf("%w: status %d %s", ErrServiceToken, re.Response.StatusCode, re.ErrorCode)
	}
	return fmt.Errorf("%w: status %d", ErrServiceToken, re.Response.StatusCode)
}

func loadRoots(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, ErrServiceCA
	}
	return roots, nil
}
