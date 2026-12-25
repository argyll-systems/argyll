package argyll_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	argyll "github.com/argyll-systems/argyll/sdk/go"
)

func TestHTTPError(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return nil, argyll.NewHTTPError(http.StatusTeapot, "teapot")
	}

	stepURL := startStepServer(t, startStepServerArgs{
		engineURL: engineServer.URL,
		stepName:  "test-step",
		stepID:    "test-step",
		invoke:    invoke,
	})

	body, err := json.Marshal(api.Args{"foo": "bar"})
	assert.NoError(t, err)

	resp, err := http.Post(stepURL, api.JSONContentType, bytes.NewBuffer(body))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusTeapot, resp.StatusCode)
}

func TestStepRequests(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return api.Args{}, nil
	}

	stepURL := startStepServer(t, startStepServerArgs{
		engineURL: engineServer.URL,
		stepName:  "bad-step",
		stepID:    "bad-step",
		invoke:    invoke,
	})

	resp, err := http.Get(stepURL)
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)

	resp, err = http.Post(stepURL, api.JSONContentType, bytes.NewBufferString("{"))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestInvokeHandlerPlainError(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return nil, assert.AnError
	}

	stepURL := startStepServer(t, startStepServerArgs{
		engineURL: engineServer.URL,
		stepName:  "error-step",
		stepID:    "error-step",
		invoke:    invoke,
	})

	body, err := json.Marshal(api.Args{})
	assert.NoError(t, err)

	resp, err := http.Post(stepURL, api.JSONContentType, bytes.NewBuffer(body))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
}

func TestPanic(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		panic("boom")
	}

	stepURL := startStepServer(t, startStepServerArgs{
		engineURL: engineServer.URL,
		stepName:  "panic-step",
		stepID:    "panic-step",
		invoke:    invoke,
	})

	body, err := json.Marshal(api.Args{})
	assert.NoError(t, err)

	resp, err := http.Post(stepURL, api.JSONContentType, bytes.NewBuffer(body))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)

	var problem api.ProblemDetails
	assert.NoError(t, json.NewDecoder(resp.Body).Decode(&problem))
	assert.Contains(t, problem.Detail, argyll.ErrHandlerPanic.Error())
}

func TestStartConflict(t *testing.T) {
	var postCount int
	var putCount int

	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/engine/steps" && r.Method == http.MethodPost:
				postCount++
				w.WriteHeader(http.StatusConflict)
			case r.URL.Path == "/engine/steps/test-step" &&
				r.Method == http.MethodPut:
				putCount++
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return api.Args{}, nil
	}

	_ = startStepServer(t, startStepServerArgs{
		engineURL: engineServer.URL,
		stepName:  "test-step",
		stepID:    "test-step",
		invoke:    invoke,
	})

	assert.Equal(t, 1, postCount)
	assert.Equal(t, 1, putCount)
}

func TestHTTPErrorMessage(t *testing.T) {
	err := argyll.NewHTTPError(418, "I'm a teapot")
	assert.Equal(t, "HTTP 418: I'm a teapot", err.Error())

	conflict := argyll.Conflict("order %d already exists", 42)
	assert.Equal(t, http.StatusConflict, conflict.StatusCode)
	assert.Equal(t, "order 42 already exists", conflict.Message)
	assert.Equal(t, http.StatusBadRequest, argyll.BadRequest("invalid").StatusCode)
	assert.Equal(t, http.StatusBadGateway, argyll.BadGateway("upstream failed").StatusCode)
	assert.Equal(t, http.StatusInternalServerError, argyll.InternalServerError("failed").StatusCode)
	assert.Equal(t, http.StatusServiceUnavailable,
		argyll.ServiceUnavailable("try again").StatusCode)
}

func TestCompensateSuccess(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	var gotArgs api.Args
	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return api.Args{}, nil
	}
	compensate := func(_ argyll.StepContext, args api.Args) error {
		gotArgs = args
		return nil
	}

	stepURL := startCompensatingServer(t, startCompensatingServerArgs{
		engineURL:  engineServer.URL,
		stepName:   "comp-step",
		stepID:     "comp-step",
		invoke:     invoke,
		compensate: compensate,
	})

	reservation := map[string]any{
		"reservation_id": "res-1",
		"product_id":     "prod-1",
	}
	order := map[string]any{"id": "order-1"}
	body, err := json.Marshal(api.Args{
		"order":       order,
		"reservation": reservation,
	})
	assert.NoError(t, err)

	resp, err := http.Post(stepURL+"/compensate", api.JSONContentType, bytes.NewBuffer(body))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t,
		api.Args{
			"order":       order,
			"reservation": reservation,
		}, gotArgs)
}

