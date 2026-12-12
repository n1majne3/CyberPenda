package controlplane

import (
	"math/rand"
	"testing"
	"testing/quick"
)

func TestHostSocketPathStaysShortAndSeparatesGeneratedOwnersProperty(t *testing.T) {
	property := func(seed int64, countInput uint) bool {
		random := rand.New(rand.NewSource(seed))
		count := 1 + int(countInput%64)
		alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"
		seen := map[string]string{}
		for index := 0; index < count; index++ {
			length := random.Intn(160)
			ownerID := make([]byte, length)
			for position := range ownerID {
				ownerID[position] = alphabet[random.Intn(len(alphabet))]
			}
			ownerKind := "task"
			if random.Intn(2) == 0 {
				ownerKind = "session"
			}
			path := HostSocketPath("/tmp/cyberpenda-controlplane-123456", ownerKind, string(ownerID))
			if len(path) >= 100 {
				return false
			}
			key := ownerKind + "\x00" + string(ownerID)
			if prior, exists := seen[path]; exists && prior != key {
				return false
			}
			seen[path] = key
		}
		return true
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 100, Rand: rand.New(rand.NewSource(12))}); err != nil {
		t.Fatal(err)
	}
}
