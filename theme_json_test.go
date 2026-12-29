//go:build go1.27

package wpry

import (
	"encoding/json/v2"
	"testing"
)

func TestTheme_JSONStatusAndUpdateURI(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		theme Theme
		want  string
	}{
		{
			"present",
			Theme{Name: "Example", Status: "private", UpdateURI: "false"},
			`{"name":"Example","status":"private","update_uri":"false"}`,
		},
		{"absent", Theme{Name: "Example"}, `{"name":"Example"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wire, err := json.Marshal(tt.theme)
			if err != nil {
				t.Fatal(err)
			}
			if string(wire) != tt.want {
				t.Errorf("JSON = %s, want %s", wire, tt.want)
			}
		})
	}
}
