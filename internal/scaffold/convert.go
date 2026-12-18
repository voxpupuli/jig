// SPDX-License-Identifier: GPL-3.0-or-later
package scaffold

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/voxpupuli/jig/v2/internal/config"
	"github.com/voxpupuli/jig/v2/internal/module"
	"github.com/voxpupuli/jig/v2/internal/template"
)

// staleLockFiles are lockfiles tied to the Gemfile convert just replaced --
// they describe a dependency set that no longer matches it, so the next
// `bundle install` would trip over a stale lock rather than resolving fresh.
var staleLockFiles = []string{"Gemfile.lock"}

// pdkArtifacts are PDK-era files convert doesn't touch. Each is either still
// read by the voxpupuli-test toolchain convert switches the module to (so it
// may hold customization worth keeping), or used only by PDK itself or an
// editor and safe to remove. UsedBy names the tool that still reads it, or
// is empty for one that's safe to remove; Hint is extra advice for adapting
// it to the new toolchain.
var pdkArtifacts = []struct {
	Name   string
	UsedBy string
	Hint   string
	// HintDone is text whose presence in the file means Hint was followed.
	HintDone string
}{
	{Name: ".fixtures.yml", UsedBy: "rspec-puppet (rake spec_prep)"},
	{Name: ".rubocop.yml", UsedBy: "rubocop", Hint: "add `inherit_gem: { voxpupuli-test: rubocop.yml }` to build on voxpupuli-test's baseline", HintDone: "voxpupuli-test"},
	{Name: ".puppet-lint.rc", UsedBy: "puppet-lint"},
	{Name: ".sync.yml", UsedBy: "modulesync (jig msync), if you use it"},
	{Name: ".pdkignore"},
	{Name: ".vscode"},
}

// ConvertOptions controls ConvertModule. The metadata fields are only used
// when metadata.json is missing from TargetDir, to seed the one jig creates;
// when metadata.json already exists (valid or repairable) they are ignored.
type ConvertOptions struct {
	TargetDir string
	DryRun    bool
	// Out receives progress messages; defaults to os.Stdout.
	Out io.Writer

	ForgeUser    string
	Name         string
	Author       string
	License      string
	Summary      string
	Source       string
	ProjectPage  string
	Version      string
	Dependencies []module.Dependency

	// HasModulefile records whether the options above were pre-filled from a
	// Modulefile, so ConvertModule can warn that it's no longer needed.
	HasModulefile bool

	// TemplateURL and TemplateRef name the remote template repository given
	// on the command line, if any; they are recorded in jig.toml's
	// [template] section. No commit is recorded: convert renders nothing
	// from that repository, and the next jig renew records the commit it
	// renders from.
	TemplateURL string
	TemplateRef string
	// Manifest is the template source's jig-template.toml and FlagVars the
	// --template-var values, already coerced to their declared types.
	Manifest template.Manifest
	FlagVars map[string]any
	// GlobalVars returns the user config layers for a module (see
	// config.Config.GlobalTemplateVars); nil means none.
	GlobalVars func(author, module string) ([]map[string]any, error)

	// JigVersion is recorded in jig.toml's [jig] section as the version
	// that converted the module; empty records nothing.
	JigVersion string
}

