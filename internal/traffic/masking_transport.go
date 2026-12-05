package traffic

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var urlTextPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>]+`)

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
