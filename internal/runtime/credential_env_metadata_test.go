package runtime_test

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"
	"testing/quick"

	"pentest/internal/runtime"
)

type validCredentialEnvNames []string

func (validCredentialEnvNames) Generate(random *rand.Rand, size int) reflect.Value {
	count := random.Intn(8)
	if size < count {
		count = size
	}
	names := make(validCredentialEnvNames, count)
	for index := range names {
		length := 1 + random.Intn(16)
		name := make([]byte, length)
		name[0] = validCredentialEnvFirst[random.Intn(len(validCredentialEnvFirst))]
		for position := 1; position < length; position++ {
			name[position] = validCredentialEnvRest[random.Intn(len(validCredentialEnvRest))]
		}
		names[index] = string(name)
	}
	return reflect.ValueOf(names)
}

const validCredentialEnvFirst = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_"
const validCredentialEnvRest = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_0123456789"

func TestCredentialEnvNamesRoundTripProperty(t *testing.T) {
	property := func(names validCredentialEnvNames) bool {
		return slices.Equal(runtime.DecodeCredentialEnvNames(runtime.EncodeCredentialEnvNames(names)), []string(names))
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 1000}); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialEnvNamesDropsValuesThatCannotRoundTrip(t *testing.T) {
	encoded := runtime.EncodeCredentialEnvNames([]string{"VALID_NAME", "HAS,COMMA", "HAS\nNEWLINE", "  TRIMMED  ", ""})
	got := runtime.DecodeCredentialEnvNames(encoded)
	want := []string{"VALID_NAME", "TRIMMED"}
	if !slices.Equal(got, want) {
		t.Fatalf("decoded names = %#v, want %#v", got, want)
	}
}
