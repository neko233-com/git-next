// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// cliMSIBudget caps the single Windows installer. The pure Go CLI is about
// 11 MiB uncompressed; an MSI above this budget means non-CLI payload was
// bundled again. The current MSI is about 3.6 MiB.
const cliMSIBudget = 12 << 20

// cliMSIUpgradeCode is the stable identity of the lean per-machine product.
// It is deliberately distinct from the retired full-runtime MSI identities.
const cliMSIUpgradeCode = "{5C0E7B3A-2D4F-4B71-9A8E-3F6D1C2B7E90}"

func init() {
	register("package-windows", "Build the single unsigned per-machine MSI from the pure Go CLI", "binary wix output-dir platform? source-commit? allow-experimental-local?", packageWindows)
}

type cliMSIIdentity struct {
	Version     string
	Numeric     string
	Prerelease  bool
	Asset       string
	ProductCode string
}

// cliMSIIdentifiers derives the asset name and MSI identities from the
// version the binary itself reports, so the installer can never claim a
// version the packaged client does not print.
func cliMSIIdentifiers(version, platform string) (cliMSIIdentity, error) {
	numeric, prerelease, err := msiVersion(version)
	if err != nil {
		return cliMSIIdentity{}, fmt.Errorf("client version %q cannot form an MSI version", version)
	}
	return cliMSIIdentity{
		Version:     version,
		Numeric:     numeric,
		Prerelease:  prerelease,
		Asset:       "git-next-" + version + "-" + platform + ".msi",
		ProductCode: uuid5MSI("cli/" + version + "/" + platform),
	}, nil
}

func packageWindows(a *app, o options) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("lean MSI compilation requires Windows")
	}
	if err := o.require("binary", "wix", "output-dir"); err != nil {
		return err
	}
	platform := o.value("platform", "windows-x64")
	if platform != "windows-x64" {
		return fmt.Errorf("the lean installer is x64 only; refusing platform %q", platform)
	}
	binary, err := absolute(o.get("binary"))
	if err != nil {
		return err
	}
	st, err := os.Stat(binary)
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("missing CLI binary: %s", binary)
	}
	machine, _, err := peInfo(binary)
	if err != nil {
		return err
	}
	if machine != peMachine(platform) {
		return fmt.Errorf("CLI binary architecture mismatch")
	}
	raw, err := a.mustRun(binary, "version", "--json")
	if err != nil {
		return err
	}
	var identity record
	if err = json.Unmarshal(raw, &identity); err != nil {
		return err
	}
	if stringValue(identity, "product") != "git-next" || stringValue(identity, "implementation") != "go" ||
		truth(identity, "external_git_fallback") || truth(identity, "external_ssh_fallback") ||
		truth(identity, "native_git_linked") {
		return fmt.Errorf("unrecognized pure Go CLI identity")
	}
	ids, err := cliMSIIdentifiers(stringValue(identity, "version"), platform)
	if err != nil {
		return err
	}

	wix, err := absolute(o.get("wix"))
	if err != nil {
		return err
	}
	environment := append(os.Environ(), "DOTNET_ROLL_FORWARD=Major")
	raw, err = commandAt(a.root, environment, wix, "--version")
	if err != nil {
		return err
	}
	toolVersion := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(toolVersion, "5.0.2+") {
		return fmt.Errorf("pinned WiX 5.0.2 required")
	}

	output, err := absolute(o.get("output-dir"))
	if err != nil {
		return err
	}
	if err = os.MkdirAll(output, 0755); err != nil {
		return err
	}
	destination := filepath.Join(output, ids.Asset)
	receiptPath := strings.TrimSuffix(destination, ".msi") + ".receipt.json"
	if exists(destination) || exists(receiptPath) {
		return fmt.Errorf("refusing MSI/receipt overwrite")
	}

	wxs := a.path("packaging/windows/Product.Cli.wxs")
	wxsHash, err := digest(wxs)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "git-next-cli-msi-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	defines := map[string]string{
		"MsiVersion":  ids.Numeric,
		"ProductCode": ids.ProductCode,
		"UpgradeCode": cliMSIUpgradeCode,
		"Platform":    platform,
		"ExePath":     binary,
		"LicenseRtf":  a.path("packaging/windows/License.rtf"),
	}
	args := []string{"build", wxs, "-arch", "x64", "-pdbtype", "none",
		"-ext", "WixToolset.UI.wixext",
		"-intermediatefolder", filepath.Join(stage, "obj"), "-o", filepath.Join(stage, ids.Asset)}
	keys := make([]string, 0, len(defines))
	for key := range defines {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		args = append(args, "-d", key+"="+defines[key])
	}
	if _, err = commandAt(a.root, environment, wix, args...); err != nil {
		return err
	}
	staged := filepath.Join(stage, ids.Asset)
	if err = checkCompiledCLIMSI(staged, st.Size()); err != nil {
		return err
	}
	if after, e := digest(wxs); e != nil || after != wxsHash {
		return fmt.Errorf("lean MSI recipe changed during compilation")
	}
	msi, err := os.Stat(staged)
	if err != nil {
		return err
	}
	if msi.Size() > cliMSIBudget {
		return fmt.Errorf("lean MSI is %d bytes; budget is %d bytes", msi.Size(), cliMSIBudget)
	}
	if err = copyFile(staged, destination); err != nil {
		return err
	}
	sha, err := digest(destination)
	if err != nil {
		return err
	}
	result := record{
		"status":                        "built-not-accepted",
		"asset":                         ids.Asset,
		"sha256":                        sha,
		"size":                          msi.Size(),
		"version":                       ids.Version,
		"msi_version":                   ids.Numeric,
		"platform":                      platform,
		"install_scope":                 "machine",
		"product_code":                  ids.ProductCode,
		"upgrade_code":                  cliMSIUpgradeCode,
		"payload_files":                 1,
		"payload_bytes":                 st.Size(),
		"size_budget_bytes":             cliMSIBudget,
		"signed":                        false,
		"wix_version":                   toolVersion,
		"wix_recipe_sha256":             wxsHash,
		"product_executed":              true,
		"installation_runtime_accepted": false,
	}
	if commit := o.get("source-commit"); commit != "" {
		result["source_commit"] = commit
	}
	if err = writeNewJSON(receiptPath, result); err != nil {
		return err
	}
	return a.json(result)
}

