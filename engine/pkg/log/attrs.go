package log

import "log/slog"

// FlowID returns the log attribute for a flow ID
func FlowID[T ~string](id T) slog.Attr {
	return slog.String("flow_id", string(id))
}

// StepID returns the log attribute for a step ID
func StepID[T ~string](id T) slog.Attr {
	return slog.String("step_id", string(id))
}

// Status returns the log attribute for a status
func Status[T ~string](status T) slog.Attr {
	return slog.String("status", string(status))
}

// Token returns the log attribute for a work token
func Token[T ~string](token T) slog.Attr {
	return slog.String("token", string(token))
}

// Error returns the log attribute for an error, with an empty message when it is nil
func Error(err error) slog.Attr {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return slog.String("error", msg)
}

// ErrorString returns the log attribute for an error message
func ErrorString(msg string) slog.Attr {
	return slog.String("error", msg)
}
