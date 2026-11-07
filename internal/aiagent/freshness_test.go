package aiagent

import (
	"strings"
	"testing"
)

func surveyed(t *testing.T, root string) {
	t.Helper()
	writeFile(t, root, ConventionsFile, "# GOKUB conventions\nhandlers live in api/http\n")
	if err := WriteSnapshot(root); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}
}

func TestFreshnessMissingBeforeAnySurvey(t *testing.T) {
	state, reason := Freshness(t.TempDir())
	if state != StateMissing {
		t.Fatalf("want missing, got %s (%s)", state, reason)
	}
}

func TestFreshnessSurvivesAnEditInsideAPackage(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, "api/http/products.go", "package http\n")
	surveyed(t, root)

	writeFile(t, root, "api/http/products.go", "package http\n\nfunc Extra() {}\n")
	writeFile(t, root, "api/http/orders_test.go", "package http\n")
	if state, reason := Freshness(root); state != StateFresh {
		t.Fatalf("editing inside an existing package must not invalidate the map: %s (%s)", state, reason)
	}
}

func TestFreshnessDetectsANewPackage(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, "api/http/products.go", "package http\n")
	surveyed(t, root)

	writeFile(t, root, "internal/billing/service.go", "package billing\n")
	state, reason := Freshness(root)
	if state != StateStale {
		t.Fatalf("want stale, got %s", state)
	}
	if !strings.Contains(reason, "internal/billing") {
		t.Fatalf("the reason must name what moved, got %q", reason)
	}
}

func TestFreshnessDetectsARemovedPackageAndAModuleChange(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, "store/store.go", "package store\n")
	surveyed(t, root)

	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.23\n")
	if state, reason := Freshness(root); state != StateStale || !strings.Contains(reason, "go.mod") {
		t.Fatalf("a module change must be stale with a go.mod reason: %s (%s)", state, reason)
	}
}

func TestFreshnessUnknownWithoutASnapshot(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ConventionsFile, "# GOKUB conventions\n")
	if state, _ := Freshness(root); state != StateUnknown {
		t.Fatalf("hand-written conventions must read as unknown, got %s", state)
	}
}

func TestScanIgnoresVendoredAndGeneratedTrees(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "main.go", "package main\n")
	writeFile(t, root, "vendor/example.com/dep/dep.go", "package dep\n")
	writeFile(t, root, "node_modules/thing/thing.go", "package thing\n")
	writeFile(t, root, ".cache/cached.go", "package cached\n")
	packages, goFiles := Scan(root)
	if len(packages) != 1 || packages[0] != "." {
		t.Fatalf("only the project's own packages count, got %v", packages)
	}
	if goFiles != 1 {
		t.Fatalf("want 1 Go file, got %d", goFiles)
	}
}
