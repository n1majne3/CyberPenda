package daemon_test

import (
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
)

type originHostLabel string

func (originHostLabel) Generate(random *rand.Rand, size int) reflect.Value {
	length := 3 + random.Intn(10)
	alphabet := "abcdefghijklmnopqrstuvwxyz0123456789"
	value := make([]byte, length)
	for index := range value {
		value[index] = alphabet[random.Intn(len(alphabet))]
	}
	return reflect.ValueOf(originHostLabel(value))
}

type originGuardCase struct {
	Label    originHostLabel
	Mutation uint
}

func TestAllowedOriginAdmitsOnlyTrustedHostClassesProperty(t *testing.T) {
	server := newAuthTestServer(t, "0.0.0.0:8787", "secret")
	t.Cleanup(func() { _ = server.Close() })
	property := func(input originGuardCase) bool {
		label := string(input.Label)
		host := label + ".test:8787"
		origin := "http://" + host
		want := http.StatusOK
		switch input.Mutation % 6 {
		case 1:
			origin = "http://evil-" + host
			want = http.StatusForbidden
		case 2:
			origin = "http://" + strings.ToUpper(host)
		case 3:
			origin = "http://host.docker.internal:8787"
		case 4:
			origin = "null"
			want = http.StatusForbidden
		case 5:
			origin = "not-a-url"
			want = http.StatusForbidden
		}
		req := httptest.NewRequest(http.MethodGet, "http://"+host+"/health", nil)
		req.Header.Set("Origin", origin)
		resp := httptest.NewRecorder()
		server.ServeHTTP(resp, req)
		return resp.Code == want
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 200, Rand: rand.New(rand.NewSource(4))}); err != nil {
		t.Fatal(err)
	}
}
