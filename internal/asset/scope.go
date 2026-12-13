package asset

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"pentest/internal/project"
)

type scopeHostRule struct {
	host     string
	wildcard bool
	exact    bool
}

func (rule scopeHostRule) matches(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || rule.host == "" {
		return false
	}
	if rule.exact {
		if strings.Contains(host, ":") || strings.Contains(rule.host, ":") {
			return host == rule.host
		}
		return strings.EqualFold(host, rule.host)
	}
	if rule.wildcard {
		return strings.HasSuffix(strings.ToLower(host), "."+rule.host)
	}
	return hostRuleMatch(host, rule.host)
}

type scopeURLRule struct {
	scheme   string
	hostRule scopeHostRule
	port     int
	path     string
}

func (rule scopeURLRule) isRootPath() bool {
	return rule.path == "" || rule.path == "/"
}

func (rule scopeURLRule) matchesHost(host string) bool {
	return rule.hostRule.matches(host)
}

func (rule scopeURLRule) matchesService(item Asset) bool {
	return item.Scheme == rule.scheme && rule.hostRule.matches(item.Host) && item.Port == rule.port
}

func (rule scopeURLRule) matchesEndpoint(item Asset) bool {
	if !rule.matchesService(item) {
		return false
	}
	if rule.isRootPath() {
		return true
	}
	if strings.HasSuffix(rule.path, "//") {
		return strings.HasPrefix(item.Path, rule.path)
	}
	base := strings.TrimSuffix(rule.path, "/")
	return item.Path == base || strings.HasPrefix(item.Path, base+"/")
}

func ScopeStatusFor(item Asset, scope project.Scope) string {
	if matchesExcluded(item, scope.Excluded) {
		return ScopeStatusExcluded
	}
	if matchesScope(item, scope) {
		return ScopeStatusInScope
	}
	return ScopeStatusOutOfScope
}

func matchesScope(item Asset, scope project.Scope) bool {
	switch item.Type {
	case TypeRootDomain, TypeSubdomain:
		return hostMatchesScopeDomains(item.Host, scope.Domains) || hostMatchesScopeURLs(item.Host, scope)
	case TypeIP:
		return ipMatchesScope(item.Host, scope) || hostMatchesScopeURLs(item.Host, scope)
	case TypeService:
		if !portAllowed(item.Port, scope.Ports) {
			return false
		}
		return hostMatchesNetworkScope(item.Host, scope) || serviceMatchesScopeURLs(item, scope)
	case TypeEndpoint:
		if !portAllowed(item.Port, scope.Ports) {
			return false
		}
		return hostMatchesNetworkScope(item.Host, scope) || endpointMatchesScopeURLs(item, scope)
	default:
		return false
	}
}

func matchesExcluded(item Asset, excluded []string) bool {
	for _, raw := range excluded {
		rule := strings.TrimSpace(raw)
		if rule == "" {
			continue
		}
		if urlRule, ok := parseScopeURLRule(rule); ok {
			if item.Type == TypeEndpoint && urlRule.matchesEndpoint(item) {
				return true
			}
			if !urlRule.isRootPath() {
				continue
			}
			if item.Type == TypeService && urlRule.matchesService(item) {
				return true
			}
			if (item.Type == TypeRootDomain || item.Type == TypeSubdomain || item.Type == TypeIP) && urlRule.matchesHost(item.Host) {
				return true
			}
			continue
		}
		if hostRule, ok := parseScopeHostRule(rule); ok {
			if hostRule.matches(item.Host) {
				return true
			}
			continue
		}
		if prefix, err := netip.ParsePrefix(rule); err == nil && item.Host != "" {
			if ip, ipErr := netip.ParseAddr(item.Host); ipErr == nil && prefix.Contains(ip) {
				return true
			}
		}
	}
	return false
}

func parseWildcardDomain(value string) (string, bool) {
	if !strings.HasPrefix(value, "*.") {
		return "", false
	}
	rawBase := strings.TrimPrefix(value, "*.")
	if _, err := netip.ParseAddr(rawBase); err == nil {
		return "", false
	}
	base, err := normalizeDomain(rawBase, false)
	if err != nil {
		return "", false
	}
	return base, true
}

