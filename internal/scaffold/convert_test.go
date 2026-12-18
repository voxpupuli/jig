package scaffold

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/voxpupuli/jig/v2/internal/config"
	"github.com/voxpupuli/jig/v2/internal/module"
)

func TestConvertModule(t *testing.T) {
	tmpDir := t.TempDir()

	metadataPath := filepath.Join(tmpDir, "metadata.json")
	err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "version": "0.1.0", "author": "a", "license": "l", "summary": "s", "source": "https://example.com", "dependencies": [], "requirements": [], "operatingsystem_support": [], "tags": []}`), 0644)
	if err != nil {
		t.Fatalf("Error while generating the mock metadata.json: %v", err)
	}

	err = ConvertModule(ConvertOptions{TargetDir: tmpDir})
	if err != nil {
		t.Fatalf("ConvertModule failed unexpected: %v", err)
	}

	expectedFiles := []string{
		"Gemfile",
		"Rakefile",
		filepath.Join("spec", "spec_helper.rb"),
	}

	for _, file := range expectedFiles {
		fullPath := filepath.Join(tmpDir, file)

		info, err := os.Stat(fullPath)
		if os.IsNotExist(err) {
			t.Errorf("Expected file was not created: %s", file)
			continue
		}
		if err != nil {
			t.Errorf("Error while checking file %s: %v", file, err)
			continue
		}

		if info.Size() == 0 {
			t.Errorf("File %s was created, but empty", file)
		}
	}

	if _, err := os.Stat(filepath.Join(tmpDir, config.ModuleConfigFileName)); err != nil {
		t.Errorf("expected jig.toml to be created even for an already-valid metadata.json: %v", err)
	}
}

func TestConvertModule_MissingMetadata_CreatesIt(t *testing.T) {
	tmpDir := t.TempDir()
	moduleDir := filepath.Join(tmpDir, "puppet-nftables")
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatalf("failed to create module dir: %v", err)
	}

	err := ConvertModule(ConvertOptions{
		TargetDir: moduleDir,
		ForgeUser: "puppet",
		Author:    "Jane Doe",
		License:   "Apache-2.0",
		Summary:   "manages nftables",
		Source:    "https://example.com/nftables",
	})
	if err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	meta, err := module.ReadMetadata(filepath.Join(moduleDir, "metadata.json"))
	if err != nil {
		t.Fatalf("failed to read generated metadata.json: %v", err)
	}
	if meta.Name != "puppet-nftables" {
		t.Errorf("expected name %q, got %q", "puppet-nftables", meta.Name)
	}
	if meta.Version != "0.1.0" {
		t.Errorf("expected default version, got %q", meta.Version)
	}

	if _, err := os.Stat(filepath.Join(moduleDir, config.ModuleConfigFileName)); err != nil {
		t.Errorf("expected jig.toml to be created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "Gemfile")); err != nil {
		t.Errorf("expected Gemfile to be created: %v", err)
	}
}

func TestConvertModule_MissingMetadata_UsesModulefile(t *testing.T) {
	tmpDir := t.TempDir()
	moduleDir := filepath.Join(tmpDir, "whatever-name")
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatalf("failed to create module dir: %v", err)
	}

	modulefile := `name    'binford2k-demo'
