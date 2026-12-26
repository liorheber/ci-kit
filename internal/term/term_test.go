package term

import "testing"

func TestStripANSI(t *testing.T) {
	in := "\033[31mfail\033[0m"
	if StripANSI(in) != "fail" {
		t.Fatalf("got %q", StripANSI(in))
	}
}
