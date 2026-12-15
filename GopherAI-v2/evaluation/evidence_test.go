package evaluation

import (
	"strings"
	"testing"
)

func TestEvidenceMarkerPlacement(t *testing.T) {
	for text, want := range map[string]bool{
		"松涛厅。[D1]": true, "松涛厅 [D1]。": true, "松涛厅。 [D2][D1]": true,
		"松涛厅。[D2]": false, "松涛厅。云杉厅[D1]": false, "松涛厅。\n[D1]": false,
	} {
		if got := strings.Contains(evidenceClauses(text)[0], "[D1]"); got != want {
			t.Errorf("%q got %v", text, got)
		}
	}
}