func TestCompensateRequests(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return api.Args{}, nil
	}
	compensate := func(_ argyll.StepContext, _ api.Args) error {
		return nil
	}

	stepURL := startCompensatingServer(t, startCompensatingServerArgs{
		engineURL:  engineServer.URL,
		stepName:   "comp-bad",
		stepID:     "comp-bad",
		invoke:     invoke,
		compensate: compensate,
	})

	resp, err := http.Get(stepURL + "/compensate")
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)

	resp, err = http.Post(stepURL+"/compensate", api.JSONContentType, bytes.NewBufferString("{"))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestCompensateErrors(t *testing.T) {
	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return api.Args{}, nil
	}

	cases := []struct {
		name   string
		err    error
		status int
	}{
		{name: "http-error", err: argyll.Conflict("conflict"), status: http.StatusConflict},
		{name: "plain-error", err: assert.AnError, status: http.StatusInternalServerError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engineServer := newHTTPTestServer(t, http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/engine/steps" &&
						r.Method == http.MethodPost {
						w.WriteHeader(http.StatusCreated)
						return
					}
					w.WriteHeader(http.StatusNotFound)
				},
			))

			compensate := func(_ argyll.StepContext, _ api.Args) error {
				return tc.err
			}

			id := "comp-" + tc.name
			stepURL := startCompensatingServer(t,
				startCompensatingServerArgs{
					engineURL:  engineServer.URL,
					stepName:   api.Name(id),
					stepID:     api.StepID(id),
					invoke:     invoke,
					compensate: compensate,
				})

			body, err := json.Marshal(api.Args{})
			assert.NoError(t, err)

			resp, err := http.Post(
				stepURL+"/compensate", api.JSONContentType, bytes.NewBuffer(body),
			)
			assert.NoError(t, err)
			defer func() { _ = resp.Body.Close() }()
			assert.Equal(t, tc.status, resp.StatusCode)
		})
	}
}

func TestCompensatePanic(t *testing.T) {
	engineServer := newHTTPTestServer(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/engine/steps" && r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		},
	))

	invoke := func(_ argyll.StepContext, _ api.Args) (api.Args, error) {
		return api.Args{}, nil
	}
	compensate := func(_ argyll.StepContext, _ api.Args) error {
		panic("comp boom")
	}

	stepURL := startCompensatingServer(t, startCompensatingServerArgs{
		engineURL:  engineServer.URL,
		stepName:   "comp-panic",
		stepID:     "comp-panic",
		invoke:     invoke,
		compensate: compensate,
	})

	body, err := json.Marshal(api.Args{})
	assert.NoError(t, err)

	resp, err := http.Post(stepURL+"/compensate", api.JSONContentType, bytes.NewBuffer(body))
	assert.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)

	var problem api.ProblemDetails
	assert.NoError(t, json.NewDecoder(resp.Body).Decode(&problem))
	assert.Contains(t, problem.Detail, argyll.ErrHandlerPanic.Error())
}

func TestRejectedSuccess(t *testing.T) {
	order := map[string]any{"id": "order-1"}
	cases := []struct {
		name    string
		status  int
		mode    api.ActionMode
		compErr error
		calls   int
		want    []error
	}{
		{
			name:   "accepted",
			status: http.StatusOK,
		},
		{
			name:   "undelivered",
			status: http.StatusInternalServerError,
			want:   []error{argyll.ErrWebhookError},
		},
		{
			name:   "rejected",
			status: http.StatusConflict,
			calls:  1,
			want:   []error{argyll.ErrResultRejected, argyll.ErrWebhookError},
		},
		{
			name:    "compensate-fails",
			status:  http.StatusConflict,
			compErr: assert.AnError,
			calls:   1,
			want:    []error{argyll.ErrResultRejected, argyll.ErrCompensateRejected},
		},
		{
			name:   "async-compensate",
			status: http.StatusConflict,
			mode:   api.ActionModeAsync,
			want:   []error{argyll.ErrResultRejected},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engineServer := newHTTPTestServer(t, http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/engine/steps" {
						w.WriteHeader(http.StatusCreated)
						return
					}
					w.WriteHeader(tc.status)
				},
			))

			returned := make(chan struct{})
			result := make(chan error, 1)
			invoke := func(ctx argyll.StepContext, args api.Args) (api.Args, error) {
				ac, err := argyll.NewAsyncContext(ctx)
				if err != nil {
					return nil, err
				}
				go func() {
					<-returned
					result <- ac.Success(api.Args{
						"reservation": map[string]int{"count": 2},
						"other":       "unselected",
					})
				}()
				delete(args, "order")
				return api.Args{}, nil
			}
			calls := 0
			compensate := func(ctx argyll.StepContext, args api.Args) error {
				calls++
				assert.NoError(t, ctx.Err())
				assert.Equal(t, api.FlowID("flow-1"), ctx.FlowID())
				token, _ := ctx.Metadata().GetString[api.Token](api.MetaWorkToken)
				assert.Equal(t, api.Token("token-1"), token)
				assert.NotContains(t, ctx.Metadata(), api.MetaWebhookURL)
				assert.Equal(t, api.Args{
					"order":       order,
					"reservation": map[string]any{"count": float64(2)},
				}, args)
				return tc.compErr
			}

			id := "rejected-" + tc.name
			stepURL := startCompensatingServer(t, startCompensatingServerArgs{
				engineURL:  engineServer.URL,
				stepName:   api.Name(id),
				stepID:     api.StepID(id),
				invoke:     invoke,
				compensate: compensate,
				mode:       tc.mode,
			})

			body, err := json.Marshal(api.Args{
				"order": order,
				"flow":  "flow-1",
			})
			assert.NoError(t, err)
			req, err := http.NewRequest(http.MethodPost, stepURL, bytes.NewBuffer(body))
			assert.NoError(t, err)
			req.Header.Set(api.HeaderFlowID, "flow-1")
			req.Header.Set(api.HeaderWorkToken, "token-1")
			req.Header.Set(api.HeaderWebhookURL, engineServer.URL+"/callback")
			resp, err := http.DefaultClient.Do(req)
			assert.NoError(t, err)
			_ = resp.Body.Close()
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			close(returned)

			err = <-result
			if len(tc.want) == 0 {
				assert.NoError(t, err)
			}
			for _, want := range tc.want {
				assert.ErrorIs(t, err, want)
			}
			assert.Equal(t, tc.calls, calls)
		})
	}
}

