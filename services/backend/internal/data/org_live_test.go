package data

import (
	"context"
	"os"
	"testing"
)

// Read-only checks against the provisioned Portal end-to-end realm.
func TestOrganizationRealm(t *testing.T) {
	if os.Getenv("PORTAL_TEST_REALM") != "true" {
		t.Skip("requires the local Portal test realm")
	}
	k := Keycloak{Issuer: os.Getenv("OIDC_ISSUER"), Client: os.Getenv("GWA_RES_SVR_CLIENT_ID"), Secret: os.Getenv("GWA_RES_SVR_CLIENT_SECRET")}
	ctx := context.Background()
	pat, err := k.Login(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ministry-of-health", "planning-and-innovation-division"} {
		access, err := k.OrganizationAccess(ctx, pat, name)
		if err != nil || access.Groups["organization-admin"] == "" {
			t.Errorf("organization access %s: %v", name, err)
		}
		t.Log(name, access.Parent, len(access.Groups), len(access.Members))
	}
	gateways, err := k.Assignments(ctx, pat, "ministry-of-health")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gateways {
		if g.Name == "platform" && g.Unit == "planning-and-innovation-division" {
			return
		}
	}
	t.Fatal("seeded gateway missing")
}

// For disposable test realms only. The new groups have no direct members.
func TestOrganizationProvision(t *testing.T) {
	if os.Getenv("PORTAL_DISPOSABLE_REALM") != "true" {
		t.Skip("requires disposable local realm")
	}
	k := Keycloak{Issuer: os.Getenv("OIDC_ISSUER"), Client: os.Getenv("GWA_RES_SVR_CLIENT_ID"), Secret: os.Getenv("GWA_RES_SVR_CLIENT_SECRET")}
	ctx := context.Background()
	pat, err := k.Login(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"/ca.bc.gov", "portal-integration-org"}, {"/ca.bc.gov/portal-integration-org", "portal-integration-unit"}} {
		for i := 0; i < 2; i++ {
			if err := k.ProvisionOrganization(ctx, pat, pair[0], pair[1]); err != nil {
				t.Fatal(pair[1], i, err)
			}
			access, err := k.OrganizationAccess(ctx, pat, pair[1])
			if err != nil || len(access.Groups) != 2 || access.Parent != pair[0] {
				t.Fatal("unexpected membership", err)
			}
		}
	}
}
