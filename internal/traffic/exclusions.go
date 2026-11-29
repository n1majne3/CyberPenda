package traffic

import (
	"net"
	"net/url"
	"strings"
)

var wellKnownModelProviderHosts = []string{
	"api.openai.com",
	"openai.azure.com",
	"api.anthropic.com",
	"generativelanguage.googleapis.com",
	"aiplatform.googleapis.com",
	"openrouter.ai",
	"api.deepseek.com",
	"api.moonshot.cn",
	"dashscope.aliyuncs.com",
	"api.groq.com",
	"api.mistral.ai",
	"api.cohere.ai",
}

var wellKnownWebSearchHosts = []string{
	"exa.ai",
	"mcp.exa.ai",
	"api.exa.ai",
	"api.tavily.com",
	"google.serper.dev",
	"api.search.brave.com",
	"serpapi.com",
}

func normalizedHostPort(raw string) (string, string) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		if !strings.Contains(raw, "://") {
			parsed, err = url.Parse("https://" + strings.TrimSpace(raw))
		}
		if err != nil || parsed == nil {
			return "", ""
		}
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	return host, port
}

func hostMatches(host, candidate string) bool {
	return host == candidate || strings.HasSuffix(host, "."+candidate)
}

func matchesConfiguredProvider(targetHost, targetPort, providerRaw string) bool {
	providerHost, providerPort := normalizedHostPort(providerRaw)
	if providerHost == "" {
		return false
	}
	return targetHost == providerHost && targetPort == providerPort
}

func isModelProviderURL(parsed *url.URL, configured []string) bool {
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	for _, configuredURL := range configured {
		if matchesConfiguredProvider(host, port, configuredURL) {
			return true
		}
	}
	for _, candidate := range wellKnownModelProviderHosts {
		if hostMatches(host, candidate) {
			return true
		}
	}
	if strings.HasPrefix(host, "bedrock-runtime.") && strings.HasSuffix(host, ".amazonaws.com") {
		return true
	}
	return false
}

func isWebSearchURL(parsed *url.URL, requestBody string) bool {
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	for _, candidate := range wellKnownWebSearchHosts {
		if hostMatches(host, candidate) {
			return true
		}
	}
	path := strings.ToLower(parsed.EscapedPath())
	if strings.Contains(path, "pi-web-access") {
		return true
	}
	query := parsed.Query()
	for _, key := range []string{"tool", "tool_name", "name"} {
		value := strings.ToLower(query.Get(key))
		if value == "web_search" || value == "web-search" {
			return true
		}
	}
	lowerBody := strings.ToLower(requestBody)
	for _, marker := range []string{`"web_search"`, `"web-search"`, `"name":"web_search"`, `"tool":"web_search"`} {
		if strings.Contains(lowerBody, marker) {
			return true
		}
	}
	return false
}

func exclusionReason(rawURL, requestBody string, configuredProviders []string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	if isModelProviderURL(parsed, configuredProviders) {
		return ExclusionModelProvider
	}
	if isWebSearchURL(parsed, requestBody) {
		return ExclusionWebSearch
	}
	if host := parsed.Hostname(); net.ParseIP(host) == nil && strings.HasSuffix(strings.ToLower(host), ".amazonaws.com") && strings.Contains(strings.ToLower(host), "bedrock-runtime") {
		return ExclusionModelProvider
	}
	return ""
}