// ConvertModule brings an existing module onto the toolchain jig's other
// commands expect: it ensures metadata.json exists and is at least minimally
// valid (creating or repairing it as needed), ensures jig.toml exists and
// records the jig version, template source, and resolved template variables,
// (re)writes Gemfile, Rakefile, and spec/spec_helper.rb from jig's embedded
// templates, and adds the starter files a new module gets (README.md,
// hiera.yaml, ...) where the module has none.
func ConvertModule(opts ConvertOptions) error {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	metadataPath := filepath.Join(opts.TargetDir, "metadata.json")
	switch _, err := os.Stat(metadataPath); {
	case err == nil:
		if err := repairMetadata(metadataPath, opts.DryRun, out); err != nil {
			return err
		}
	case os.IsNotExist(err):
		if err := createMetadata(opts, metadataPath, out); err != nil {
			return err
		}
	default:
		return fmt.Errorf("failed to stat %s: %w", metadataPath, err)
	}

	// jig.toml is jig's own config file, independent of whether
	// metadata.json needed to be created or repaired -- a module with a
	// perfectly valid but pre-jig.toml metadata.json needs one too, and
	// repair's own "move template-url to [template] in jig.toml" warning
	// only makes sense if that file actually exists afterward.
	data, err := convertTemplateData(opts)
	if err != nil {
		return err
	}
	if err := writeJigToml(opts, data, out); err != nil {
		return err
	}

	filesToUpdate := []struct {
		TemplatePath string
		DestPath     string
	}{
		{TemplatePath: "module/Gemfile", DestPath: "Gemfile"},
		{TemplatePath: "module/Rakefile", DestPath: "Rakefile"},
		{TemplatePath: "module/spec/spec_helper.rb", DestPath: filepath.Join("spec", "spec_helper.rb")},
	}

	renderer := template.NewRenderer()

	for _, f := range filesToUpdate {
		fullDestPath := filepath.Join(opts.TargetDir, f.DestPath)

		content, err := renderer.Render(f.TemplatePath, data)
		if err != nil {
			return fmt.Errorf("error while parsing template %s: %w", f.TemplatePath, err)
		}

		if err := writeConvertedFile(fullDestPath, content, opts.DryRun, out); err != nil {
			return err
		}
	}

	if err := removeStaleLockFiles(opts.TargetDir, opts.DryRun, out); err != nil {
		return err
	}
	// Before adding files, so a .rubocop.yml jig is about to create isn't
	// reported as a PDK leftover.
	warnAboutPDKArtifacts(opts.TargetDir, out)

	return addStarterFiles(opts.TargetDir, renderer, data, opts.DryRun, out)
}

// starterFiles are the files a new module gets that convert adds only when
// the module has no equivalent; an existing one is never touched. Each group
// is added as a whole or not at all: data/common.yaml is only meaningful to
// the hiera.yaml jig ships, while an existing hiera.yaml may keep its data
// elsewhere.
var starterFiles = []struct {
	// Files are paths relative to both the module root and the module/
	// template tree. The first one is what decides whether the module
	// already has an equivalent.
	Files []string
	// AnyExtension also accepts the first file's name with any extension,
	// in any case (README, readme.markdown) as an equivalent.
	AnyExtension bool
}{
	{Files: []string{"README.md"}, AnyExtension: true},
	{Files: []string{"CHANGELOG.md"}, AnyExtension: true},
	{Files: []string{".rubocop.yml"}},
	{Files: []string{"hiera.yaml", "data/common.yaml"}},
}

// addStarterFiles creates the starterFiles the module is missing.
func addStarterFiles(targetDir string, renderer Renderer, data moduleTemplateData, dryRun bool, out io.Writer) error {
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return fmt.Errorf("failed to list %s: %w", targetDir, err)
	}
	stem := func(name string) string {
		return strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	}

	for _, group := range starterFiles {
		if slices.ContainsFunc(entries, func(e os.DirEntry) bool {
			return e.Name() == group.Files[0] || (group.AnyExtension && stem(e.Name()) == stem(group.Files[0]))
		}) {
			continue
		}

		for _, name := range group.Files {
			path := filepath.Join(targetDir, filepath.FromSlash(name))
			if _, err := os.Lstat(path); err == nil {
				continue
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("failed to stat %s: %w", path, err)
			}

			if dryRun {
				fmt.Fprintf(out, "would create %s\n", path)
				continue
			}
			content, err := renderer.Render("module/"+name, data)
			if err != nil {
				return fmt.Errorf("failed to render template %s: %w", name, err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return fmt.Errorf("failed to create directory for %s: %w", path, err)
			}
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				return fmt.Errorf("failed to write %s: %w", path, err)
			}
			fmt.Fprintf(out, "created %s\n", path)
		}
	}
	return nil
}

// removeStaleLockFiles deletes lockfiles left over from the Gemfile convert
// just replaced -- they lock a dependency set that no longer matches it, so
// bundler would fail resolving against them instead of just regenerating the
// lock as it should.
func removeStaleLockFiles(targetDir string, dryRun bool, out io.Writer) error {
	for _, name := range staleLockFiles {
		path := filepath.Join(targetDir, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("failed to stat %s: %w", path, err)
		}

		if dryRun {
			fmt.Fprintf(out, "would remove %s\n", path)
			continue
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("failed to remove %s: %w", path, err)
		}
		fmt.Fprintf(out, "removed %s\n", path)
	}
	return nil
}