version '2.3.4'
author  'Binford Tools'
license 'MIT'
summary 'A demo module'
dependency 'puppetlabs/stdlib', '>= 3.2.0 < 5.0.0'
`
	if err := os.WriteFile(filepath.Join(moduleDir, "Modulefile"), []byte(modulefile), 0644); err != nil {
		t.Fatalf("failed to write Modulefile: %v", err)
	}

	mf, err := ParseModulefile(filepath.Join(moduleDir, "Modulefile"))
	if err != nil {
		t.Fatalf("ParseModulefile failed: %v", err)
	}
	forgeUser, name := SplitForgeName(mf.Name)

	err = ConvertModule(ConvertOptions{
		TargetDir:     moduleDir,
		ForgeUser:     forgeUser,
		Name:          name,
		Author:        mf.Author,
		License:       mf.License,
		Summary:       mf.Summary,
		Version:       mf.Version,
		Dependencies:  mf.Dependencies,
		HasModulefile: true,
	})
	if err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	meta, err := module.ReadMetadata(filepath.Join(moduleDir, "metadata.json"))
	if err != nil {
		t.Fatalf("failed to read generated metadata.json: %v", err)
	}
	if meta.Name != "binford2k-demo" {
		t.Errorf("expected name %q, got %q", "binford2k-demo", meta.Name)
	}
	if meta.Version != "2.3.4" {
		t.Errorf("expected version %q, got %q", "2.3.4", meta.Version)
	}
	if meta.Author != "Binford Tools" {
		t.Errorf("expected author %q, got %q", "Binford Tools", meta.Author)
	}
	if len(meta.Dependencies) != 1 || meta.Dependencies[0].Name != "puppetlabs-stdlib" {
		t.Errorf("expected one dependency on puppetlabs-stdlib, got %+v", meta.Dependencies)
	}

	if _, err := os.Stat(filepath.Join(moduleDir, "Modulefile")); err != nil {
		t.Errorf("Modulefile should be left in place: %v", err)
	}
}

func TestConvertModule_InvalidJSON_Stops(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{not valid json`), 0644); err != nil {
		t.Fatalf("failed to write broken metadata.json: %v", err)
	}

	err := ConvertModule(ConvertOptions{TargetDir: tmpDir})
	if err == nil {
		t.Fatal("expected an error for invalid JSON, got none")
	}

	if _, statErr := os.Stat(filepath.Join(tmpDir, "Gemfile")); !os.IsNotExist(statErr) {
		t.Error("Gemfile should not be written when metadata.json fails to parse")
	}
}

func TestConvertModule_RepairsPartialMetadata(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "author": "a", "license": "l", "summary": "s", "source": "https://example.com"}`), 0644); err != nil {
		t.Fatalf("failed to write partial metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	meta, err := module.ReadMetadata(metadataPath)
	if err != nil {
		t.Fatalf("failed to read repaired metadata.json: %v", err)
	}
	if meta.Version != "0.1.0" {
		t.Errorf("expected version to default to 0.1.0, got %q", meta.Version)
	}
	if meta.Dependencies == nil {
		t.Error("expected dependencies to default to an empty list, not nil")
	}
	if meta.Author != "a" {
		t.Errorf("existing author should not be overwritten, got %q", meta.Author)
	}

	before, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("second ConvertModule run failed: %v", err)
	}
	after, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read metadata.json: %v", err)
	}
	if string(before) != string(after) {
		t.Error("running convert twice should be a no-op on metadata.json")
	}
}

// Regression test for a module with an existing metadata.json carrying a
// jig 1.x template-url: ConvertModule takes the repair path, not create, and
// repair's own warning tells the user to move template-url into jig.toml's
// [template] section -- so jig.toml must actually exist afterward. The
// jig.toml scaffolding used to live only in the create path.
func TestConvertModule_RepairPath_CreatesJigToml(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	original := `{
  "name": "acme-demopdk",
  "version": "0.1.0",
  "author": "root",
  "license": "Apache-2.0",
  "summary": "s",
  "source": "https://example.com",
  "dependencies": [],
  "requirements": [],
  "operatingsystem_support": [],
  "template-url": "https://github.com/puppetlabs/pdk-templates"
}`
	if err := os.WriteFile(metadataPath, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	if _, err := os.Stat(filepath.Join(tmpDir, config.ModuleConfigFileName)); err != nil {
		t.Errorf("expected jig.toml to be created by the repair path too: %v", err)
	}
}

// Fields jig doesn't model (a PDK-era pdk-version, say) must survive repair
// untouched, not be silently dropped when the file is rewritten.
func TestConvertModule_RepairPreservesUnknownKeys(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	original := `{
  "name": "test-module",
  "author": "a",
  "license": "l",
  "summary": "s",
  "source": "https://example.com",
  "pdk-version": "3.0.0",
  "data_provider": "function"
}`
	if err := os.WriteFile(metadataPath, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	repaired, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read repaired metadata.json: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(repaired, &raw); err != nil {
		t.Fatalf("repaired metadata.json is not valid JSON: %v", err)
	}

	if v, ok := raw["pdk-version"]; !ok || strings.Trim(string(v), `"`) != "3.0.0" {
		t.Errorf("expected pdk-version to survive repair, got %v (present: %v)", v, ok)
	}
	if v, ok := raw["data_provider"]; !ok || strings.Trim(string(v), `"`) != "function" {
		t.Errorf("expected data_provider to survive repair, got %v (present: %v)", v, ok)
	}
	if _, ok := raw["version"]; !ok {
		t.Error("expected version to have been defaulted in")
	}
}

