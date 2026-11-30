package traffic

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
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
var assignmentBeforeQuotePattern = regexp.MustCompile(`(?i)((?:%[0-9a-f]{2}|[a-z0-9_.-]){1,160})\s*[=:]\s*$`)
var assignmentAheadPattern = regexp.MustCompile(`(?i)^(?:"(?:%[0-9a-f]{2}|[a-z0-9_.-]){1,160}"|(?:%[0-9a-f]{2}|[a-z0-9_.-]){1,160})\s*[=:]`)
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
	"accesstoken":  true,
	"apikey":       true,
	"authtoken":    true,
	"clientsecret": true,
	"csrftoken":    true,
	"idtoken":      true,
	"privatekey":   true,
	"refreshtoken": true,
	"sessiontoken": true,
	"xapikey":      true,
	"xsrftoken":    true,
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
	if sensitiveNameTokens[canonical] || sensitiveCompoundNames[canonical] {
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

func escapedQuoteStart(value string, start int) (byte, bool) {
	if start+1 >= len(value) || value[start] != '\\' {
		return 0, false
	}
	if value[start+1] != '"' && value[start+1] != '\'' {
		return 0, false
	}
	return value[start+1], true
}

func sensitiveValueEnd(value string, start int, greedy bool) int {
	if start >= len(value) {
		return start
	}
	if quote, escaped := escapedQuoteStart(value, start); escaped {
		for index := start + 2; index+1 < len(value); index++ {
			if value[index] != '\\' {
				continue
			}
			if value[index+1] != quote {
				index++
				continue
			}
			after := index + 2
			if after == len(value) || !asciiLetterDigit(value[after]) {
				return index
			}
			index++
		}
		return len(value)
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
			if !greedy && (index+1 == len(value) || !asciiLetterDigit(value[index+1])) {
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
		if _, escaped := escapedQuoteStart(value, valueStart); escaped {
			replacementStart += 2
		} else if value[valueStart] == '"' || value[valueStart] == '\'' {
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

func scanJSONStringToken(value string, start int) (int, string, bool) {
	if start >= len(value) || value[start] != '"' {
		return start, "", false
	}
	escaped := false
	for index := start + 1; index < len(value); index++ {
		if escaped {
			escaped = false
			continue
		}
		if value[index] == '\\' {
			escaped = true
			continue
		}
		if value[index] != '"' {
			continue
		}
		var decoded string
		if err := json.Unmarshal([]byte(value[start:index+1]), &decoded); err != nil {
			return index + 1, "", false
		}
		return index + 1, decoded, true
	}
	return len(value), "", false
}

func skipJSONSpace(value string, position int) int {
	for position < len(value) {
		switch value[position] {
		case ' ', '\t', '\r', '\n':
			position++
		default:
			return position
		}
	}
	return position
}

func jsonValueEnd(value string, start int) int {
	if start >= len(value) {
		return start
	}
	if value[start] == '"' {
		end, _, _ := scanJSONStringToken(value, start)
		return end
	}
	if value[start] != '{' && value[start] != '[' {
		for index := start; index < len(value); index++ {
			switch value[index] {
			case ',', '}', ']', ' ', '\t', '\r', '\n':
				return index
			case '&', ';':
				if assignmentAhead(value, index+1) {
					return index
				}
			}
		}
		return len(value)
	}
	depth := 0
	for index := start; index < len(value); index++ {
		if value[index] == '"' {
			end, _, ok := scanJSONStringToken(value, index)
			if ok {
				index = end - 1
				continue
			}
		}
		switch value[index] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return index + 1
			}
		}
	}
	return len(value)
}

func assignmentAhead(value string, start int) bool {
	start = skipJSONSpace(value, start)
	return assignmentAheadPattern.MatchString(value[start:])
}

func quotedKeyContext(value string, quoteIndex int) bool {
	for index := quoteIndex - 1; index >= 0; index-- {
		switch value[index] {
		case ' ', '\t':
			continue
		case '\r', '\n':
			return true
		case '{', ',', ';', '&':
			return true
		default:
			return false
		}
	}
	return true
}

func maskJSONLikeSecretText(value string) (string, bool) {
	return maskJSONLikeSecretTextDepth(value, 0)
}

func maskJSONLikeSecretTextDepth(value string, depth int) (string, bool) {
	var result strings.Builder
	position := 0
	changed := false
	for index := 0; index < len(value); {
		if value[index] != '"' {
			index++
			continue
		}
		end, decoded, ok := scanJSONStringToken(value, index)
		if !ok {
			if end >= len(value) {
				break
			}
			index = end
			continue
		}
		after := skipJSONSpace(value, end)
		keyName := decoded
		if unescaped, err := url.QueryUnescape(keyName); err == nil {
			keyName = unescaped
		}
		isKey := after < len(value) && (value[after] == ':' || value[after] == '=') && quotedKeyContext(value, index) && !strings.Contains(keyName, "=") && sensitiveName(keyName)
		if isKey {
			valueStart := skipJSONSpace(value, after+1)
			valueEnd := jsonValueEnd(value, valueStart)
			if valueEnd > valueStart {
				keyWritten := false
				if maskedKey, keyChanged := maskPlainSecretText(decoded, true); keyChanged {
					if raw, err := json.Marshal(maskedKey); err == nil {
						result.WriteString(value[position:index])
						result.Write(raw)
						result.WriteString(value[end:valueStart])
						keyWritten = true
					}
				}
				if !keyWritten {
					result.WriteString(value[position:valueStart])
				}
				result.WriteString(`"[redacted]"`)
				position = valueEnd
				changed = true
				index = valueEnd
				continue
			}
		}
		if !isKey {
			masked := decoded
			maskChanged := false
			if depth < 8 {
				if nested, changed := maskJSONLikeSecretTextDepth(decoded, depth+1); changed {
					masked = nested
					maskChanged = true
				}
			}
			if plain, changed := maskPlainSecretText(masked, true); changed {
				masked = plain
				maskChanged = true
			}
			if maskChanged {
				raw, err := json.Marshal(masked)
				if err == nil {
					result.WriteString(value[position:index])
					result.Write(raw)
					position = end
					changed = true
				}
			}
		}
		index = end
	}
	if !changed {
		return value, false
	}
	result.WriteString(value[position:])
	return result.String(), true
}

func sensitiveAssignmentBeforeQuote(value string, quoteIndex int) bool {
	start := quoteIndex - 256
	if start < 0 {
		start = 0
	}
	prefix := value[start:quoteIndex]
	prefix = strings.TrimSuffix(prefix, "\\")
	match := assignmentBeforeQuotePattern.FindStringSubmatchIndex(prefix)
	if match == nil {
		return false
	}
	keyStart := match[2]
	if keyStart > 0 && (prefix[keyStart-1] == '"' || prefix[keyStart-1] == '\'') {
		return false
	}
	key := prefix[keyStart:match[3]]
	if unescaped, err := url.QueryUnescape(key); err == nil {
		key = unescaped
	}
	return sensitiveName(key)
}

func maskFormSecretTextOutsideQuotedStrings(value string, greedy bool) string {
	var result strings.Builder
	position := 0
	changed := false
	for index := 0; index < len(value); {
		if value[index] != '"' {
			index++
			continue
		}
		end, _, ok := scanJSONStringToken(value, index)
		if !ok {
			if end >= len(value) {
				break
			}
			index = end
			continue
		}
		if sensitiveAssignmentBeforeQuote(value, index) {
			index = end
			continue
		}
		maskedOutside := maskFormSecretText(value[position:index], greedy)
		result.WriteString(maskedOutside)
		result.WriteString(value[index:end])
		changed = changed || maskedOutside != value[position:index]
		position = end
		index = end
	}
	maskedTail := maskFormSecretText(value[position:], greedy)
	result.WriteString(maskedTail)
	changed = changed || maskedTail != value[position:]
	if !changed {
		return value
	}
	return result.String()
}

func maskSecretText(value string) (string, bool) {
	masked := maskAtomicSecretText(value)
	if jsonMasked, changed := maskJSONLikeSecretText(masked); changed {
		masked = jsonMasked
	}
	masked = maskFormSecretTextOutsideQuotedStrings(masked, false)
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

func asciiLetterDigit(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func secretReplacement(secret string) string {
	if len(secret) >= len(redactedValue) {
		return redactedValue
	}
	return strings.Repeat("*", len(secret))
}

func secretBoundaryByte(value byte) bool {
	if asciiLetterDigit(value) {
		return false
	}
	switch value {
	case '_', '-', '.':
		return false
	}
	return true
}

func maskSecretOccurrences(value, secret string) string {
	if secret == "" {
		return value
	}
	replacement := secretReplacement(secret)
	var result strings.Builder
	position := 0
	search := 0
	changed := false
	for search <= len(value) {
		relative := strings.Index(value[search:], secret)
		if relative < 0 {
			break
		}
		index := search + relative
		end := index + len(secret)
		beforeBoundary := index == 0 || secretBoundaryByte(value[index-1])
		afterBoundary := end == len(value) || secretBoundaryByte(value[end])
		if !afterBoundary && end < len(value) && value[end] == '.' {
			afterBoundary = end+1 == len(value) || !asciiLetterDigit(value[end+1])
		}
		if beforeBoundary && afterBoundary {
			result.WriteString(value[position:index])
			result.WriteString(replacement)
			position = end
			changed = true
		}
		search = end
	}
	if !changed {
		return value
	}
	result.WriteString(value[position:])
	return result.String()
}

func maskSecretInMaskedURL(value, secret string) string {
	schemeEnd := strings.Index(value, "://")
	if schemeEnd < 0 {
		return maskSecretOccurrences(value, secret)
	}
	authorityStart := schemeEnd + len("://")
	authorityEnd := len(value)
	if relative := strings.IndexAny(value[authorityStart:], "/?#"); relative >= 0 {
		authorityEnd = authorityStart + relative
	}
	return maskSecretOccurrences(value[:authorityStart], secret) + value[authorityStart:authorityEnd] + maskSecretOccurrences(value[authorityEnd:], secret)
}

func maskSecretOutsideURLText(value, secret string) string {
	matches := urlTextPattern.FindAllStringIndex(value, -1)
	if len(matches) == 0 {
		return maskSecretOccurrences(value, secret)
	}
	var result strings.Builder
	position := 0
	for _, match := range matches {
		result.WriteString(maskSecretOccurrences(value[position:match[0]], secret))
		result.WriteString(maskSecretInMaskedURL(value[match[0]:match[1]], secret))
		position = match[1]
	}
	result.WriteString(maskSecretOccurrences(value[position:], secret))
	return result.String()
}

func truncateValidUTF8(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	end := maximum
	for end > 0 && !utf8.ValidString(value[:end]) {
		end--
	}
	return value[:end]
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
		masked = maskSecretOutsideURLText(masked, secret)
	}
	if value, changed := maskSecretText(masked); changed {
		masked = value
	}
	if len(errorText) <= MaxErrorBytes && len(masked) > MaxErrorBytes {
		masked = truncateValidUTF8(masked, MaxErrorBytes)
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