// writeConvertedFile writes content to path. An existing file that differs
// from content may hold customization (extra gems, rake tasks, spec setup),
// so it's first saved to a backup path rather than silently overwritten.
func writeConvertedFile(path, content string, dryRun bool, out io.Writer) error {
	existing, err := os.ReadFile(path)
	customized := err == nil && string(existing) != content
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}

	var backup string
	if customized {
		if backup, err = backupPath(path); err != nil {
			return err
		}
	}

	if dryRun {
		if customized {
			fmt.Fprintf(out, "would write %s (it differs from jig's template; your version would be saved to %s)\n", path, backup)
		} else {
			fmt.Fprintf(out, "would write %s\n", path)
		}
		return nil
	}

	if customized {
		if err := os.WriteFile(backup, existing, 0644); err != nil {
			return fmt.Errorf("failed to back up %s: %w", path, err)
		}
		fmt.Fprintf(out, "warning: %s differed from jig's template; your version was saved to %s -- merge back any customization you still need\n", path, backup)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("error creating directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return fmt.Errorf("error writing file %s: %w", path, err)
	}
	return nil
}

// backupPath returns the first of path.orig, path.orig.1, path.orig.2, ...
// that doesn't exist yet, so a second convert never clobbers the backup the
// first one made.
func backupPath(path string) (string, error) {
	candidate := path + ".orig"
	for i := 1; ; i++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate, nil
		} else if err != nil {
			return "", fmt.Errorf("failed to stat %s: %w", candidate, err)
		}
		candidate = fmt.Sprintf("%s.orig.%d", path, i)
	}
}

// warnAboutPDKArtifacts reports any PDK-era files still sitting in the
// module. jig leaves them all in place: the ones still read by the new
// toolchain are flagged for review, since they may need adjusting to it, and
// only the rest are reported as safe to remove.
func warnAboutPDKArtifacts(targetDir string, out io.Writer) {
	var removable []string
	for _, a := range pdkArtifacts {
		if _, err := os.Stat(filepath.Join(targetDir, a.Name)); err != nil {
			continue
		}
		if a.UsedBy == "" {
			removable = append(removable, a.Name)
			continue
		}
		msg := fmt.Sprintf("note: %s is still read by %s, keep it", a.Name, a.UsedBy)
		if a.Hint != "" && !hasHint(filepath.Join(targetDir, a.Name), a.HintDone) {
			msg += "; " + a.Hint
		}
		fmt.Fprintln(out, msg)
	}
	if len(removable) > 0 {
		fmt.Fprintf(out, "PDK-only files no longer used, safe to remove: %s\n", strings.Join(removable, ", "))
	}
}

// hasHint reports whether the file at path already contains done.
func hasHint(path, done string) bool {
	content, err := os.ReadFile(path)
	return err == nil && done != "" && strings.Contains(string(content), done)
}

// writeJigToml creates jig.toml if the module doesn't have one, and records
// the jig version, template source, and resolved template variables in it. Values already
// in jig.toml win over the user config, which only fills variables the
// module doesn't have yet. An existing jig.toml is rewritten only when
// something changed.
func writeJigToml(opts ConvertOptions, data moduleTemplateData, out io.Writer) error {
	jigTomlPath := filepath.Join(opts.TargetDir, config.ModuleConfigFileName)
	_, statErr := os.Stat(jigTomlPath)
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	exists := statErr == nil

	current, err := config.LoadModuleConfig(opts.TargetDir)
	if err != nil {
		return err
	}

	var globals []map[string]any
	if opts.GlobalVars != nil {
		if globals, err = opts.GlobalVars(data.ForgeUser, data.ModuleName); err != nil {
			return err
		}
	}
	vars, err := opts.Manifest.ResolveVars(opts.FlagVars, template.VarLayers{Module: current.Template.Vars, Global: globals})
	if err != nil {
		return err
	}

	updated := current
	if opts.TemplateURL != "" && (opts.TemplateURL != current.Template.URL || opts.TemplateRef != current.Template.Ref) {
		updated.Template.URL = opts.TemplateURL
		updated.Template.Ref = opts.TemplateRef
		// A commit recorded for another source would be wrong for this one.
		updated.Template.Commit = ""
	}
	if len(vars) > 0 {
		updated.Template.Vars = vars
	}
	if opts.JigVersion != "" {
		updated.Jig.Version = opts.JigVersion
	}

	templateChanged := !updated.Template.SameSource(current.Template) || !config.VarsEqual(updated.Template.Vars, current.Template.Vars)
	versionChanged := updated.Jig != current.Jig
	var changed []string
	if templateChanged {
		changed = append(changed, "[template]")
	}
	if versionChanged {
		changed = append(changed, "[jig]")
	}
	sections := strings.Join(changed, " and ")

	switch {
	case !exists && opts.DryRun:
		fmt.Fprintf(out, "would create %s\n", jigTomlPath)
	case !exists:
		if err := updated.Write(opts.TargetDir); err != nil {
			return err
		}
		fmt.Fprintf(out, "created %s\n", jigTomlPath)
	case len(changed) == 0:
	case opts.DryRun:
		fmt.Fprintf(out, "would update %s in %s\n", sections, jigTomlPath)
	default:
		if templateChanged {
			err = updated.Write(opts.TargetDir)
		} else {
			err = config.RecordJigVersion(opts.TargetDir, opts.JigVersion)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "updated %s in %s\n", sections, jigTomlPath)
	}
	return nil
}

