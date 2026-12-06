package core

import "encoding/json"

// InvokeRequest is the wire message sent from JS to Go when invoking a command.
type InvokeRequest struct {
	ID   string          `json:"id"`
	Cmd  string          `json:"cmd"`
	Args json.RawMessage `json:"args,omitempty"`
}

// InvokeResponse is the wire message sent from Go back to JS for an invoke call.
type InvokeResponse struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Data  any    `json:"data"`
	Error string `json:"error,omitempty"`
}

// EventMessage is the wire message emitted from Go to webview event listeners.
type EventMessage struct {
	Event   string `json:"event"`
	Payload any    `json:"payload,omitempty"`
}

// NewInvokeResponse creates a successful InvokeResponse for the given request ID.
func NewInvokeResponse(id string, data any) InvokeResponse {
	return InvokeResponse{
		ID:   id,
		OK:   true,
		Data: data,
	}
}

// NewInvokeErrorResponse creates a failed InvokeResponse for the given request ID.
func NewInvokeErrorResponse(id string, err error) InvokeResponse {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return InvokeResponse{
		ID:    id,
		OK:    false,
		Error: msg,
	}
}