func getFreePort(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", ":0")
	assert.NoError(t, err)
	defer func() { _ = l.Close() }()

	_, port, err := net.SplitHostPort(l.Addr().String())
	assert.NoError(t, err)
	return port
}

type startStepServerArgs struct {
	engineURL string
	stepName  api.Name
	stepID    api.StepID
	invoke    argyll.InvokeHandler
}

func startStepServer(t *testing.T, args startStepServerArgs) string {
	t.Helper()

	http.DefaultServeMux = http.NewServeMux()

	port := getFreePort(t)
	host := "localhost"

	_ = os.Setenv("STEP_PORT", port)
	_ = os.Setenv("STEP_HOSTNAME", host)
	t.Cleanup(func() {
		_ = os.Unsetenv("STEP_PORT")
		_ = os.Unsetenv("STEP_HOSTNAME")
	})

	client := argyll.NewClient(args.engineURL, time.Second)
	go func() {
		_ = client.NewStep().
			WithName(args.stepName).
			WithID(string(args.stepID)).
			WithSyncInvoke().
			Start(args.invoke)
	}()

	healthURL := fmt.Sprintf("http://%s:%s/health", host, port)
	assert.Eventually(t, func() bool {
		resp, err := http.Get(healthURL)
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode == http.StatusOK
	}, time.Second, 20*time.Millisecond)

	return fmt.Sprintf("http://%s:%s/%s", host, port, args.stepID)
}

type startCompensatingServerArgs struct {
	engineURL  string
	stepName   api.Name
	stepID     api.StepID
	invoke     argyll.InvokeHandler
	compensate argyll.CompensateHandler
	mode       api.ActionMode
}

func startCompensatingServer(t *testing.T, args startCompensatingServerArgs) string {
	t.Helper()

	http.DefaultServeMux = http.NewServeMux()

	port := getFreePort(t)
	host := "localhost"

	_ = os.Setenv("STEP_PORT", port)
	_ = os.Setenv("STEP_HOSTNAME", host)
	t.Cleanup(func() {
		_ = os.Unsetenv("STEP_PORT")
		_ = os.Unsetenv("STEP_HOSTNAME")
	})

	client := argyll.NewClient(args.engineURL, time.Second)
	go func() {
		_ = client.NewStep().
			WithName(args.stepName).
			WithID(string(args.stepID)).
			WithSyncInvoke().
			Required("order").
			Meta("flow", api.MetaFlowID).
			Output("reservation").
			WithCompensated("order", "flow").
			WithCompensated("reservation").
			WithCompensateHandler(args.compensate).
			WithCompensateMode(args.mode).
			Start(args.invoke)
	}()

	healthURL := fmt.Sprintf("http://%s:%s/health", host, port)
	assert.Eventually(t, func() bool {
		resp, err := http.Get(healthURL)
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode == http.StatusOK
	}, time.Second, 20*time.Millisecond)

	return fmt.Sprintf("http://%s:%s/%s", host, port, args.stepID)
}
