package log

import (
	"log/slog"
	"os"
)

// NewArgs identifies the service a logger speaks for and the level it logs at
type NewArgs struct {
	Service string
	Env     string
	Version string
	Level   slog.Level
}

// New constructs a JSON slog.Logger, at info level when none is given
func New(args NewArgs) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: args.Level,
	})

	return slog.New(handler).With(
		slog.String("service", args.Service),
		slog.String("env", args.Env),
		slog.String("version", args.Version))
}