func parseScopeHostRule(raw string) (scopeHostRule, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return scopeHostRule{}, false
	}
	if base, ok := parseWildcardDomain(value); ok {
		return scopeHostRule{host: base, wildcard: true}, true
	}
	if ip, err := netip.ParseAddr(value); err == nil {
		return scopeHostRule{host: ip.String(), exact: true}, true
	}
	domain, err := normalizeDomain(value, false)
	if err != nil {
		return scopeHostRule{}, false
	}
	return scopeHostRule{host: domain}, true
}

func parseScopeURLRule(raw string) (scopeURLRule, bool) {
	value := strings.TrimSpace(raw)
	if !strings.Contains(value, "://") {
		return scopeURLRule{}, false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return scopeURLRule{}, false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return scopeURLRule{}, false
	}
	hostname := strings.TrimSpace(parsed.Hostname())
	var hostRule scopeHostRule
	if base, ok := parseWildcardDomain(hostname); ok {
		hostRule = scopeHostRule{host: base, wildcard: true}
	} else {
		host, err := normalizeHost(hostname)
		if err != nil {
			return scopeURLRule{}, false
		}
		hostRule = scopeHostRule{host: host, exact: true}
	}
	port := 80
	if scheme == "https" {
		port = 443
	}
	if text := parsed.Port(); text != "" {
		parsedPort, err := strconv.Atoi(text)
		if err != nil || !validPort(parsedPort) {
			return scopeURLRule{}, false
		}
		port = parsedPort
	}
	return scopeURLRule{
		scheme:   scheme,
		hostRule: hostRule,
		port:     port,
		path:     normalizeScopeURLPath(parsed.EscapedPath()),
	}, true
}

func normalizeScopeURLPath(escapedPath string) string {
	path := canonicalEscapedPath(escapedPath)
	if path == "/*" {
		return "/"
	}
	if strings.HasSuffix(path, "/*") {
		return strings.TrimSuffix(path, "*")
	}
	return path
}

func scopeURLRules(scope project.Scope) []scopeURLRule {
	rules := make([]scopeURLRule, 0, len(scope.URLs))
	for _, raw := range scope.URLs {
		if rule, ok := parseScopeURLRule(raw); ok {
			rules = append(rules, rule)
		}
	}
	for _, raw := range scope.Domains {
		if rule, ok := parseScopeURLRule(raw); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func hostMatchesScopeDomains(host string, domains []string) bool {
	for _, raw := range domains {
		if rule, ok := parseScopeHostRule(raw); ok && rule.matches(host) {
			return true
		}
	}
	return false
}

func hostMatchesScopeURLs(host string, scope project.Scope) bool {
	for _, rule := range scopeURLRules(scope) {
		if rule.isRootPath() && portAllowed(rule.port, scope.Ports) && rule.matchesHost(host) {
			return true
		}
	}
	return false
}

func hostMatchesNetworkScope(host string, scope project.Scope) bool {
	if hostMatchesScopeDomains(host, scope.Domains) {
		return true
	}
	return ipMatchesScope(host, scope)
}

func ipMatchesScope(host string, scope project.Scope) bool {
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	for _, raw := range scope.IPs {
		rule, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err == nil && rule == ip {
			return true
		}
	}
	for _, raw := range scope.CIDRs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err == nil && prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func hostRuleMatch(host, rule string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	rule = strings.ToLower(strings.TrimSpace(rule))
	return host != "" && rule != "" && (host == rule || strings.HasSuffix(host, "."+rule))
}

func portAllowed(port int, rules []string) bool {
	if len(rules) == 0 {
		return true
	}
	for _, raw := range rules {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if strings.Contains(part, "-") {
				bounds := strings.SplitN(part, "-", 2)
				low, lowErr := strconv.Atoi(strings.TrimSpace(bounds[0]))
				high, highErr := strconv.Atoi(strings.TrimSpace(bounds[1]))
				if lowErr == nil && highErr == nil && low <= port && port <= high {
					return true
				}
				continue
			}
			exact, err := strconv.Atoi(part)
			if err == nil && exact == port {
				return true
			}
		}
	}
	return false
}

func serviceMatchesScopeURLs(item Asset, scope project.Scope) bool {
	for _, rule := range scopeURLRules(scope) {
		if rule.matchesService(item) {
			return true
		}
	}
	return false
}

func endpointMatchesScopeURLs(item Asset, scope project.Scope) bool {
	for _, rule := range scopeURLRules(scope) {
		if rule.matchesEndpoint(item) {
			return true
		}
	}
	return false
}
