package pbcli

// newsread_test.go - without a broker connector, pb news read still answers for a saved broker
// row: its headline and how to cite it, not an error.

import (
	"strings"
	"testing"
)

func TestNewsReadWithoutABrokerFeedPrintsTheSavedRow(t *testing.T) {
	out := run(t, newsListData(t), "news", "read", "TSTA", "0a000007")
	if !strings.Contains(out, "0a000007 [Wire One, 2030-03-08 12:00]") || !strings.Contains(out, "Testco raises quarterly dividend to XTS 0.55") ||
		!strings.Contains(out, "the body was not read") {
		t.Errorf("%s", out)
	}
}
