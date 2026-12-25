package business

import (
	"context"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"strings"
	"testing"
)

func TestMaskDetails(t *testing.T) {
	raw := `[{"environment":"test","clientId":"admin","clientSecret":"sensitive","initialAccessToken":"sensitive","other":"sensitive"}]`
	for _, shared := range []bool{true, false} {
		masked, err := MaskDetails(raw, shared, "My Profile")
		if err != nil || strings.Contains(masked, "sensitive") || strings.Contains(masked, "****") == shared || strings.Contains(masked, "ap-my-profile-test") != shared {
			t.Fatal("incorrect mask", err)
		}
	}
}
func TestScopesMustBeGrantedByIssuer(t *testing.T) {
	g := Gateways{}
	c := data.ManagedClient{Registration: data.Registration{AvailableScopes: `["read"]`}}
	_, err := g.setScopes(context.Background(), c, `{"defaultClientScopes":["write"]}`)
	if !errors.Is(err, Forbidden) {
		t.Fatal("unauthorized scope accepted", err)
	}
}
