package adapters_test

import (
	"encoding/json"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"testing/quick"

	"pentest/internal/adapters"
)

type opaqueSecretCase struct {
	Secret opaqueSecretText
	Before noiseText
	After  noiseText
}

type opaqueSecretText string

func (opaqueSecretText) Generate(random *rand.Rand, size int) reflect.Value {
	length := 8 + random.Intn(25)
	alphabet := "abcdefghijklmnopqrstuvwxyz0123456789<>\"\\_-"
	value := make([]byte, length)
	for index := range value {
		value[index] = alphabet[random.Intn(len(alphabet))]
	}
	return reflect.ValueOf(opaqueSecretText(value))
}

type noiseText string

func (noiseText) Generate(random *rand.Rand, size int) reflect.Value {
	length := random.Intn(25)
	alphabet := "NOISE TEXT.,;: "
	value := make([]byte, length)
	for index := range value {
		value[index] = alphabet[random.Intn(len(alphabet))]
	}
	return reflect.ValueOf(noiseText(value))
}

func TestKnownSecretsNeverSurvivePayloadRedactionProperty(t *testing.T) {
	property := func(input opaqueSecretCase) bool {
		secret := string(input.Secret)
		text := string(input.Before) + secret + string(input.After)
		payload := map[string]any{
			"text":   text,
			"nested": map[string]any{"items": []any{text, 7}},
			"args":   []string{"--token", text},
			"env":    map[string]string{"CUSTOM_TOKEN": text},
		}
		redactor := adapters.NewRedactor([]string{secret})
		for _, redacted := range []map[string]any{redactor.Redact(payload), redactor.RedactKnownSecrets(payload)} {
			if valueContains(redacted, secret) {
				return false
			}
			if encoded, err := json.Marshal(secret); err == nil && len(encoded) > 2 {
				if valueContains(redacted, string(encoded[1:len(encoded)-1])) {
					return false
				}
			}
		}
		return valueContains(payload, secret)
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 300, Rand: rand.New(rand.NewSource(1))}); err != nil {
		t.Fatal(err)
	}
}

func valueContains(value any, needle string) bool {
	switch typed := value.(type) {
	case string:
		return strings.Contains(typed, needle)
	case map[string]any:
		for _, item := range typed {
			if valueContains(item, needle) {
				return true
			}
		}
	case []any:
		for _, item := range typed {
			if valueContains(item, needle) {
				return true
			}
		}
	case []string:
		for _, item := range typed {
			if strings.Contains(item, needle) {
				return true
			}
		}
	case map[string]string:
		for _, item := range typed {
			if strings.Contains(item, needle) {
				return true
			}
		}
	}
	return false
}

type shapedSecretCase struct {
	Family      uint
	PrefixIndex uint
	Body        secretBody
	Before      noiseText
	After       noiseText
}

type secretBody string

func (secretBody) Generate(random *rand.Rand, size int) reflect.Value {
	length := 12 + random.Intn(29)
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	value := make([]byte, length)
	for index := range value {
		value[index] = alphabet[random.Intn(len(alphabet))]
	}
	value[0] = 'z'
	return reflect.ValueOf(secretBody(value))
}

func TestSecretShapesNeverSurvivePlainTextRedactionProperty(t *testing.T) {
	property := func(input shapedSecretCase) bool {
		body := string(input.Body)
		var token string
		switch input.Family % 4 {
		case 0:
			prefixes := []string{"sk-", "key-", "ghp_", "glpat-", "xoxb-", "AKIA", "AIza"}
			token = prefixes[input.PrefixIndex%uint(len(prefixes))] + body
		case 1:
			token = "bearer " + body
		case 2:
			token = "CUSTOM_TOKEN=" + body
		default:
			hexBody := strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F' || r >= '0' && r <= '9' {
					return r
				}
				return 'a'
			}, body)
			for len(hexBody) < 40 {
				hexBody += "0"
			}
			body = hexBody
			token = "checksum=" + body
		}
		text := string(input.Before) + token + string(input.After)
		redacted := adapters.NewRedactor(nil).RedactString(text)
		return !strings.Contains(redacted, body)
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 300, Rand: rand.New(rand.NewSource(2))}); err != nil {
		t.Fatal(err)
	}
}
