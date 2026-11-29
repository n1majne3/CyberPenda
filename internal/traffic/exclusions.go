package traffic

import (
	"net"
	"net/url"
	"strings"
)

var wellKnownModelProviderHosts = []string{
	"api.openai.com", "openai.azure.com", "api.anthropic.com", "generativelanguage.googleapis.com",
	"aiplatform.googleapis.com", "openrouter.ai", "api.deepseek.com", "api.moonshot.cn",
	"dashscope.aliyuncs.com", "api.groq.com", "api.mistral.ai", "api.cohere.ai",
}

var wellKnownWebSearchHosts = []string{
	"exa.ai", "mcp.exa.ai", "api.exa.ai", "api.tavily.com", "google.serper.dev", "api.search.brave.com", "serpapi.com",
}

type providerEndpoint struct {
	host string
	port string
	path string
}

func normalizedProviderEndpoint(raw string) providerEndpoint {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		if !strings.Contains(raw, "://") {
			parsed, err = url.Parse("https://" + strings.TrimSpace(raw))
		}
		if err != nil || parsed == nil {
			return providerEndpoint{}
		}
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	path := strings.TrimSuffix(parsed.EscapedPath(), "/")
	return providerEndpoint{host: strings.ToLower(strings.TrimSuffix(parsed.Hostname(), ".")), port: port, path: path}
}

func hostMatches(host, candidate string) bool {
	return host == candidate || strings.HasSuffix(host, "."+candidate)
}

func pathMatches(path, prefix string) bool {
	if prefix == "" || prefix == "/" {
		return true
	}
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func matchesConfiguredProvider(parsed *url.URL, providerRaw string) bool {
	provider := normalizedProviderEndpoint(providerRaw)
	if provider.host == "" {
		return false
	}
	target := normalizedProviderEndpoint(parsed.String())
	return target.host == provider.host && target.port == provider.port && pathMatches(target.path, provider.path)
}

func isModelProviderURL(parsed *url.URL, configured []string) bool {
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	for _, configuredURL := range configured {
		if matchesConfiguredProvider(parsed, configuredURL) {
			return true
		}
	}
	for _, candidate := range wellKnownModelProviderHosts {
		if hostMatches(host, candidate) {
			return true
		}
	}
	return strings.HasPrefix(host, "bedrock-runtime.") && strings.HasSuffix(host, ".amazonaws.com")
}

func isWebSearchURL(parsed *url.URL) bool {
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	for _, candidate := range wellKnownWebSearchHosts {
		if hostMatches(host, candidate) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(parsed.EscapedPath()), "pi-web-access")
}

func exclusionReason(rawURL string, configuredProviders []string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	if isModelProviderURL(parsed, configuredProviders) {
		return ExclusionModelProvider
	}
	if isWebSearchURL(parsed) {
		return ExclusionWebSearch
	}
	if host := parsed.Hostname(); net.ParseIP(host) == nil && strings.HasSuffix(strings.ToLower(host), ".amazonaws.com") && strings.Contains(strings.ToLower(host), "bedrock-runtime") {
		return ExclusionModelProvider
	}
	return ""
}