// Regression test for issue #97: PDK writes template-url and template-ref
// alongside pdk-version for its own `pdk update` bookkeeping. Those aren't
// jig 1.x template settings, so convert must not tell the user to move them
// into jig.toml, and must leave them in metadata.json.
func TestConvertModule_PDKTemplateKeysNotWarned(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	original := `{
  "name": "acme-demopdk",
  "version": "0.1.0",
  "author": "root",
  "license": "Apache-2.0",
  "summary": "s",
  "source": "https://example.com",
  "dependencies": [],
  "requirements": [],
  "operatingsystem_support": [],
  "tags": [],
  "pdk-version": "3.0.0",
  "template-url": "pdk-default#3.0.0",
  "template-ref": "tags/3.0.0-0-g1234567"
}`
	if err := os.WriteFile(metadataPath, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}

	var out strings.Builder
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, Out: &out}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}
	if strings.Contains(out.String(), "template settings") {
		t.Errorf("expected no template-settings warning for PDK metadata, got:\n%s", out.String())
	}

	after, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read metadata.json: %v", err)
	}
	for _, key := range []string{"pdk-version", "template-url", "template-ref"} {
		if !strings.Contains(string(after), `"`+key+`"`) {
			t.Errorf("expected %s to be left in metadata.json", key)
		}
	}
}