// convertTemplateData returns the data convert's templates render with; its
// ForgeUser and ModuleName are also what the user config's
// [template.vars.<author>.<module>] sections are matched against. It comes
// from metadata.json when that exists, otherwise (a dry run that would
// create it) it is derived the same way createMetadata does.
func convertTemplateData(opts ConvertOptions) (moduleTemplateData, error) {
	metadataPath := filepath.Join(opts.TargetDir, "metadata.json")
	var meta module.Metadata
	if _, statErr := os.Stat(metadataPath); statErr == nil {
		var err error
		if meta, err = module.ReadMetadata(metadataPath); err != nil {
			return moduleTemplateData{}, fmt.Errorf("%s: %w", metadataPath, err)
		}
	} else {
		meta = newConvertMetadata(opts)
	}
	return moduleTemplateData{
		ModuleName: meta.ModuleName(),
		ForgeUser:  meta.ForgeUsername(),
		Author:     meta.Author,
		License:    meta.License,
		ClassName:  meta.ModuleName(),
	}, nil
}

// newConvertMetadata builds the metadata for a module that has none from
// opts, filling in the module name from the target directory when it wasn't
// already resolved from a Modulefile.
func newConvertMetadata(opts ConvertOptions) module.Metadata {
	name := opts.Name
	if name == "" {
		_, name = SplitForgeName(filepath.Base(opts.TargetDir))
	}

	meta := module.NewMetadata(name, opts.ForgeUser, opts.Author)
	if opts.License != "" {
		meta.License = opts.License
	}
	meta.Summary = opts.Summary
	meta.Source = opts.Source
	meta.ProjectPage = opts.ProjectPage
	if opts.Version != "" {
		meta.Version = opts.Version
	}
	if len(opts.Dependencies) > 0 {
		meta.Dependencies = opts.Dependencies
	}
	return meta
}

// createMetadata builds metadata.json from opts and writes it.
func createMetadata(opts ConvertOptions, metadataPath string, out io.Writer) error {
	meta := newConvertMetadata(opts)

	// A freshly created metadata.json can still fail validation -- a missing
	// -S/--source, or a Modulefile with a non-semver version -- so warn about
	// it now rather than leaving that for the next `jig build` to discover.
	printValidationWarnings(out, meta.Validate())

	if opts.DryRun {
		fmt.Fprintf(out, "would create %s\n", metadataPath)
	} else {
		if err := meta.Write(metadataPath); err != nil {
			return fmt.Errorf("failed to write metadata.json: %w", err)
		}
		fmt.Fprintf(out, "created %s\n", metadataPath)
	}

	if opts.HasModulefile {
		fmt.Fprintf(out, "warning: Modulefile is no longer used; its contents were carried into metadata.json. You can delete it.\n")
	}

	return nil
}

// printValidationWarnings reports every module.ValidationResult at its own
// severity (Severity implements Stringer), rather than flattening
// info/warning/error together under one label.
func printValidationWarnings(out io.Writer, results []module.ValidationResult) {
	for _, r := range results {
		fmt.Fprintf(out, "%s: %s - %s\n", r.Level, r.Field, r.Message)
	}
}

