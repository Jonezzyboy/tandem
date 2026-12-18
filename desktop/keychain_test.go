package main

import (
	"os"
	"testing"
)

func TestKeychainRoundTrip(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("CI runners have no unlocked login Keychain")
	}
	const service, account = bundleID + ".test", "roundtrip@example.com"
	t.Cleanup(func() { keychainDelete(service, account) })
	for _, secret := range []string{"first", "second"} {
		if err := keychainSet(service, account, secret); err != nil {
			t.Fatal(err)
		}
		if got := keychainGet(service, account); got != secret {
			t.Fatalf("got %q, want %q", got, secret)
		}
	}
	keychainDelete(service, account)
	if got := keychainGet(service, account); got != "" {
		t.Fatalf("deleted entry returned %q", got)
	}
}
