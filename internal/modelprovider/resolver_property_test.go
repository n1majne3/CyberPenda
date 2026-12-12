package modelprovider_test

import (
	"errors"
	"math/rand"
	"testing"
	"testing/quick"

	"pentest/internal/modelprovider"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
)

type staticModelProviderGetter struct {
	provider modelprovider.Provider
}

func (g staticModelProviderGetter) Get(string) (modelprovider.Provider, error) {
	return g.provider, nil
}

func TestResolveModelPrecedenceDoesNotDependOnCatalogOrderProperty(t *testing.T) {
	property := func(seed int64, flags uint) bool {
		random := rand.New(rand.NewSource(seed))
		launchSet := flags&1 != 0
		profileSet := flags&2 != 0
		defaultSet := flags&4 != 0
		launch := " launch-model "
		profile := " profile-model "
		fallback := " provider-default "
		models := []string{"catalog-first", "catalog-last"}
		if defaultSet {
			models = append(models, "provider-default")
		}
		if profileSet {
			models = append(models, "profile-model")
		}
		if launchSet {
			models = append(models, "launch-model")
		}
		random.Shuffle(len(models), func(i, j int) { models[i], models[j] = models[j], models[i] })
		defaultModel := ""
		if defaultSet {
			defaultModel = fallback
		}
		provider := modelprovider.Provider{
			ID:      "provider",
			Name:    "Provider",
			BaseURL: "https://provider.example.test",
			Endpoints: []modelprovider.Endpoint{{
				Protocol: modelprovider.ProtocolOpenAIResponses,
				BaseURL:  "https://provider.example.test/v1",
			}},
			Catalog: modelprovider.Catalog{Manual: models, DefaultModel: defaultModel},
		}
		profileModel := ""
		if profileSet {
			profileModel = profile
		}
		launchModel := ""
		if launchSet {
			launchModel = launch
		}
		snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
			Profile: runtimeprofile.Profile{
				Provider: runtimeprofile.ProviderCodex,
				Fields: runtimeprofile.Fields{
					ModelProviderID: "provider",
					ModelOverride:   profileModel,
				},
			},
			Providers:           staticModelProviderGetter{provider: provider},
			Plugins:             runtimeplugin.MustBuiltinRegistry(),
			LaunchModelOverride: launchModel,
		})
		want := ""
		if launchSet {
			want = "launch-model"
		} else if profileSet {
			want = "profile-model"
		} else if defaultSet {
			want = "provider-default"
		}
		if want == "" {
			return errors.Is(err, modelprovider.ErrMissingModel)
		}
		return err == nil && snapshot.Model == want
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 200, Rand: rand.New(rand.NewSource(10))}); err != nil {
		t.Fatal(err)
	}
}
