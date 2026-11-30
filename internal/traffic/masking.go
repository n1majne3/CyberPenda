package traffic

import (
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const redactedValue = "[redacted]"

type Masker interface {
	MaskExchange(input ExchangeInput) (ExchangeInput, []string)
}

type MaskFunc func(input ExchangeInput) (ExchangeInput, []string)

func (fn MaskFunc) MaskExchange(input ExchangeInput) (ExchangeInput, []string) {
	return fn(input)
}

type defaultLocalMasker struct{}

var bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
var jwtPattern = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
var awsKeyPattern = regexp.MustCompile(`\b(AKIA|ASIA)[A-Z0-9]{16}\b`)
var privateKeyPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
var assignmentKeyPattern = regexp.MustCompile(`(?i)((?:%[0-9a-f]{2}|[a-z0-9_.-]){1,160})(\s*[=:]\s*)`)
var urlTextPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>]+`)

var sensitiveNameTokens = map[string]bool{
	"apikey":        true,
	"authorization": true,
	"cookie":        true,
	"credential":    true,
	"credentials":   true,
	"passwd":        true,
	"password":      true,
	"pwd":           true,
	"secret":        true,
	"session":       true,
	"token":         true,
}

var sensitiveCompoundNames = map[string]bool{
	"apikey":     true,
	"privatekey": true,
	"xapikey":    true,
}

func lowerNamePart(part []rune) string {
	for index, r := range part {
		part[index] = unicode.ToLower(r)
	}
	return string(part)
}

func splitNameCase(part []rune) []string {
	if len(part) == 0 {
		return nil
	}
	parts := []string{}
	start := 0
	for index := 1; index < len(part); index++ {
		split := false
		if unicode.IsUpper(part[index]) {
			previous := part[index-1]
			nextIsLower := index+1 < len(part) && unicode.IsLower(part[index+1])
			split = unicode.IsLower(previous) || unicode.IsDigit(previous) || (unicode.IsUpper(previous) && nextIsLower)
		}
		if split {
			parts = append(parts, lowerNamePart(part[start:index]))
			start = index
		}
	}
	parts = append(parts, lowerNamePart(part[start:]))
	return parts
}

func secretNameTokens(name string) []string {
	tokens := []string{}
	current := []rune{}
	flush := func() {
		for _, part := range splitNameCase(current) {
			if part != "" {
				tokens = append(tokens, part)
			}
		}
		current = nil
	}
	for _, r := range strings.TrimSpace(name) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		current = append(current, r)
	}
	flush()
	return tokens
}

func sensitiveName(name string) bool {
	tokens := secretNameTokens(name)
	if len(tokens) == 0 {
		return false
	}
	canonical := strings.Join(tokens, "")
	if sensitiveCompoundNames[canonical] {
		return true
	}
	for index, token := range tokens {
		if sensitiveNameTokens[token] {
			return true
		}
		if index+1 < len(tokens) {
			pair := token + tokens[index+1]
			if sensitiveCompoundNames[pair] {
				return true
			}
		}
	}
	return false
}

func maskAtomicSecretText(value string) string {
	masked := privateKeyPattern.ReplaceAllString(value, "[redacted-private-key]")
	masked = bearerPattern.ReplaceAllString(masked, "Bearer "+redactedValue)
	masked = jwtPattern.ReplaceAllString(masked, redactedValue)
	masked = awsKeyPattern.ReplaceAllString(masked, redactedValue)
	return masked
}

func sensitiveValueEnd(value string, start int, greedy bool) int {
	if start >= len(value) {
		return start
	}
	if value[start] == '"' || value[start] == '\'' {
		quote := value[start]
		for index := start + 1; index < len(value); index++ {
			if value[index] == '\\' {
				index++
				continue
			}
			if value[index] == quote {
				return index
			}
		}
		return len(value)
	}
	for index := start; index < len(value); index++ {
		switch value[index] {
		case '&', ';', '\r', '\n':
			return index
		case ',', '{', '}':
			if !greedy {
				return index
			}
		case '"', '\'':
			if !greedy {
				return index
			}
		}
	}
	return len(value)
}

func maskFormSecretText(value string, greedy bool) string {
	matches := assignmentKeyPattern.FindAllStringSubmatchIndex(value, -1)
	if len(matches) == 0 {
		return value
	}
	var result strings.Builder
	position := 0
	changed := false
	for _, match := range matches {
		key := value[match[2]:match[3]]
		if unescaped, err := url.QueryUnescape(key); err == nil {
			key = unescaped
		}
		if !sensitiveName(key) {
			continue
		}
		valueStart := match[1]
		if valueStart < position {
			continue
		}
		valueEnd := sensitiveValueEnd(value, valueStart, greedy)
		if valueEnd == valueStart {
			continue
		}
		replacementStart := valueStart
		if value[valueStart] == '"' || value[valueStart] == '\'' {
			replacementStart++
		}
		result.WriteString(value[position:replacementStart])
		result.WriteString(redactedValue)
		position = valueEnd
		changed = true
	}
	if !changed {
		return value
	}
	result.WriteString(value[position:])
	return result.String()
}

func maskPlainSecretText(value string, greedy bool) (string, bool) {
	masked := maskAtomicSecretText(value)
	masked = maskFormSecretText(masked, greedy)
	return masked, masked != value
}

func maskJSONValue(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		changed := false
		for key, child := range typed {
			if sensitiveName(key) {
				typed[key] = redactedValue
				changed = true
				continue
			}
			maskedChild, childChanged := maskJSONValue(child)
			if childChanged {
				typed[key] = maskedChild
				changed = true
			}
		}
		return typed, changed
	case []any:
		changed := false
		for index, child := range typed {
			maskedChild, childChanged := maskJSONValue(child)
			if childChanged {
				typed[index] = maskedChild
				changed = true
			}
		}
		return typed, changed
	case string:
		return maskPlainSecretText(typed, true)
	default:
		return value, false
	}
}

func maskJSONSecretText(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return value, false
	}
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.UseNumber()
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return value, false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return value, false
	}
	masked, changed := maskJSONValue(parsed)
	if !changed {
		return value, false
	}
	raw, err := json.Marshal(masked)
	if err != nil {
		return value, false
	}
	return string(raw), true
}

func maskSecretText(value string) (string, bool) {
	masked := maskAtomicSecretText(value)
	if jsonMasked, changed := maskJSONSecretText(masked); changed {
		masked = jsonMasked
	} else {
		masked = maskFormSecretText(masked, false)
	}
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

func appendSecretVariant(values map[string]bool, secret string) {
	if secret == "" {
		return
	}
	values[secret] = true
	values[url.QueryEscape(secret)] = true
	values[url.PathEscape(secret)] = true
}

func urlSecretValues(raw string) []string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	values := map[string]bool{}
	if parsed.User != nil {
		username := parsed.User.Username()
		password, hasPassword := parsed.User.Password()
		if hasPassword {
			appendSecretVariant(values, username+":"+password)
			appendSecretVariant(values, password)
		}
		appendSecretVariant(values, username)
	}
	if query, err := url.ParseQuery(parsed.RawQuery); err == nil {
		for key, items := range query {
			if !sensitiveName(key) {
				continue
			}
			for _, item := range items {
				appendSecretVariant(values, item)
			}
		}
	}
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return len(result[i]) > len(result[j]) })
	return result
}

func maskErrorText(errorText, originalURL, maskedURL string, fields map[string]bool) string {
	masked := errorText
	if originalURL != "" && maskedURL != originalURL {
		masked = strings.ReplaceAll(masked, originalURL, maskedURL)
	}
	masked = urlTextPattern.ReplaceAllStringFunc(masked, func(raw string) string {
		urlFields := map[string]bool{}
		maskedURLInError := maskURLSecrets(raw, urlFields)
		if maskedURLInError != raw {
			fields["error"] = true
		}
		return maskedURLInError
	})
	for _, secret := range urlSecretValues(originalURL) {
		masked = strings.ReplaceAll(masked, secret, redactedValue)
	}
	if value, changed := maskSecretText(masked); changed {
		masked = value
	}
	if masked != errorText {
		fields["error"] = true
	}
	return masked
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
		masked.Error = maskErrorText(input.Error, input.URL, masked.URL, fields)
	}
	return masked, sortedMaskedFields(fields)
}
