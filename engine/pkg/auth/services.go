package auth

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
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
	"slices"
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
	// ServiceCredentials authenticates calls to an HTTPS URL and the paths beneath it
	ServiceCredentials struct {
		URL         string             `json:"url"`
		OAuth       *ClientCredentials `json:"oauth"`
		Headers     map[string]string  `json:"headers"`
		Certificate *tls.Certificate   `json:"-"`
		RootCAs     *x509.CertPool     `json:"-"`
	}

	// ClientCredentials identifies an OAuth client to the token endpoint that issues its tokens
	ClientCredentials struct {
		TokenURL     string   `json:"token_url"`
		ClientID     string   `json:"client_id"`
		ClientSecret string   `json:"client_secret"`
		Scopes       []string `json:"scopes"`
	}

	serviceEntry struct {
		ServiceCredentials
		CAFile   string `json:"ca_file"`
		CertFile string `json:"cert_file"`
		KeyFile  string `json:"key_file"`
	}

	oauthTransport struct {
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

	certificateSigner struct {
		crypto.Signer
		public crypto.PublicKey
	}
)

const (
	serviceDialTimeout      = 30 * time.Second
	serviceHandshakeTimeout = 10 * time.Second
	serviceIdleTimeout      = 90 * time.Second
)

var (
	_ http.RoundTripper    = (*oauthTransport)(nil)
	_ http.RoundTripper    = (*headerTransport)(nil)
	_ crypto.MessageSigner = certificateSigner{}

	ErrServiceConfig   = errors.New("invalid service authentication configuration")
	ErrServiceCA       = errors.New("no certificates in ca_file")
	ErrServiceIdentity = errors.New("expected OAuth, headers or a certificate and key pair")
	ErrServiceHeader   = errors.New("header name or value not allowed")
	ErrServiceOAuth    = errors.New("expected HTTPS token URL, client ID and client secret")
	ErrServiceProxy    = errors.New("client certificate not allowed with an HTTPS proxy")
	ErrServiceSigning  = errors.New("could not sign with client certificate key")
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

// NewServices builds a separate transport for each service, keyed by its normalized URL. Private
// keys, CA certificates and CA constraints stay shared, so keep them unchanged and safe for
// concurrent use. Constraint errors reach logs and Flow state
func NewServices(services []ServiceCredentials) (map[string]http.RoundTripper, error) {
	if err := checkProxyAddress(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrServiceConfig, err)
	}
	res := make(map[string]http.RoundTripper, len(services))
	for i, svc := range services {
		err := svc.normalizeURL()
		if _, ok := res[svc.URL]; err != nil || ok {
			return nil, fmt.Errorf("%w: url at index %d", ErrServiceConfig, i)
		}
		tr, err := svc.newTransport()
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrServiceConfig, svc.URL, err)
		}
		res[svc.URL] = tr
	}
	return res, nil
}

// LoadServices builds the transports for the services in a credentials file. An empty path disables
// authenticated service dispatch
func LoadServices(path string) (map[string]http.RoundTripper, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []serviceEntry
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&entries) != nil || entries == nil || dec.Decode(new(any)) != io.EOF {
		return nil, ErrServiceConfig
	}
	services := make([]ServiceCredentials, len(entries))
	dir := filepath.Dir(path)
	for i := range entries {
		e := &entries[i]
		if err := e.loadFiles(dir); err != nil {
			return nil, fmt.Errorf("%w: files at index %d: %w", ErrServiceConfig, i, err)
		}
		services[i] = e.ServiceCredentials
	}
	return NewServices(services)
}