// The pre-2014 Puppet Forge metadata format allowed operatingsystem_support
// to be a bare list of OS names (voxpupuli/puppet-collectd v2.0.0 is a real
// module that still ships this). It must be modernized to the current
// object list, not crash convert with a raw json.Unmarshal type error.
func TestConvertModule_RepairModernizesBareOperatingSystemSupport(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	original := `{
  "name": "test-module",
  "author": "a",
  "license": "l",
  "summary": "s",
  "source": "https://example.com",
  "operatingsystem_support": ["Debian", "RedHat"]
}`
	if err := os.WriteFile(metadataPath, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	meta, err := module.ReadMetadata(metadataPath)
	if err != nil {
		t.Fatalf("failed to read repaired metadata.json: %v", err)
	}
	if len(meta.OperatingSystem) != 2 || meta.OperatingSystem[0].Name != "Debian" || meta.OperatingSystem[1].Name != "RedHat" {
		t.Errorf("expected operatingsystem_support modernized to [Debian, RedHat], got %+v", meta.OperatingSystem)
	}
}

// Repairing a two-key omission shouldn't rewrite every other key's position:
// json.Marshal on a plain map alphabetizes, which turns a minimal fix into a
// full-file diff.
func TestConvertModule_RepairPreservesKeyOrder(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	original := `{
  "name": "test-module",
  "version": "1.0.0",
  "author": "a",
  "license": "l",
  "summary": "s",
  "source": "https://example.com",
  "dependencies": []
}`
	if err := os.WriteFile(metadataPath, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	repaired, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read repaired metadata.json: %v", err)
	}

	obj, err := newOrderedObject(repaired)
	if err != nil {
		t.Fatalf("repaired metadata.json is not a valid JSON object: %v", err)
	}
	var gotKeys []string
	for _, f := range obj.fields {
		gotKeys = append(gotKeys, f.Key)
	}
	want := []string{"name", "version", "author", "license", "summary", "source", "dependencies", "requirements", "operatingsystem_support", "tags"}
	if !reflect.DeepEqual(gotKeys, want) {
		t.Errorf("key order:\n got  %v\n want %v", gotKeys, want)
	}
}

// A version_requirement like ">= 3.0.0" must survive repair byte-for-byte.
// Regression test: marshaling the preserved raw bytes through
// json.MarshalIndent (rather than an Encoder with SetEscapeHTML(false))
// would silently mangle the "<"/">"/"&" characters into \u unicode escapes.
func TestConvertModule_RepairDoesNotHTMLEscapePreservedValues(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	original := `{
  "name": "test-module",
  "version": "1.0.0",
  "author": "a",
  "license": "l",
  "summary": "s",
  "source": "https://example.com",
  "dependencies": [
    {"name": "puppetlabs-stdlib", "version_requirement": ">= 3.0.0 < 5.0.0"}
  ]
}`
	if err := os.WriteFile(metadataPath, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}

	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	repaired, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read repaired metadata.json: %v", err)
	}
	if !strings.Contains(string(repaired), ">= 3.0.0 < 5.0.0") {
		t.Errorf("expected version_requirement to survive unescaped, got:\n%s", repaired)
	}
	// Built from parts so this source file doesn't itself contain a literal
	// backslash-u escape sequence: json.Marshal's default HTML escaping
	// would turn '>' into a 6-character "\" + "u003e" sequence.
	backslash := string(rune(0x5c))
	if strings.Contains(string(repaired), backslash+"u003e") || strings.Contains(string(repaired), backslash+"u003c") {
		t.Errorf("version_requirement was HTML-escaped, got:\n%s", repaired)
	}
}

// Regression test for issue #93: a stock `pdk new module` checkout ships a
// Gemfile.lock that resolves PDK's Gemfile, not the one convert just wrote.
// Left in place, the first `bundle install` after convert fails resolving a
// lockfile for a Gemfile that no longer exists.
func TestConvertModule_RemovesStaleGemfileLock(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "version": "0.1.0", "author": "a", "license": "l", "summary": "s", "source": "https://example.com", "dependencies": [], "requirements": [], "operatingsystem_support": [], "tags": []}`), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}
	lockPath := filepath.Join(tmpDir, "Gemfile.lock")
	if err := os.WriteFile(lockPath, []byte("GEM\n  remote: https://rubygems.org/\n"), 0644); err != nil {
		t.Fatalf("failed to write Gemfile.lock: %v", err)
	}

	var out strings.Builder
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, Out: &out}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Error("expected stale Gemfile.lock to be removed")
	}
	if !strings.Contains(out.String(), "removed "+lockPath) {
		t.Errorf("expected output to mention removing Gemfile.lock, got: %q", out.String())
	}
}

// Dry-run must report the Gemfile.lock removal without actually touching it,
// consistent with every other change ConvertModule makes.
func TestConvertModule_DryRunDoesNotRemoveGemfileLock(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "version": "0.1.0", "author": "a", "license": "l", "summary": "s", "source": "https://example.com", "dependencies": [], "requirements": [], "operatingsystem_support": [], "tags": []}`), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}
	lockPath := filepath.Join(tmpDir, "Gemfile.lock")
	if err := os.WriteFile(lockPath, []byte("GEM\n"), 0644); err != nil {
		t.Fatalf("failed to write Gemfile.lock: %v", err)
	}

	var out strings.Builder
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, DryRun: true, Out: &out}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	if _, err := os.Stat(lockPath); err != nil {
		t.Error("dry-run should not remove Gemfile.lock")
	}
	if !strings.Contains(out.String(), "would remove "+lockPath) {
		t.Errorf("expected dry-run output to describe removing Gemfile.lock, got: %q", out.String())
	}
}

