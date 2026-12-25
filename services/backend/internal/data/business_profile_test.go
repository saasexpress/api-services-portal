package data

import (
	"encoding/xml"
	"testing"
)

func TestBusinessProfile(t *testing.T) {
	var result profileResult
	if err := xml.Unmarshal([]byte(`<getAccountDetailResult xmlns="http://www.bceid.ca/webservices/Client/V10/"><code>Success</code><account><displayName><value>Example</value></displayName><business><legalName><value>Research &amp; Development</value></legalName><address><city><value>Victoria</value></city></address><state><isSuspended><value>true</value></isSuspended></state></business></account></getAccountDetailResult>`), &result); err != nil {
		t.Fatal(err)
	}
	value, err := result.profile()
	if err != nil {
		t.Fatal(err)
	}
	institution := value.(map[string]any)["institution"].(map[string]any)
	if result.DisplayName != "Example" || institution["isSuspended"] != true || institution["legalName"] != "Research & Development" || institution["address"].(map[string]string)["city"] != "Victoria" {
		t.Fatal(value)
	}
	if v, err := (profileResult{Code: "Failed", Failure: "NoResults"}).profile(); v != nil || err != nil {
		t.Fatal(v, err)
	}
	if _, err := (profileResult{Code: "Failed"}).profile(); err != ErrFlow {
		t.Fatal(err)
	}
}
