package buildinfo

import (
	"strings"
	"testing"
)

func TestSummaryIncludesMetadata(t *testing.T) {
	t.Parallel()

	got := Summary()
	for _, want := range []string{Version, Commit, Date} {
		if !strings.Contains(got, want) {
			t.Errorf("Summary() = %q, want substring %q", got, want)
		}
	}
}