// The remaining PDK-era files are left in place. Those the new toolchain
// still reads (.fixtures.yml, .rubocop.yml, ...) must be flagged as still in
// use rather than reported as safe to remove; only the PDK-only ones are.
func TestConvertModule_WarnsAboutRemainingPDKArtifacts(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "version": "0.1.0", "author": "a", "license": "l", "summary": "s", "source": "https://example.com", "dependencies": [], "requirements": [], "operatingsystem_support": [], "tags": []}`), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}
	stillUsed := []string{".fixtures.yml", ".rubocop.yml", ".puppet-lint.rc", ".sync.yml"}
	removable := []string{".pdkignore"}
	for _, name := range append(append([]string{}, stillUsed...), removable...) {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte("x"), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	var out strings.Builder
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, Out: &out}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	var safeLine string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "safe to remove") {
			safeLine = line
		}
	}
	for _, name := range stillUsed {
		if _, err := os.Stat(filepath.Join(tmpDir, name)); err != nil {
			t.Errorf("expected %s to be left in place, got: %v", name, err)
		}
		if !strings.Contains(out.String(), "note: "+name+" is still read by") {
			t.Errorf("expected a note that %s is still used, got: %q", name, out.String())
		}
		if strings.Contains(safeLine, name) {
			t.Errorf("%s is still used and must not be reported as safe to remove: %q", name, safeLine)
		}
	}
	for _, name := range removable {
		if _, err := os.Stat(filepath.Join(tmpDir, name)); err != nil {
			t.Errorf("expected %s to be left in place, got: %v", name, err)
		}
		if !strings.Contains(safeLine, name) {
			t.Errorf("expected %s to be reported as safe to remove, got: %q", name, out.String())
		}
	}
}

// A Gemfile, Rakefile, or spec_helper.rb that differs from jig's template may
// hold customization, so convert must save it to a .orig backup before
// overwriting it -- and never clobber a backup an earlier convert made.
func TestConvertModule_BacksUpCustomizedFiles(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "version": "0.1.0", "author": "a", "license": "l", "summary": "s", "source": "https://example.com", "dependencies": [], "requirements": [], "operatingsystem_support": [], "tags": []}`), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}
	gemfile := filepath.Join(tmpDir, "Gemfile")
	if err := os.WriteFile(gemfile, []byte("gem 'beaker'\n"), 0644); err != nil {
		t.Fatalf("failed to write Gemfile: %v", err)
	}
	if err := os.WriteFile(gemfile+".orig", []byte("earlier backup\n"), 0644); err != nil {
		t.Fatalf("failed to write Gemfile.orig: %v", err)
	}

	var out strings.Builder
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, Out: &out}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	if got, _ := os.ReadFile(gemfile + ".orig"); string(got) != "earlier backup\n" {
		t.Errorf("an existing Gemfile.orig must not be overwritten, got: %q", got)
	}
	if got, err := os.ReadFile(gemfile + ".orig.1"); err != nil || string(got) != "gem 'beaker'\n" {
		t.Errorf("expected the customized Gemfile saved to Gemfile.orig.1, got %q (%v)", got, err)
	}
	if !strings.Contains(out.String(), "saved to "+gemfile+".orig.1") {
		t.Errorf("expected output to report the backup, got: %q", out.String())
	}
	if got, _ := os.ReadFile(gemfile); strings.Contains(string(got), "beaker") {
		t.Error("expected Gemfile to be replaced with jig's template")
	}

	// Running again finds files that already match the template: nothing
	// more to back up.
	out.Reset()
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, Out: &out}); err != nil {
		t.Fatalf("second ConvertModule failed unexpectedly: %v", err)
	}
	if strings.Contains(out.String(), "saved to") {
		t.Errorf("expected no backups on a second run, got: %q", out.String())
	}
}

