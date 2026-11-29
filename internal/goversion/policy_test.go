package goversion

import "testing"

func TestPolicy(t *testing.T) {
	for version, want := range map[string]Support{
		"1.26": Latest, "1.25": Unsupported, "1.24": Unsupported, "1.27": Future,
	} {
		if got := Classify(version); got != want {
			t.Fatalf("Classify(%q) = %q, want %q", version, got, want)
		}
	}
	if got := GoModVersion(Recommended); got != SecurityFloor {
		t.Fatalf("GoModVersion(%q) = %q, want %q", Recommended, got, SecurityFloor)
	}
	if got := GoModVersion("1.24"); got != "1.24" {
		t.Fatalf("GoModVersion(1.24) = %q", got)
	}
	for version, want := range map[string]bool{
		"1.26.11": false, "1.26.12": false, "1.26.10": true, "1.27": false, "1.27.3": false,
		"1.26.9": true, "1.26": true, "1.26rc1": true, "1.25.13": true, "1.22": true,
		"": false, "not-a-version": false,
	} {
		if got := BelowSecurityFloor(version); got != want {
			t.Fatalf("BelowSecurityFloor(%q) = %v, want %v", version, got, want)
		}
	}
	for content, want := range map[string]string{
		"module a\n\ngo 1.26.3\n":                       "1.26.3",
		"module a\n\ngo 1.26\n\ntoolchain go1.26.11\n":  "1.26.11",
		"module a\n\ngo 1.26.3\n\ntoolchain go1.26.4\n": "1.26.3",
	} {
		if got := EffectiveGoMod(content); got != want {
			t.Fatalf("EffectiveGoMod(%q) = %q, want %q", content, got, want)
		}
	}
	if err := Validate("go1.26.1"); err == nil {
		t.Fatal("patch or prefixed version was accepted")
	}
	if got := ParseGoMod("module example.com/api\n\ngo 1.25\n"); got != "1.25" {
		t.Fatalf("ParseGoMod() = %q", got)
	}
	if got := ParseGoMod("module example.com/api\n\ngo 1.25.7\n"); got != "1.25" {
		t.Fatalf("ParseGoMod(patch) = %q, want 1.25", got)
	}
}