// repairMetadata reads an existing metadata.json. A JSON parse error is
// fatal -- jig won't guess at a broken file. Otherwise it modernizes the
// pre-2014 bare-string-list form of operatingsystem_support if present,
// fills in the keys that have a safe default (version, and the
// dependencies/requirements/operatingsystem_support/tags lists) when
// they're missing, warns about validation failures it can't fix on its own,
// and writes the file back only if something actually changed, so running
// convert twice is a no-op.
//
// Repair round-trips through an orderedObject rather than the Metadata
// struct, so keys jig doesn't model (a PDK-era "pdk-version" or
// "data_provider", say) survive untouched instead of being silently dropped
// on write, and the rewrite doesn't reorder every key the way marshaling a
// plain map would.
func repairMetadata(metadataPath string, dryRun bool, out io.Writer) error {
	content, err := os.ReadFile(metadataPath)
	if err != nil {
		return fmt.Errorf("%s: %w", metadataPath, err)
	}

	raw, err := newOrderedObject(content)
	if err != nil {
		return fmt.Errorf("%s: %w", metadataPath, err)
	}

	changed := false

	modernizedOS, err := modernizeOperatingSystemSupport(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", metadataPath, err)
	}
	if modernizedOS {
		fmt.Fprintf(out, "warning: operatingsystem_support used the pre-2014 bare-name list format, modernized to the current object format\n")
		changed = true
	}

	coerced, err := raw.MarshalJSON()
	if err != nil {
		return fmt.Errorf("%s: %w", metadataPath, err)
	}

	var meta module.Metadata
	if err := json.Unmarshal(coerced, &meta); err != nil {
		return fmt.Errorf("%s: %w", metadataPath, err)
	}

	setDefault := func(key string, value any) {
		encoded, _ := marshalNoEscape(value)
		raw.Set(key, encoded)
		changed = true
	}

	if meta.Version == "" {
		meta.Version = "0.1.0"
		setDefault("version", meta.Version)
		fmt.Fprintf(out, "warning: version missing from metadata.json, defaulting to 0.1.0\n")
	}
	if meta.Dependencies == nil {
		meta.Dependencies = []module.Dependency{}
		setDefault("dependencies", meta.Dependencies)
	}
	if meta.Requirements == nil {
		meta.Requirements = []module.Requirement{}
		setDefault("requirements", meta.Requirements)
	}
	if meta.OperatingSystem == nil {
		meta.OperatingSystem = []module.OperatingSystem{}
		setDefault("operatingsystem_support", meta.OperatingSystem)
	}
	if meta.Tags == nil {
		meta.Tags = []string{}
		setDefault("tags", meta.Tags)
	}

	printValidationWarnings(out, meta.Validate())

	if !changed {
		return nil
	}

	if dryRun {
		fmt.Fprintf(out, "would repair %s\n", metadataPath)
		return nil
	}

	// json.MarshalIndent would re-apply HTML escaping to raw's already-decoded
	// bytes, mangling a preserved version_requirement like ">= 3.0.0" into
	// its >-escaped form; an Encoder with SetEscapeHTML(false) does not.
	var pretty bytes.Buffer
	enc := json.NewEncoder(&pretty)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(raw); err != nil {
		return fmt.Errorf("failed to write repaired metadata.json: %w", err)
	}
	if err := os.WriteFile(metadataPath, pretty.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write repaired metadata.json: %w", err)
	}
	fmt.Fprintf(out, "repaired %s\n", metadataPath)
	return nil
}

// modernizeOperatingSystemSupport rewrites the pre-2014 form of
// operatingsystem_support -- a bare list of OS name strings, e.g.
// ["Debian", "RedHat"] -- into the object list module.OperatingSystem
// expects. Without this, a metadata.json from that era fails json.Unmarshal
// with a raw Go type-mismatch error instead of being repaired. Entries that
// are already objects (or anything jig doesn't recognize) are left alone;
// reports whether anything changed.
func modernizeOperatingSystemSupport(raw *orderedObject) (bool, error) {
	value, ok := raw.Get("operatingsystem_support")
	if !ok {
		return false, nil
	}

	var entries []json.RawMessage
	if err := json.Unmarshal(value, &entries); err != nil {
		// Not a list this function understands; leave it for the normal
		// unmarshal into Metadata to report.
		return false, nil
	}

	changed := false
	for i, entry := range entries {
		var name string
		if err := json.Unmarshal(entry, &name); err != nil {
			continue // already an object, or something else entirely
		}
		modernized, err := marshalNoEscape(module.OperatingSystem{Name: name, Release: []string{}})
		if err != nil {
			return false, err
		}
		entries[i] = modernized
		changed = true
	}
	if !changed {
		return false, nil
	}

	newValue, err := marshalNoEscape(entries)
	if err != nil {
		return false, err
	}
	raw.Set("operatingsystem_support", newValue)
	return true, nil
}
