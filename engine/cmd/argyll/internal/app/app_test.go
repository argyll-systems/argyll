package app_test

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/argyll-systems/timebox/raft"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/cmd/argyll/internal/app"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/config"
)

const (
	minTestPort     = 20000
	maxTestPort     = 30000
	maxPortAttempts = 100
)

func TestStartInvalidRaftConfig(t *testing.T) {
	cfg := newRaftTestConfig(t)
	cfg.Raft.Address = ""

	err := app.New(cfg).Start()
	assert.ErrorIs(t, err, engine.ErrOpenBackend)
}

func TestStartOccupiedPort(t *testing.T) {
	cfg := newRaftTestConfig(t)
	cfg.APIHost = "localhost"
	blocked, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", cfg.APIPort))
	assert.NoError(t, err)
	defer func() { _ = blocked.Close() }()

	err = app.New(cfg).Start()
	assert.Error(t, err)

	// Startup failure must release the raft listener too
	ln, err := net.Listen("tcp", cfg.Raft.Address)
	assert.NoError(t, err)
	if err == nil {
		assert.NoError(t, ln.Close())
	}
}

func TestSetupLogging(t *testing.T) {
	prevLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	tests := []struct {
		name     string
		logLevel string
		expected slog.Level
	}{
		{name: "debug level", logLevel: "debug", expected: slog.LevelDebug},
		{name: "info level", logLevel: "info", expected: slog.LevelInfo},
		{name: "warn level", logLevel: "warn", expected: slog.LevelWarn},
		{name: "error level", logLevel: "error", expected: slog.LevelError},
		{name: "invalid defaults to info", logLevel: "invalid", expected: slog.LevelInfo},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app.New(app.Config{
				LogLevel: tt.logLevel,
			}).SetupLogging()

			handler := slog.Default().Handler()
			ctx := t.Context()

			assert.True(t, handler.Enabled(ctx, tt.expected))
			assert.False(t, handler.Enabled(ctx, tt.expected-1))
			assert.True(t, handler.Enabled(ctx, tt.expected+1))
		})
	}
}

func TestStartServesHTTP(t *testing.T) {
	cfg := newRaftTestConfig(t)
	a := app.New(cfg)

	assert.NoError(t, a.Start())
	defer a.Shutdown()

	url := fmt.Sprintf("http://localhost:%d/health", cfg.APIPort)
	assert.Eventually(t, func() bool {
		res, err := http.Get(url)
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	}, 5*time.Second, 50*time.Millisecond)
}

func TestRun(t *testing.T) {
	cfg := newRaftTestConfig(t)
	cfg.ShutdownTimeout = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())

	done := make(chan error, 1)
	go func() {
		done <- app.New(cfg).Run(ctx)
	}()

	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for run to exit")
	}
}

func availablePorts(t *testing.T, n int) []int {
	t.Helper()

	res := make([]int, 0, n)
	for range maxPortAttempts {
		port := minTestPort + rand.IntN(maxTestPort-minTestPort)
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		defer func() { _ = ln.Close() }()

		res = append(res, port)
		if len(res) == n {
			return res
		}
	}
	t.Fatal("no available ports")
	return nil
}

func loopbackAddress(port int) string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

func newRaftTestConfig(t *testing.T) app.Config {
	t.Helper()

	ports := availablePorts(t, 2)
	addr := loopbackAddress(ports[0])
	port := ports[1]
	nid := "test-node-" + strconv.Itoa(port)

	cfg := config.NewDefaultConfig()
	cfg.NodeID = api.NodeID(nid)

	return app.Config{
		Engine: cfg,
		Raft: raft.DefaultConfig().With(raft.Config{
			LocalID: nid,
			Address: addr,
			DataDir: t.TempDir(),
			Servers: []raft.Server{{ID: nid, Address: addr}},
		}),
		APIPort:         port,
		ShutdownTimeout: app.DefaultShutdownTimeout,
	}
}