// Dry-run must name the backup it would make without writing it.
func TestConvertModule_DryRunReportsBackup(t *testing.T) {
	tmpDir := t.TempDir()
	metadataPath := filepath.Join(tmpDir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{"name": "test-module", "version": "0.1.0", "author": "a", "license": "l", "summary": "s", "source": "https://example.com", "dependencies": [], "requirements": [], "operatingsystem_support": [], "tags": []}`), 0644); err != nil {
		t.Fatalf("failed to write metadata.json: %v", err)
	}
	rakefile := filepath.Join(tmpDir, "Rakefile")
	if err := os.WriteFile(rakefile, []byte("task :custom\n"), 0644); err != nil {
		t.Fatalf("failed to write Rakefile: %v", err)
	}

	var out strings.Builder
	if err := ConvertModule(ConvertOptions{TargetDir: tmpDir, DryRun: true, Out: &out}); err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	if _, err := os.Stat(rakefile + ".orig"); !os.IsNotExist(err) {
		t.Error("dry-run should not write Rakefile.orig")
	}
	if !strings.Contains(out.String(), "would be saved to "+rakefile+".orig") {
		t.Errorf("expected dry-run output to describe the backup, got: %q", out.String())
	}
}

func TestConvertModule_DryRunChangesNothing(t *testing.T) {
	tmpDir := t.TempDir()
	moduleDir := filepath.Join(tmpDir, "puppet-nftables")
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatalf("failed to create module dir: %v", err)
	}

	var out strings.Builder
	err := ConvertModule(ConvertOptions{
		TargetDir: moduleDir,
		ForgeUser: "puppet",
		Author:    "Jane Doe",
		License:   "Apache-2.0",
		DryRun:    true,
		Out:       &out,
	})
	if err != nil {
		t.Fatalf("ConvertModule failed unexpectedly: %v", err)
	}

	if _, err := os.Stat(filepath.Join(moduleDir, "metadata.json")); !os.IsNotExist(err) {
		t.Error("dry-run should not create metadata.json")
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "Gemfile")); !os.IsNotExist(err) {
		t.Error("dry-run should not create Gemfile")
	}
	if !strings.Contains(out.String(), "would create") {
		t.Errorf("expected dry-run output to describe what would be created, got: %q", out.String())
	}
}

// starterPaths are the files convert adds only when they're missing.
var starterPaths = []string{"README.md", "CHANGELOG.md", ".rubocop.yml", "hiera.yaml", "data/common.yaml"}

func TestConvertModule_AddsMissingStarterFiles(t *testing.T) {
	moduleDir := makeModuleDir(t, "myuser", "mymodule")

	var out strings.Builder
	opts := ConvertOptions{TargetDir: moduleDir, Out: &out, DryRun: true}
	if err := ConvertModule(opts); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	for _, name := range starterPaths {
		path := filepath.Join(moduleDir, name)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("dry run should not create %s", name)
		}
		if !strings.Contains(out.String(), "would create "+path+"\n") {
			t.Errorf("dry run should report %s, got: %q", name, out.String())
		}
	}

	out.Reset()
	opts.DryRun = false
	if err := ConvertModule(opts); err != nil {
		t.Fatalf("convert: %v", err)
	}
	for _, name := range starterPaths {
		if readModuleFile(t, moduleDir, name) == "" {
			t.Errorf("%s is empty", name)
		}
	}
	if got := readModuleFile(t, moduleDir, "README.md"); !strings.HasPrefix(got, "# mymodule\n") {
		t.Errorf("README.md should be titled with the module name, got %q", got[:40])
	}
	if strings.Contains(out.String(), "note: .rubocop.yml") {
		t.Errorf("a .rubocop.yml jig just created is not a PDK leftover, got: %q", out.String())
	}

	out.Reset()
	if err := ConvertModule(opts); err != nil {
		t.Fatalf("second convert: %v", err)
	}
	if strings.Contains(out.String(), "inherit_gem") || strings.Contains(out.String(), "created") {
		t.Errorf("second convert should have nothing to add or suggest, got: %q", out.String())
	}
}

func TestConvertModule_KeepsExistingStarterFiles(t *testing.T) {
	moduleDir := makeModuleDir(t, "myuser", "mymodule")
	existing := []string{"readme.markdown", "CHANGELOG", ".rubocop.yml", "hiera.yaml"}
	for _, name := range existing {
		writeModuleFile(t, moduleDir, name, "mine\n")
	}

	if err := ConvertModule(ConvertOptions{TargetDir: moduleDir, Out: &strings.Builder{}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, name := range existing {
		if got := readModuleFile(t, moduleDir, name); got != "mine\n" {
			t.Errorf("%s was changed to %q", name, got)
		}
	}
	for _, name := range []string{"README.md", "CHANGELOG.md", "data/common.yaml"} {
		if _, err := os.Stat(filepath.Join(moduleDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s should not be added alongside an existing equivalent", name)
		}
	}
}

// Data without a hiera.yaml gets the hiera.yaml but keeps its values.
func TestConvertModule_KeepsExistingHieraData(t *testing.T) {
	moduleDir := makeModuleDir(t, "myuser", "mymodule")
	writeModuleFile(t, moduleDir, "data/common.yaml", "mymodule::a: 1\n")

	if err := ConvertModule(ConvertOptions{TargetDir: moduleDir, Out: &strings.Builder{}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	readModuleFile(t, moduleDir, "hiera.yaml")
	if got := readModuleFile(t, moduleDir, "data/common.yaml"); got != "mymodule::a: 1\n" {
		t.Errorf("data/common.yaml was changed to %q", got)
	}
}

func TestConvertModule_RendersRakefileWithModuleData(t *testing.T) {
	moduleDir := makeModuleDir(t, "myuser", "mymodule")
	if err := ConvertModule(ConvertOptions{TargetDir: moduleDir, Out: &strings.Builder{}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := readModuleFile(t, moduleDir, "Rakefile")
	if strings.Contains(got, "<no value>") || !strings.Contains(got, "'myuser-mymodule'") {
		t.Errorf("Rakefile not rendered with the module's metadata: %q", got)
	}
}

func TestConvertModule_RecordsJigVersion(t *testing.T) {
	moduleDir := makeModuleDir(t, "myuser", "mymodule")
	// A template variable of the same name must not be mistaken for it.
	original := "# keep me\n[template.vars]\nversion = \"mine\"\n"
	writeModuleFile(t, moduleDir, config.ModuleConfigFileName, original)

	var out strings.Builder
	convert := func(version string, dryRun bool) string {
		t.Helper()
		out.Reset()
		if err := ConvertModule(ConvertOptions{TargetDir: moduleDir, Out: &out, JigVersion: version, DryRun: dryRun}); err != nil {
			t.Fatalf("convert with %s: %v", version, err)
		}
		return readModuleFile(t, moduleDir, config.ModuleConfigFileName)
	}

	if got := convert("2.1.0", true); got != original {
		t.Errorf("dry run changed jig.toml: %q", got)
	}
	if !strings.Contains(out.String(), "would update [jig] in") {
		t.Errorf("dry run should report the update, got: %q", out.String())
	}
	if got, want := convert("2.1.0", false), original+"\n[jig]\nversion = \"2.1.0\"\n"; got != want {
		t.Errorf("first convert: got %q, want %q", got, want)
	}
	convert("2.1.0", false)
	if strings.Contains(out.String(), "updated") {
		t.Errorf("same version must not update jig.toml, got: %q", out.String())
	}
	if got, want := convert("2.2.0", false), original+"\n[jig]\nversion = \"2.2.0\"\n"; got != want {
		t.Errorf("newer version: got %q, want %q", got, want)
	}
}
