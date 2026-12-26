package server

import "maps"

// StatusProvider returns details to include in the server's status report
type StatusProvider func() map[string]any

// NewWebSocketStatusProvider reports the number of connected WebSocket clients
func NewWebSocketStatusProvider(s *Server) StatusProvider {
	return func() map[string]any {
		return map[string]any{
			"websocket": map[string]any{"clients": s.webSocketCount()},
		}
	}
}

func (s *Server) statusDetails() map[string]any {
	res := map[string]any{}
	for _, getStatus := range s.status {
		if st := getStatus(); st != nil {
			maps.Copy(res, st)
		}
	}
	return res
}
