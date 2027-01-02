package builtins

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/argyll-systems/argyll/engine"
	"github.com/argyll-systems/argyll/engine/internal/engine/scheduler"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

type (
	// Services maps trusted HTTPS URLs to authenticated transports for the paths beneath them
	Services map[string]http.RoundTripper

	httpClient struct {
		httpClient *http.Client
		services   Services
		timeout    time.Duration
	}

	redirectTransport struct{ http.RoundTripper }
)

const healthCheckTimeout = 3 * time.Second

var (
	_ Client            = (*httpClient)(nil)
	_ http.RoundTripper = redirectTransport{}
)

var (
	ErrInvalidServiceURL  = errors.New("invalid service URL")
	ErrNoServiceTransport = errors.New("service has no transport")
	ErrServiceRedirect    = errors.New("service returned an invalid redirect location")
	ErrInvalidEndpoint    = errors.New("invalid endpoint URL")
	ErrHTTPError          = errors.New("step returned HTTP error")
	ErrNoHTTPConfig       = errors.New("step has no HTTP configuration")
	ErrMissingEndpointArg = errors.New("missing endpoint argument")
	ErrEmptyEndpointArg   = errors.New("endpoint argument leaves a path segment empty")
	ErrRelativeEndpoint   = errors.New("endpoint path contains a relative segment")
	ErrInvalidOutputJSON  = errors.New("invalid output JSON")
)

var (
	endpointParamPattern = regexp.MustCompile(`\{([^{}]+)\}`)

	reservedEscapePattern = regexp.MustCompile(`(?i)%(2[1346-9a-cf]|3[abdf]|40|5[bd])`)
)

// NewHTTPClient creates a new HTTP client with the specified request timeout
func NewHTTPClient(timeout time.Duration) Client {
	return newHTTPClient(timeout, nil)
}

// NewHTTPClientWithServices creates an HTTP client that calls the supplied services through their
// authenticated transports
func NewHTTPClientWithServices(timeout time.Duration, services Services) (Client, error) {
	if err := services.validate(); err != nil {
		return nil, err
	}
	return newHTTPClient(timeout, maps.Clone(services)), nil
}

