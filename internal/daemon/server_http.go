package daemon

import (
	"net/http"
	"net/url"
	"time"
)

func (server *Server) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	// Reject foreign browser origins before routing. Loopback binds use the
	// strict rebinding guard; authenticated non-loopback binds may accept the
	// operator UI's same-origin host. Origin-less clients are unaffected.
	if !server.allowedOrigin(request) {
		writeError(response, http.StatusForbidden, "forbidden origin")
		return
	}
	if server.authToken != "" && !server.publicPath(request) {
		if !server.authorized(request) {
			// Continuation Interface handlers own their narrower Continuation
			// capability checks. Every other API remains behind this middleware.
			handlerOwnsCapability := server.projectInterfaceGrants != nil && isContinuationInterfaceHTTPTransport(request)
			if !handlerOwnsCapability {
				writeError(response, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
	}
	start := time.Now()
	recorder := newStatusRecorder(response)
	server.mux.ServeHTTP(recorder, request)
	server.logRequest(start, request, recorder.status)
}

func (server *Server) ListenAddr() string {
	return server.listenAddr
}

// GeneratedOperatorToken exposes only the startup-generated credential, never a configured secret.
func (server *Server) GeneratedOperatorToken() string {
	if !server.generatedOperatorToken {
		return ""
	}
	return server.operatorToken
}

// GeneratedOperatorAccessURL returns the one startup URL that transfers a
// generated operator bearer capability to the browser. An explicitly
// configured daemon token is never returned or logged by this seam.
func (server *Server) GeneratedOperatorAccessURL() string {
	token := server.GeneratedOperatorToken()
	if token == "" {
		return ""
	}
	return "http://" + server.listenAddr + "/?token=" + url.QueryEscape(token)
}
