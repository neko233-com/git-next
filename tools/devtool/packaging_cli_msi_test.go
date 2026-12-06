// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"os"
	"strings"
	"testing"
)

func TestCLIMSIIdentifiers(t *testing.T) {
	first, err := cliMSIIdentifiers("0.1.0-go", "windows-x64")
	if err != nil {
		t.Fatal(err)
	}
	second, err := cliMSIIdentifiers("0.1.0-go", "windows-x64")
	if err != nil {
		t.Fatal(err)
	}
	if first.Asset != "git-next-0.1.0-go-windows-x64.msi" {
		t.Fatalf("asset = %q", first.Asset)
	}
	if first.Numeric != "0.1.0" || !first.Prerelease {
		t.Fatalf("numeric/prerelease = %q/%v", first.Numeric, first.Prerelease)
	}
	if first.ProductCode != second.ProductCode || !strings.HasPrefix(first.ProductCode, "{") {
		t.Fatalf("product code is not stable: %q vs %q", first.ProductCode, second.ProductCode)
	}
	if _, err = cliMSIIdentifiers("1.0.0+build", "windows-x64"); err == nil {
		t.Fatal("build metadata must not form an MSI version")
	}
	if _, err = cliMSIIdentifiers("1.0", "windows-x64"); err == nil {
		t.Fatal("two-part versions must be refused")
	}
}

func TestLeanMSIRecipeStaysSingleMachinePayload(t *testing.T) {
	data, err := os.ReadFile("../../packaging/windows/Product.Cli.wxs")
	if err != nil {
		t.Fatal(err)
	}
	recipe := string(data)
	if !strings.Contains(recipe, `Scope="perMachine"`) {
		t.Fatal("lean MSI must be per-machine")
	}
	if got := strings.Count(recipe, "<File "); got != 1 {
		t.Fatalf("lean MSI must carry exactly one file row, got %d", got)
	}
	for _, banned := range []string{"git-terminal", "git-bash", "git-lfs", "msi-worker", "update.ps1", "CustomAction"} {
		if strings.Contains(recipe, banned) {
			t.Fatalf("lean MSI recipe must not contain %q", banned)
		}
	}
}

func TestCLIMSIBudgetStaysSmall(t *testing.T) {
	if cliMSIBudget > 12<<20 {
		t.Fatalf("lean MSI budget grew to %d bytes", cliMSIBudget)
	}
}