// Do sends a request through the transport whose URL most closely covers its endpoint template, or
// through the anonymous client when none does
func (s Services) Do(
	anonymous *http.Client, endpoint string, req *http.Request,
) (*http.Response, error) {
	svc := s.match(endpointParamPattern.ReplaceAllLiteralString(endpoint, "{}"))
	if svc == "" {
		client := *anonymous
		client.Transport = redirectTransport{cmp.Or(client.Transport, http.DefaultTransport)}
		resp, err := client.Do(req)
		return resp, api.WithoutURL(err)
	}
	if req.URL == nil || req.Host != req.URL.Host || !s.covers(svc, req.URL) {
		return nil, api.ErrServiceEndpoint
	}
	normalizeHost(req.URL)
	req.Host = req.URL.Host
	client := http.Client{
		Transport: redirectTransport{s[svc]},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			normalizeHost(r.URL)
			if err := api.SameOriginRedirect(r, via); err != nil {
				return err
			}
			if !s.covers(svc, r.URL) {
				return ErrServiceRedirect
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	return resp, api.WithoutURL(err)
}

// RoundTrip refuses a malformed redirect, whose location http.Client would quote in its error
func (r redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.RoundTripper.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return resp, nil
	}
	if _, err := resp.Location(); err != nil && !errors.Is(err, http.ErrNoLocation) {
		_ = resp.Body.Close()
		return nil, ErrServiceRedirect
	}
	return resp, nil
}

// Invoke sends an HTTP request to the Step's endpoint with the provided arguments and metadata,
// returning the Step's output arguments or an error
func (c *httpClient) Invoke(st *api.Step, args api.Args, meta api.Metadata) (api.Args, error) {
	if st.HTTP == nil {
		return nil, fmt.Errorf("%w: %s", ErrNoHTTPConfig, st.ID)
	}

	respBody, err := c.sendAction(sendActionArgs{
		step:    st,
		action:  &st.HTTP.Invoke,
		name:    "invoke",
		args:    args,
		meta:    meta,
		timeout: st.HTTP.Invoke.Timeout,
	})
	if err != nil {
		return nil, err
	}

	return parseResponse(st, respBody)
}

// Compensate sends selected work Attributes to the compensate endpoint
func (c *httpClient) Compensate(st *api.Step, args api.Args, meta api.Metadata) error {
	if st.HTTP == nil || st.HTTP.Compensate == nil {
		return fmt.Errorf("%w: %s", ErrNoHTTPConfig, st.ID)
	}

	_, err := c.sendAction(sendActionArgs{
		step:    st,
		action:  st.HTTP.Compensate,
		name:    "compensate",
		args:    args,
		meta:    meta,
		timeout: st.HTTP.CompensateTimeout(),
	})
	return err
}

// CheckHealth reports whether a GET of the URL succeeds, through the transport of any service that
// covers it
func (c *httpClient) CheckHealth(ctx context.Context, url string) api.HealthState {
	return checkHealth(ctx, c.services, url)
}

func (s Services) validate() error {
	for _, svc := range slices.Sorted(maps.Keys(s)) {
		u, err := api.ParseServiceURL(svc)
		if err != nil || strings.ContainsAny(u.Path, "?#") {
			return ErrInvalidServiceURL
		}
		if u.String() != svc {
			return fmt.Errorf("%w: expected %s", ErrInvalidServiceURL, u)
		}
		if s[svc] == nil {
			return fmt.Errorf("%w: %s", ErrNoServiceTransport, svc)
		}
	}
	return nil
}

func (s Services) match(endpoint string) string {
	u, err := api.ParseServiceURL(endpoint)
	if err != nil {
		return ""
	}
	svc := u.String()
	for s[svc] == nil {
		i := strings.LastIndexByte(svc, '/')
		if i < len("https://") {
			return ""
		}
		svc = svc[:i]
	}
	return svc
}

func (s Services) covers(svc string, u *url.URL) bool {
	endpoint := u.String()
	literal := reservedEscapePattern.ReplaceAllString(endpoint, "%25$1")
	return s.match(endpoint) == svc && s.match(literal) == svc && !hasRelativeSegment(u.Path)
}

type sendActionArgs struct {
	step    *api.Step
	action  *api.HTTPAction
	name    string
	args    api.Args
	meta    api.Metadata
	timeout int64
}

func (c *httpClient) sendAction(a sendActionArgs) ([]byte, error) {
	endpoint, err := resolveEndpoint(a.action.Endpoint, a.args)
	if err != nil {
		slog.Error("Failed to resolve endpoint",
			log.StepID(a.step.ID), slog.String("action", a.name), log.Error(err))
		return nil, err
	}

	method := a.action.DefaultedMethod()
	var body io.Reader
	if method != "GET" && method != "DELETE" {
		data, err := json.Marshal(a.args)
		if err != nil {
			slog.Error("Failed to marshal request",
				log.StepID(a.step.ID), slog.String("action", a.name), log.Error(err))
			return nil, err
		}
		body = bytes.NewBuffer(data)
	}

	httpReq, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		slog.Error("Failed to create request",
			log.StepID(a.step.ID), slog.String("action", a.name), log.Error(ErrInvalidEndpoint))
		return nil, ErrInvalidEndpoint
	}
	setRequestHeaders(httpReq, a.meta)

	return c.sendRequest(a.step, a.action.Endpoint, c.requestTimeout(a.timeout), httpReq)
}

func (c *httpClient) requestTimeout(timeoutMS int64) time.Duration {
	if timeoutMS > 0 {
		return time.Duration(timeoutMS) * time.Millisecond
	}
	return c.timeout
}

func (c *httpClient) sendRequest(
	st *api.Step, endpoint string, timeout time.Duration, httpReq *http.Request,
) ([]byte, error) {
	ctx, cancel := context.WithTimeout(httpReq.Context(), timeout)
	defer cancel()

	req := httpReq.Clone(ctx)

	start := scheduler.Now()
	resp, err := c.services.Do(c.httpClient, endpoint, req)
	dur := time.Since(start)
	if errors.Is(err, api.ErrServiceEndpoint) {
		return nil, err
	}

	if err != nil {
		slog.Error("HTTP request failed",
			log.StepID(st.ID), slog.Int("duration_ms", int(dur.Milliseconds())), log.Error(err))
		return nil, errors.Join(api.ErrWorkNotCompleted, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		slog.Error("Failed to read response body", log.StepID(st.ID), log.Error(err))
		return nil, errors.Join(api.ErrWorkNotCompleted, err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, httpError(resp.StatusCode, resp.Header.Get("Content-Type"), respBody)
	}

	return respBody, nil
}

func (c *httpClient) postJSON(st *api.Step, url string, v any, meta api.Metadata) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	setRequestHeaders(httpReq, meta)
	_, err = c.sendRequest(st, url, c.timeout, httpReq)
	return err
}

func newHTTPClient(timeout time.Duration, services Services) *httpClient {
	return &httpClient{
		services: services,
		httpClient: &http.Client{
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				callback := via[0].Header.Get(api.HeaderWebhookURL) != ""
				if callback || len(via) >= api.MaxHTTPRedirects {
					return api.SameOriginRedirect(r, via)
				}
				return nil
			},
		},
		timeout: timeout,
	}
}

