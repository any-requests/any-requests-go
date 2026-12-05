package tests

import (
	"strings"
	"testing"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

func TestNativeABI(t *testing.T) {
	if got := rci.Version(); got < 6 {
		t.Fatalf("ABI version = %d, want >= 6", got)
	}
	profiles, err := rci.Profiles()
	if err != nil {
		t.Fatalf("profiles: %v", err)
	}
	if len(profiles) < 48 {
		t.Fatalf("profiles = %d, want >= 48", len(profiles))
	}
	info, err := rci.LookupProfile("chrome150")
	if err != nil {
		t.Fatalf("profile info: %v", err)
	}
	if info.Family != "chrome" {
		t.Fatalf("family = %q", info.Family)
	}
	if !strings.HasPrefix(info.Name, "chrome") {
		t.Fatalf("name = %q", info.Name)
	}
}
