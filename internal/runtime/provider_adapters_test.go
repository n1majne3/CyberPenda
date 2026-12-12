package runtime

import (
	"context"
	"encoding/json"
	"sync"
)

type providerTransportCall struct {
	request SandboxBridgeRequest
}

type fakeProviderTransport struct {
	mu            sync.Mutex
	calls         []providerTransportCall
	responses     map[string]SandboxBridgeResponse
	notifications map[string]SandboxBridgeEvent
	emitEvent     func(SandboxBridgeEvent)
	err           error
	send          func(context.Context, SandboxBridgeRequest) (SandboxBridgeResponse, error)
	closed        bool
}

func (t *fakeProviderTransport) Send(ctx context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
	t.mu.Lock()
	t.calls = append(t.calls, providerTransportCall{request: request})
	send := t.send
	notification, hasNotification := t.notifications[request.Method]
	emitEvent := t.emitEvent
	if send != nil {
		t.mu.Unlock()
		response, err := send(ctx, request)
		if err == nil && hasNotification && emitEvent != nil {
			emitEvent(notification)
		}
		return response, err
	}
	if t.err != nil {
		t.mu.Unlock()
		return SandboxBridgeResponse{}, t.err
	}
	if response, ok := t.responses[request.Method]; ok {
		response.ID = request.ID
		t.mu.Unlock()
		if hasNotification && emitEvent != nil {
			emitEvent(notification)
		}
		return response, nil
	}
	t.mu.Unlock()
	if hasNotification && emitEvent != nil {
		emitEvent(notification)
	}
	return SandboxBridgeResponse{JSONRPC: "2.0", ID: request.ID, Result: json.RawMessage(`{"ok":true}`)}, nil
}

func bindFakeProviderEvents(transport *fakeProviderTransport, session ProviderSessionEventHandler) {
	transport.mu.Lock()
	transport.emitEvent = func(event SandboxBridgeEvent) { session.HandleEvent(event, nil) }
	transport.mu.Unlock()
}

func (t *fakeProviderTransport) Close(context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	return nil
}

func (t *fakeProviderTransport) snapshot() []SandboxBridgeRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	requests := make([]SandboxBridgeRequest, 0, len(t.calls))
	for _, call := range t.calls {
		requests = append(requests, call.request)
	}
	return requests
}
