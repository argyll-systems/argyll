package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// authorizationKey holds the Authorization header of the MCP request being served
	authorizationKey struct{}

	httpMethod string
)

var (
	ErrHTTPStatus        = errors.New("http request failed")
	ErrEmptyResponseBody = errors.New("empty response body")
)

func (s *Server) httpGet(ctx context.Context, path string) (any, error) {
	return s.httpRequest(ctx, http.MethodGet, path, nil)
}

func (s *Server) httpPost(ctx context.Context, path string, payload any) (any, error) {
	return s.httpRequest(ctx, http.MethodPost, path, payload)
}

func (s *Server) httpPut(ctx context.Context, path string, payload any) (any, error) {
	return s.httpRequest(ctx, http.MethodPut, path, payload)
}

func (s *Server) httpDelete(ctx context.Context, path string) (any, error) {
	return s.httpRequest(ctx, http.MethodDelete, path, nil)
}

func (s *Server) httpRequest(
	ctx context.Context, method httpMethod, path string, payload any,
) (any, error) {
	data, err := s.httpData(ctx, method, path, payload)
	if err != nil {
		return nil, err
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

// httpData forwards the caller's Authorization when present
func (s *Server) httpData(
	ctx context.Context, method httpMethod, path string, payload any,
) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, string(method), s.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", api.JSONContentType)
	}
	if header, ok := ctx.Value(authorizationKey{}).(string); ok && header != "" {
		req.Header.Set("Authorization", header)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("%w: %s", ErrHTTPStatus, string(data))
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, ErrEmptyResponseBody
	}
	return data, nil
}

func readEngine[T any](ctx context.Context, s *Server, path string) (*T, error) {
	data, err := s.httpData(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return &v, nil
}
