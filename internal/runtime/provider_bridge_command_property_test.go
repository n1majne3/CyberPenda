package runtime

import (
	"math/rand"
	"slices"
	"testing"
	"testing/quick"
)

func TestRewriteDockerCreateCommandPreservesPrefixAndInstallsOneInteractivePipeProperty(t *testing.T) {
	property := func(seed int64, countInput uint, providerIndex uint, existingInteractive bool) bool {
		random := rand.New(rand.NewSource(seed))
		providers := []string{"codex", "pi", "claude_code"}
		provider := providers[int(providerIndex%uint(len(providers)))]
		providerToken := provider
		if provider == "claude_code" {
			providerToken = "claude"
		}
		noiseChoices := []string{"--name=owner", "--env=A=B", "image", "--network", "bridge", "--cidfile", "/tmp/cid"}
		count := int(countInput % 8)
		noise := make([]string, 0, count)
		for index := 0; index < count; index++ {
			noise = append(noise, noiseChoices[random.Intn(len(noiseChoices))])
		}
		args := []string{"create"}
		args = append(args, noise...)
		if existingInteractive {
			position := 1 + random.Intn(len(args))
			args = slices.Insert(args, position, "-i")
		}
		args = append(args, providerToken, "exec", "--model", "model", "goal")
		bridge := []string{"/usr/local/bin/pentest-provider-bridge", "--provider", providerToken, "--", providerToken, "--mode", "rpc"}
		rewritten, err := RewriteDockerCreateCommand(args, provider, bridge)
		if err != nil {
			return false
		}
		if len(rewritten) < len(bridge) || !slices.Equal(rewritten[len(rewritten)-len(bridge):], bridge) {
			return false
		}
		prefix := rewritten[:len(rewritten)-len(bridge)]
		interactiveCount := 0
		for _, arg := range prefix {
			if arg == "-t" || arg == "--tty" {
				return false
			}
			if arg == "-i" || arg == "--interactive" {
				interactiveCount++
			}
		}
		if interactiveCount != 1 || prefix[0] != "create" {
			return false
		}
		position := 0
		for _, arg := range prefix {
			if position < len(noise) && arg == noise[position] {
				position++
			}
		}
		return position == len(noise)
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 200, Rand: rand.New(rand.NewSource(11))}); err != nil {
		t.Fatal(err)
	}
}