func checkHealth(ctx context.Context, services Services, url string) api.HealthState {
	ctx, cancel := context.WithTimeout(ctx, healthCheckTimeout)
	defer cancel()
	code, err := fetchHealth(ctx, services, url)
	if err != nil {
		slog.Error("Health check failed", log.Error(err))
		return api.HealthState{
			Status: api.HealthUnhealthy,
			Error:  err.Error(),
		}
	}
	if code < http.StatusBadRequest {
		return api.HealthState{Status: api.HealthHealthy}
	}
	status := strings.TrimSpace(fmt.Sprintf("%d %s", code, http.StatusText(code)))
	slog.Error("Health check failed", log.Status(status))
	return api.HealthState{
		Status: api.HealthUnhealthy,
		Error:  "HTTP " + status,
	}
}

func fetchHealth(ctx context.Context, services Services, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, ErrInvalidEndpoint
	}
	resp, err := services.Do(http.DefaultClient, url, req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func setRequestHeaders(httpReq *http.Request, meta api.Metadata) {
	httpReq.Header.Set("Accept", api.JSONContentType)
	httpReq.Header.Set("User-Agent", engine.UserAgent)
	api.SetMetadataHeaders(httpReq.Header, meta)
	if httpReq.Body != nil {
		httpReq.Header.Set("Content-Type", api.JSONContentType)
	}
}

func resolveEndpoint(endpoint string, args api.Args) (string, error) {
	var buf bytes.Buffer
	last := 0
	escape := url.PathEscape
	for _, match := range endpointParamPattern.FindAllStringSubmatchIndex(endpoint, -1) {
		start := match[0]
		end := match[1]
		nameStart := match[2]
		nameEnd := match[3]
		name := api.Name(endpoint[nameStart:nameEnd])
		value, ok := args[name]
		if !ok {
			return "", fmt.Errorf("%w: %s", ErrMissingEndpointArg, name)
		}
		buf.WriteString(endpoint[last:start])
		if strings.Contains(endpoint[last:start], "?") {
			escape = url.QueryEscape
		}
		buf.WriteString(escape(endpointValue(value)))
		last = end
	}
	buf.WriteString(endpoint[last:])
	res := buf.String()
	return res, checkEndpointPath(checkEndpointPathArgs{
		endpoint: endpoint,
		resolved: res,
	})
}

type checkEndpointPathArgs struct {
	endpoint string
	resolved string
}

func checkEndpointPath(a checkEndpointPathArgs) error {
	named := splitEndpointPath(endpointParamPattern.ReplaceAllLiteralString(a.endpoint, "x"))
	for i, seg := range splitEndpointPath(a.resolved) {
		text, err := url.PathUnescape(seg)
		if err != nil {
			return err
		}
		if seg != named[i] && strings.Trim(text, "/") == "" {
			return ErrEmptyEndpointArg
		}
		if hasRelativeSegment(text) {
			return ErrRelativeEndpoint
		}
	}
	return nil
}

func normalizeHost(u *url.URL) {
	if res, err := api.ParseServiceURL(u.String()); err == nil {
		u.Host = res.Host
	}
}

func hasRelativeSegment(path string) bool {
	segs := strings.Split(path, "/")
	return slices.Contains(segs, ".") || slices.Contains(segs, "..")
}

func splitEndpointPath(endpoint string) []string {
	path, _, _ := strings.Cut(endpoint, "?")
	path, _, _ = strings.Cut(path, "#")
	return strings.Split(path, "/")
}

func endpointValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}

	data, err := json.Marshal(value)
	if err == nil {
		return string(data)
	}

	return fmt.Sprint(value)
}

func parseResponse(st *api.Step, respBody []byte) (api.Args, error) {
	if len(bytes.TrimSpace(respBody)) == 0 {
		return nil, nil
	}

	var outputs api.Args
	if err := json.Unmarshal(respBody, &outputs); err != nil {
		slog.Error("Failed to unmarshal response",
			log.StepID(st.ID), log.Error(ErrInvalidOutputJSON))
		return nil, ErrInvalidOutputJSON
	}

	return outputs, nil
}

func httpError(status int, contentType string, body []byte) error {
	problem := problemFromBody(contentType, body)
	err := httpStatusError(status, problem)
	if policy.RetryableHTTPStatus(status) {
		return errors.Join(api.ErrWorkNotCompleted, err)
	}
	return err
}

func httpStatusError(status int, problem *api.ProblemDetails) error {
	if problem != nil && problem.Error() != "" {
		return fmt.Errorf("%w: status %d: %s", ErrHTTPError, status, problem)
	}
	return fmt.Errorf("%w: status %d", ErrHTTPError, status)
}

func problemFromBody(contentType string, body []byte) *api.ProblemDetails {
	if !api.IsProblemJSON(contentType) {
		return nil
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	var problem api.ProblemDetails
	if err := json.Unmarshal(body, &problem); err != nil {
		return nil
	}
	if problem.Type == "" && problem.Title == "" && problem.Detail == "" {
		return nil
	}
	return &problem
}