// checkCompiledCLIMSI re-reads the compiled database: exactly one payload
// file, per-machine scope, Program Files target, and one system PATH entry.
func checkCompiledCLIMSI(path string, binarySize int64) error {
	database, err := openMSI(path)
	if err != nil {
		return err
	}
	defer closeMSI(database)
	files, err := queryMSI(database, "SELECT FileName, FileSize FROM File")
	if err != nil {
		return err
	}
	if len(files) != 1 || len(files[0]) != 2 {
		return fmt.Errorf("compiled MSI has %d payload files; expected exactly 1", len(files))
	}
	if !strings.EqualFold(files[0][0], "git.exe") || files[0][1] != strconv.FormatInt(binarySize, 10) {
		return fmt.Errorf("compiled MSI payload is not the exact git.exe")
	}
	properties, err := queryMSI(database, "SELECT Value FROM Property WHERE Property='ALLUSERS'")
	if err != nil {
		return err
	}
	if len(properties) != 1 || properties[0][0] != "1" {
		return fmt.Errorf("compiled MSI is not per-machine")
	}
	directories, err := queryMSI(database, "SELECT Directory_Parent FROM Directory WHERE Directory='INSTALLFOLDER'")
	if err != nil {
		return err
	}
	if len(directories) != 1 || directories[0][0] != "ProgramFiles64Folder" {
		return fmt.Errorf("compiled MSI does not install under Program Files")
	}
	environment, err := queryMSI(database, "SELECT Name, Value FROM Environment")
	if err != nil {
		return err
	}
	if len(environment) != 1 || len(environment[0]) != 2 ||
		!strings.HasSuffix(strings.ToUpper(environment[0][0]), "PATH") ||
		!strings.Contains(environment[0][1], "[BINDIR]") {
		return fmt.Errorf("compiled MSI lacks the single system PATH entry")
	}
	return nil
}
