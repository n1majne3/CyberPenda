package traffic

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

const redactedValue = "[redacted]"

// Masker is the pluggable local masking hook. Implementations must run on the
// local host and must not send exchange content to a remote service. The
// service always applies the safe default first; a hook can only add masking.
type Masker interface {
	MaskExchange(input ExchangeInput) (ExchangeInput, []string)
}

type MaskFunc func(input ExchangeInput) (ExchangeInput, []string)

func (fn MaskFunc) MaskExchange(input ExchangeInput) (ExchangeInput, []string) {
	return fn(input)
}

type defaultLocalMasker struct{}

var sensitiveNamePattern = regexp.MustCompile(`(?i)(^|[^a-z0-9])(authorization|proxy-authorization|cookie|set-cookie|api[-_]?key|x-api-key|auth[-_]?token|access[-_]?token|refresh[-_]?token|id[-_]?token|session[-_]?token|csrf[-_]?token|xsrf[-_]?token|token|secret|password|passwd|pwd|credential|private[-_]?key|client[-_]?secret)([^a-z0-9]|$)`)
var jsonSecretPattern = regexp.MustCompile(`(?i)("(password|passwd|pwd|token|access_token|refresh_token|id_token|api_key|apikey|secret|client_secret|authorization|credential|session|csrf_token|xsrf_token)"\s*:\s*")((\\.|[^"\\])*)(")`)
var formSecretPattern = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|access_token|refresh_token|id_token|api_key|apikey|secret|client_secret|authorization|credential|session|csrf_token|xsrf_token)(\s*[=:]\s*)([^\s&;,]+)`)
var bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
var jwtPattern = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
var awsKeyPattern = regexp.MustCompile(`\b(AKIA|ASIA)[A-Z0-9]{16}\b`)
var privateKeyPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)

func sensitiveName(name string) bool {
	return sensitiveNamePattern.MatchString(strings.TrimSpace(name))
}

func maskSecretText(value string) (string, bool) {
	masked := privateKeyPattern.ReplaceAllString(value, "[redacted-private-key]")
	masked = jsonSecretPattern.ReplaceAllString(masked, `${1}`+redactedValue+`${5}`)
	masked = formSecretPattern.ReplaceAllString(masked, `${1}${2}`+redactedValue)
	masked = bearerPattern.ReplaceAllString(masked, "Bearer "+redactedValue)
	masked = jwtPattern.ReplaceAllString(masked, redactedValue)
	masked = awsKeyPattern.ReplaceAllString(masked, redactedValue)
	return masked, masked != value
}

func cloneHeaders(headers Headers) Headers {
	if len(headers) == 0 {
		return Headers{}
	}
	cloned := make(Headers, len(headers))
	for name, values := range headers {
		copied := make([]string, len(values))
		copy(copied, values)
		cloned[name] = copied
	}
	return cloned
}

func maskHeaders(headers Headers, prefix string, fields map[string]bool) Headers {
	maskedHeaders := cloneHeaders(headers)
	for name, values := range maskedHeaders {
		for index, value := range values {
			if sensitiveName(name) {
				if strings.TrimSpace(value) != "" && value != redactedValue {
					fields[prefix+"."+strings.ToLower(name)] = true
				}
				maskedHeaders[name][index] = redactedValue
				continue
			}
			masked, changed := maskSecretText(value)
			if changed {
				fields[prefix+"."+strings.ToLower(name)] = true
				maskedHeaders[name][index] = masked
			}
		}
	}
	return maskedHeaders
}

func maskURLSecrets(raw string, fields map[string]bool) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return raw
	}
	changed := false
	if parsed.User != nil {
		parsed.User = nil
		fields["url.userinfo"] = true
		changed = true
	}
	query, queryErr := url.ParseQuery(parsed.RawQuery)
	queryChanged := false
	if queryErr != nil && parsed.RawQuery != "" {
		parsed.RawQuery = "query=" + url.QueryEscape(redactedValue)
		fields["url.query"] = true
		changed = true
		query = url.Values{}
	}
	for key, values := range query {
		for index, value := range values {
			if sensitiveName(key) {
				if value != "" {
					fields["url.query."+strings.ToLower(key)] = true
				}
				query[key][index] = redactedValue
				queryChanged = true
				continue
			}
			masked, maskedSecret := maskSecretText(value)
			if maskedSecret {
				fields["url.query."+strings.ToLower(key)] = true
				query[key][index] = masked
				queryChanged = true
			}
		}
	}
	if queryChanged {
		parsed.RawQuery = query.Encode()
		changed = true
	}
	if parsed.Fragment != "" {
		parsed.Fragment = ""
		changed = true
	}
	if !changed {
		return raw
	}
	return parsed.String()
}

func sortedMaskedFields(fields map[string]bool) []string {
	items := make([]string, 0, len(fields))
	for field := range fields {
		items = append(items, field)
	}
	sort.Strings(items)
	return items
}

func (defaultLocalMasker) MaskExchange(input ExchangeInput) (ExchangeInput, []string) {
	fields := map[string]bool{}
	masked := input
	masked.URL = maskURLSecrets(masked.URL, fields)
	masked.RequestHeaders = maskHeaders(masked.RequestHeaders, "request_headers", fields)
	masked.ResponseHeaders = maskHeaders(masked.ResponseHeaders, "response_headers", fields)
	if value, changed := maskSecretText(masked.RequestBody); changed {
		masked.RequestBody = value
		fields["request_body"] = true
	}
	if value, changed := maskSecretText(masked.ResponseBody); changed {
		masked.ResponseBody = value
		fields["response_body"] = true
	}
	if input.Error != "" {
		errorText := strings.ReplaceAll(input.Error, input.URL, masked.URL)
		if value, changed := maskSecretText(errorText); changed || errorText != input.Error {
			masked.Error = value
			fields["error"] = true
		}
	}
	return masked, sortedMaskedFields(fields)
}
