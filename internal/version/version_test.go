package version

import "testing"

func TestGet(t *testing.T) {
	got := Get()
	if got.Name != "docmost-bridge" {
		t.Fatalf("Name = %q, want docmost-bridge", got.Name)
	}
	if got.Version != Version {
		t.Fatalf("Version = %q, want %q", got.Version, Version)
	}
	if got.Commit != Commit {
		t.Fatalf("Commit = %q, want %q", got.Commit, Commit)
	}
}
