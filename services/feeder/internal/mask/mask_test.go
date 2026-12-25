package mask

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestSharedCases(t *testing.T) {
	var suite struct {
		Cases []struct {
			Name, Kind      string
			Input, Expected any
		}
	}
	data, err := os.ReadFile("cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}
	for _, c := range suite.Cases {
		t.Run(c.Name, func(t *testing.T) {
			if c.Kind == "plugin" {
				Plugin(c.Input.(map[string]any))
			} else {
				c.Input = scrub(c.Input.(string))
			}
			if !reflect.DeepEqual(c.Input, c.Expected) {
				t.Errorf("got %#v, want %#v", c.Input, c.Expected)
			}
		})
	}
}
