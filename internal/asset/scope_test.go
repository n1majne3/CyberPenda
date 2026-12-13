package asset

import (
	"context"
	"testing"

	"pentest/internal/project"
)

func TestScopeMatchesWildcardURLInDomainsWithoutWideningScope(t *testing.T) {
	service, projects, db := newAssetTestServices(t)
	created := createAssetProject(t, projects, project.Scope{
		Domains: []string{"https://smartdoc-uat.digital.oocl.com/*"},
	})
	result, err := service.Upsert(context.Background(), created.ID, []Input{
		{Type: TypeRootDomain, Value: "digital.oocl.com"},
		{Type: TypeSubdomain, Value: "smartdoc-uat.digital.oocl.com"},
		{Type: TypeSubdomain, Value: "other.smartdoc-uat.digital.oocl.com"},
		{Type: TypeService, Value: "https://smartdoc-uat.digital.oocl.com:443"},
		{Type: TypeService, Value: "http://smartdoc-uat.digital.oocl.com:80"},
		{Type: TypeEndpoint, Value: "https://smartdoc-uat.digital.oocl.com/"},
		{Type: TypeEndpoint, Value: "https://smartdoc-uat.digital.oocl.com/api/si/user/profile"},
		{Type: TypeEndpoint, Value: "https://smartdoc-uat.digital.oocl.com/auth/callback"},
		{Type: TypeEndpoint, Value: "https://smartdoc-uat.digital.oocl.com/token"},
		{Type: TypeEndpoint, Value: "http://smartdoc-uat.digital.oocl.com/token"},
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	statuses := map[string]string{}
	byValue := map[string]View{}
	for _, item := range result.Assets {
		statuses[item.NormalizedValue] = item.ScopeStatus
		byValue[item.NormalizedValue] = item
	}
	for _, inScope := range []string{
		"smartdoc-uat.digital.oocl.com",
		"https://smartdoc-uat.digital.oocl.com:443",
		"https://smartdoc-uat.digital.oocl.com/",
		"https://smartdoc-uat.digital.oocl.com/api/si/user/profile",
		"https://smartdoc-uat.digital.oocl.com/auth/callback",
		"https://smartdoc-uat.digital.oocl.com/token",
	} {
		if statuses[inScope] != ScopeStatusInScope {
			t.Fatalf("%s status = %q want %q; all=%#v", inScope, statuses[inScope], ScopeStatusInScope, statuses)
		}
	}
	for _, outOfScope := range []string{
		"digital.oocl.com",
		"other.smartdoc-uat.digital.oocl.com",
		"http://smartdoc-uat.digital.oocl.com:80",
		"http://smartdoc-uat.digital.oocl.com/token",
	} {
		if statuses[outOfScope] != ScopeStatusOutOfScope {
			t.Fatalf("%s status = %q want %q; all=%#v", outOfScope, statuses[outOfScope], ScopeStatusOutOfScope, statuses)
		}
	}

	insertFGSNode(t, db, created.ID, "fact:api-map", "fact")
	for _, anchored := range []string{
		"https://smartdoc-uat.digital.oocl.com/",
		"https://smartdoc-uat.digital.oocl.com/api/si/user/profile",
		"https://smartdoc-uat.digital.oocl.com/auth/callback",
	} {
		if _, err := service.AnchorNode(context.Background(), created.ID, byValue[anchored].ID, "fact:api-map", operatorOrigin()); err != nil {
			t.Fatalf("anchor %s: %v", anchored, err)
		}
	}
	coverage, err := service.Coverage(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if coverage.InScopeAssets != 6 || coverage.CoveredInScopeAssets != 3 || coverage.CoveragePercent != 50 {
		t.Fatalf("unexpected coverage: %#v", coverage)
	}
}

func TestScopeMatchesWildcardDomainsAndSubpathURLRules(t *testing.T) {
	service, projects, _ := newAssetTestServices(t)
	created := createAssetProject(t, projects, project.Scope{
		Domains:  []string{"*.digital.oocl.com", "https://portal.example.test/api/*"},
		URLs:     []string{"https://*.apps.example.test/*", "http://192.0.2.10:8080/*"},
		Excluded: []string{"*.blocked.digital.oocl.com", "https://smartdoc-uat.digital.oocl.com/internal/*"},
	})
	result, err := service.Upsert(context.Background(), created.ID, []Input{
		{Type: TypeRootDomain, Value: "digital.oocl.com"},
		{Type: TypeSubdomain, Value: "smartdoc-uat.digital.oocl.com"},
		{Type: TypeSubdomain, Value: "secret.blocked.digital.oocl.com"},
		{Type: TypeEndpoint, Value: "https://smartdoc-uat.digital.oocl.com/api/v1"},
		{Type: TypeEndpoint, Value: "https://smartdoc-uat.digital.oocl.com/internal/health"},
		{Type: TypeRootDomain, Value: "portal.example.test"},
		{Type: TypeService, Value: "https://portal.example.test:443"},
		{Type: TypeEndpoint, Value: "https://portal.example.test/api/users"},
		{Type: TypeEndpoint, Value: "https://portal.example.test/billing"},
		{Type: TypeSubdomain, Value: "web.apps.example.test"},
		{Type: TypeEndpoint, Value: "https://web.apps.example.test/home"},
		{Type: TypeEndpoint, Value: "http://web.apps.example.test/home"},
		{Type: TypeIP, Value: "192.0.2.10"},
		{Type: TypeEndpoint, Value: "http://192.0.2.10:8080/status"},
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	statuses := map[string]string{}
	for _, item := range result.Assets {
		statuses[item.NormalizedValue] = item.ScopeStatus
	}
	want := map[string]string{
		"digital.oocl.com":                                      ScopeStatusOutOfScope,
		"smartdoc-uat.digital.oocl.com":                         ScopeStatusInScope,
		"secret.blocked.digital.oocl.com":                       ScopeStatusExcluded,
		"https://smartdoc-uat.digital.oocl.com/api/v1":          ScopeStatusInScope,
		"https://smartdoc-uat.digital.oocl.com/internal/health": ScopeStatusExcluded,
		"portal.example.test":                                   ScopeStatusOutOfScope,
		"https://portal.example.test:443":                       ScopeStatusInScope,
		"https://portal.example.test/api/users":                 ScopeStatusInScope,
		"https://portal.example.test/billing":                   ScopeStatusOutOfScope,
		"web.apps.example.test":                                 ScopeStatusInScope,
		"https://web.apps.example.test/home":                    ScopeStatusInScope,
		"http://web.apps.example.test/home":                     ScopeStatusOutOfScope,
		"192.0.2.10":                                            ScopeStatusInScope,
		"http://192.0.2.10:8080/status":                         ScopeStatusInScope,
	}
	for value, expected := range want {
		if statuses[value] != expected {
			t.Fatalf("%s status = %q want %q; all=%#v", value, statuses[value], expected, statuses)
		}
	}
}

func TestScopeRejectsMalformedWildcardsAndRespectsPortRestrictionsOnURLHosts(t *testing.T) {
	service, projects, _ := newAssetTestServices(t)
	created := createAssetProject(t, projects, project.Scope{
		Domains: []string{"*", "*.", "*.*.example.com", "foo*.example.com", "*.192.0.2.1"},
		URLs:    []string{"https://port-blocked.example.test/*"},
		Ports:   []string{"8443"},
	})
	result, err := service.Upsert(context.Background(), created.ID, []Input{
		{Type: TypeSubdomain, Value: "foo1.example.com"},
		{Type: TypeSubdomain, Value: "a.b.example.com"},
		{Type: TypeSubdomain, Value: "sub.192.0.2.1"},
		{Type: TypeSubdomain, Value: "port-blocked.example.test"},
		{Type: TypeEndpoint, Value: "https://port-blocked.example.test/"},
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	for _, item := range result.Assets {
		if item.ScopeStatus != ScopeStatusOutOfScope {
			t.Fatalf("%s status = %q want %q", item.NormalizedValue, item.ScopeStatus, ScopeStatusOutOfScope)
		}
	}
}

func TestScopePreservesRepeatedSlashWildcardPrefixes(t *testing.T) {
	service, projects, _ := newAssetTestServices(t)
	created := createAssetProject(t, projects, project.Scope{
		Domains:  []string{"example.test"},
		Excluded: []string{"https://example.test//*", "https://example.test/docs//*"},
	})
	result, err := service.Upsert(context.Background(), created.ID, []Input{
		{Type: TypeRootDomain, Value: "example.test"},
		{Type: TypeService, Value: "https://example.test:443"},
		{Type: TypeEndpoint, Value: "https://example.test/"},
		{Type: TypeEndpoint, Value: "https://example.test/status"},
		{Type: TypeEndpoint, Value: "https://example.test//"},
		{Type: TypeEndpoint, Value: "https://example.test//secret"},
		{Type: TypeEndpoint, Value: "https://example.test/docs"},
		{Type: TypeEndpoint, Value: "https://example.test/docs/"},
		{Type: TypeEndpoint, Value: "https://example.test/docs/public"},
		{Type: TypeEndpoint, Value: "https://example.test/docs//"},
		{Type: TypeEndpoint, Value: "https://example.test/docs//private"},
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	statuses := map[string]string{}
	for _, item := range result.Assets {
		statuses[item.NormalizedValue] = item.ScopeStatus
	}
	want := map[string]string{
		"example.test":                       ScopeStatusInScope,
		"https://example.test:443":           ScopeStatusInScope,
		"https://example.test/":              ScopeStatusInScope,
		"https://example.test/status":        ScopeStatusInScope,
		"https://example.test//":             ScopeStatusExcluded,
		"https://example.test//secret":       ScopeStatusExcluded,
		"https://example.test/docs":          ScopeStatusInScope,
		"https://example.test/docs/":         ScopeStatusInScope,
		"https://example.test/docs/public":   ScopeStatusInScope,
		"https://example.test/docs//":        ScopeStatusExcluded,
		"https://example.test/docs//private": ScopeStatusExcluded,
	}
	for value, expected := range want {
		if statuses[value] != expected {
			t.Fatalf("%s status = %q want %q; all=%#v", value, statuses[value], expected, statuses)
		}
	}
}

func TestScopeExactURLMatchesIPv6ZoneCaseSensitively(t *testing.T) {
	service, projects, _ := newAssetTestServices(t)
	created := createAssetProject(t, projects, project.Scope{
		URLs: []string{"http://[fe80::1%25LAN]/"},
	})
	result, err := service.Upsert(context.Background(), created.ID, []Input{
		{Type: TypeIP, Value: "fe80::1%LAN"},
		{Type: TypeIP, Value: "fe80::1%lan"},
		{Type: TypeService, Value: "http://[fe80::1%25LAN]:80"},
		{Type: TypeService, Value: "http://[fe80::1%25lan]:80"},
		{Type: TypeEndpoint, Value: "http://[fe80::1%25LAN]/status"},
		{Type: TypeEndpoint, Value: "http://[fe80::1%25lan]/status"},
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	statuses := map[string]string{}
	for _, item := range result.Assets {
		statuses[item.NormalizedValue] = item.ScopeStatus
	}
	want := map[string]string{
		"fe80::1%LAN":                   ScopeStatusInScope,
		"fe80::1%lan":                   ScopeStatusOutOfScope,
		"http://[fe80::1%LAN]:80":       ScopeStatusInScope,
		"http://[fe80::1%lan]:80":       ScopeStatusOutOfScope,
		"http://[fe80::1%25LAN]/status": ScopeStatusInScope,
		"http://[fe80::1%25lan]/status": ScopeStatusOutOfScope,
	}
	for value, expected := range want {
		if statuses[value] != expected {
			t.Fatalf("%s status = %q want %q; all=%#v", value, statuses[value], expected, statuses)
		}
	}
}

func TestScopeSingleTrailingSlashRulesMatchBareEndpoints(t *testing.T) {
	service, projects, _ := newAssetTestServices(t)
	created := createAssetProject(t, projects, project.Scope{
		Domains:  []string{"admin.example.test"},
		URLs:     []string{"https://wild.example.test/docs/*", "https://trail.example.test/docs/"},
		Excluded: []string{"https://admin.example.test/admin/"},
	})
	result, err := service.Upsert(context.Background(), created.ID, []Input{
		{Type: TypeEndpoint, Value: "https://wild.example.test/docs"},
		{Type: TypeEndpoint, Value: "https://wild.example.test/docs/"},
		{Type: TypeEndpoint, Value: "https://wild.example.test/docs/guide"},
		{Type: TypeEndpoint, Value: "https://wild.example.test/docs2"},
		{Type: TypeEndpoint, Value: "https://trail.example.test/docs"},
		{Type: TypeEndpoint, Value: "https://trail.example.test/docs/"},
		{Type: TypeEndpoint, Value: "https://trail.example.test/docs/guide"},
		{Type: TypeEndpoint, Value: "https://trail.example.test/docs2"},
		{Type: TypeEndpoint, Value: "https://admin.example.test/admin"},
		{Type: TypeEndpoint, Value: "https://admin.example.test/admin/"},
		{Type: TypeEndpoint, Value: "https://admin.example.test/admin/panel"},
		{Type: TypeEndpoint, Value: "https://admin.example.test/administrator"},
		{Type: TypeEndpoint, Value: "https://admin.example.test/login"},
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	statuses := map[string]string{}
	for _, item := range result.Assets {
		statuses[item.NormalizedValue] = item.ScopeStatus
	}
	want := map[string]string{
		"https://wild.example.test/docs":           ScopeStatusInScope,
		"https://wild.example.test/docs/":          ScopeStatusInScope,
		"https://wild.example.test/docs/guide":     ScopeStatusInScope,
		"https://wild.example.test/docs2":          ScopeStatusOutOfScope,
		"https://trail.example.test/docs":          ScopeStatusInScope,
		"https://trail.example.test/docs/":         ScopeStatusInScope,
		"https://trail.example.test/docs/guide":    ScopeStatusInScope,
		"https://trail.example.test/docs2":         ScopeStatusOutOfScope,
		"https://admin.example.test/admin":         ScopeStatusExcluded,
		"https://admin.example.test/admin/":        ScopeStatusExcluded,
		"https://admin.example.test/admin/panel":   ScopeStatusExcluded,
		"https://admin.example.test/administrator": ScopeStatusInScope,
		"https://admin.example.test/login":         ScopeStatusInScope,
	}
	for value, expected := range want {
		if statuses[value] != expected {
			t.Fatalf("%s status = %q want %q; all=%#v", value, statuses[value], expected, statuses)
		}
	}
}