// RoundTrip sends a service request with a bearer token obtained within the request deadline
func (o *oauthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := o.fetchToken(req.Context())
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	r := req.Clone(req.Context())
	token.SetAuthHeader(r)
	resp, err := o.base.RoundTrip(r)
	if err == nil && resp.StatusCode == http.StatusUnauthorized {
		o.token.CompareAndSwap(token, nil)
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

// Public returns the certificate's public key, since a malformed private key panics when asked
func (c certificateSigner) Public() crypto.PublicKey {
	return c.public
}

// Sign signs a digest, reporting any error or panic from the key as ErrServiceSigning
func (c certificateSigner) Sign(
	random io.Reader, digest []byte, opts crypto.SignerOpts,
) (sig []byte, err error) {
	defer maskSigningError(&err)
	return c.Signer.Sign(random, digest, opts)
}

// SignMessage signs a message, reporting any error or panic from the key as ErrServiceSigning
func (c certificateSigner) SignMessage(
	random io.Reader, msg []byte, opts crypto.SignerOpts,
) (sig []byte, err error) {
	defer maskSigningError(&err)
	return crypto.SignMessage(c.Signer, random, msg, opts)
}

// A health probe or Work Item can time out while another request refreshes the shared token
func (o *oauthTransport) fetchToken(ctx context.Context) (*oauth2.Token, error) {
	select {
	case o.refresh <- struct{}{}:
		defer func() { <-o.refresh }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if token := o.token.Load(); token.Valid() {
		return token, nil
	}
	token, err := o.credentials.Token(context.WithValue(ctx, oauth2.HTTPClient, o.issuer))
	if err != nil {
		return nil, tokenError(errors.Join(ctx.Err(), err))
	}
	o.token.Store(token)
	return token, nil
}

func (s *serviceEntry) loadFiles(dir string) error {
	path := func(name string) string {
		if name == "" || filepath.IsAbs(name) {
			return name
		}
		return filepath.Join(dir, name)
	}
	roots, err := loadRoots(path(s.CAFile))
	if err != nil {
		return err
	}
	s.RootCAs = roots
	if s.CertFile == "" && s.KeyFile == "" {
		return nil
	}
	if s.CertFile == "" || s.KeyFile == "" {
		return ErrServiceIdentity
	}
	cert, err := tls.LoadX509KeyPair(path(s.CertFile), path(s.KeyFile))
	if err != nil {
		return err
	}
	s.Certificate = &cert
	return nil
}

func (s *ServiceCredentials) normalizeURL() error {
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

func (s *ServiceCredentials) newTransport() (http.RoundTripper, error) {
	cfg, err := s.newTLSConfig()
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

func (s *ServiceCredentials) parseHeaders() (map[string]string, error) {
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

func (s *ServiceCredentials) newTLSConfig() (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if s.RootCAs != nil {
		cfg.RootCAs = s.RootCAs.Clone()
	}
	if s.Certificate == nil {
		if s.OAuth == nil && len(s.Headers) == 0 {
			return nil, ErrServiceIdentity
		}
		return cfg, nil
	}
	cert, err := copyCertificate(s.Certificate)
	if err != nil {
		return nil, err
	}
	cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return cert, nil
	}
	return cfg, nil
}

// An HTTPS proxy can request the certificate in its own handshake before the service does
func (s *ServiceCredentials) checkProxy() error {
	if s.Certificate == nil {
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

func (c *ClientCredentials) newTransport(base *http.Transport) (http.RoundTripper, error) {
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
		Scopes:       slices.Clone(c.Scopes),
	}
	return &oauthTransport{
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

func maskSigningError(err *error) {
	if recover() != nil || *err != nil {
		*err = ErrServiceSigning
	}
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

func copyCertificate(src *tls.Certificate) (*tls.Certificate, error) {
	key, ok := src.PrivateKey.(crypto.Signer)
	if !ok || len(src.Certificate) == 0 {
		return nil, ErrServiceIdentity
	}
	chain := copyBytes(src.Certificate)
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil {
		return nil, err
	}
	signer := certificateSigner{
		Signer: key,
		public: leaf.PublicKey,
	}
	return &tls.Certificate{
		Certificate:                  chain,
		PrivateKey:                   signer,
		SupportedSignatureAlgorithms: slices.Clone(src.SupportedSignatureAlgorithms),
		OCSPStaple:                   bytes.Clone(src.OCSPStaple),
		SignedCertificateTimestamps:  copyBytes(src.SignedCertificateTimestamps),
	}, nil
}

func copyBytes(src [][]byte) [][]byte {
	res := make([][]byte, len(src))
	for i, b := range src {
		res[i] = bytes.Clone(b)
	}
	return res
}
