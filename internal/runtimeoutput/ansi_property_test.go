package runtimeoutput_test

import (
	"math/rand"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"pentest/internal/runtimeoutput"
)

func TestReasoningParseRemovesCSIWithoutChangingPlainTextProperty(t *testing.T) {
	property := func(seed int64, countInput uint) bool {
		random := rand.New(rand.NewSource(seed))
		count := 1 + int(countInput%6)
		alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 []{}();:._-"
		pieces := make([]string, count)
		var decorated strings.Builder
		var plain strings.Builder
		for index := range pieces {
			length := random.Intn(30)
			value := make([]byte, length)
			for position := range value {
				value[position] = alphabet[random.Intn(len(alphabet))]
			}
			pieces[index] = string(value)
			if random.Intn(3) != 0 {
				decorated.WriteString("\x1b[")
				if random.Intn(2) == 0 {
					decorated.WriteString("38;5;")
					decorated.WriteString(string(rune('0' + random.Intn(10))))
				} else {
					decorated.WriteString(string(rune('0' + random.Intn(3))))
				}
				decorated.WriteByte('m')
			}
			decorated.WriteString(pieces[index])
			plain.WriteString(pieces[index])
		}
		if random.Intn(2) == 0 {
			decorated.WriteString("\x1b[0m")
		}
		turns := runtimeoutput.ParseRecord(map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"content": []any{map[string]any{"type": "thinking", "thinking": decorated.String()}},
			},
		}, runtimeoutput.ParseOptions{IncludeThinking: true}, time.Time{})
		if plain.String() == "" {
			return len(turns) == 0
		}
		return len(turns) == 1 && turns[0].Text == plain.String()
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 300, Rand: rand.New(rand.NewSource(9))}); err != nil {
		t.Fatal(err)
	}
}
