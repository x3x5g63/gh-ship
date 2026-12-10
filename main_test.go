package main

import "testing"

func TestResolveVersion(t *testing.T) {
	orig := version
	t.Cleanup(func() { version = orig })

	version = "v1.0.0"
	if got := resolveVersion(); got != "v1.0.0" {
		t.Fatalf("resolveVersion() with ldflags = %q, want v1.0.0", got)
	}

	version = "dev"
	if got := resolveVersion(); got == "" {
		t.Fatal("resolveVersion() returned empty string")
	}
}
