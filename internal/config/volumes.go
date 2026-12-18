// SPDX-License-Identifier: GPL-3.0-or-later
package config

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// volume is a parsed "source:target[:options]" container volume.
type volume struct {
	source  string
	target  string
	options string
}

func parseVolume(spec string) (volume, error) {
	// A leading Windows drive ("C:\deps") is part of the source, not a
	// separator.
	drive, rest := "", spec
	if len(spec) > 2 && spec[1] == ':' && (spec[2] == '\\' || spec[2] == '/') && isLetter(spec[0]) {
		drive, rest = spec[:2], spec[2:]
	}
	parts := strings.Split(rest, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || !strings.HasPrefix(parts[1], "/") {
		return volume{}, fmt.Errorf("volume %q must have the form \"source:/container/path[:options]\"", spec)
	}
	v := volume{source: drive + parts[0], target: path.Clean(parts[1])}
	if len(parts) == 3 {
		v.options = parts[2]
	}
	return v, nil
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func (v volume) String() string {
	s := v.source + ":" + v.target
	if v.options != "" {
		s += ":" + v.options
	}
	return s
}

// isRelativePath reports whether source is explicitly relative. A bare name
// is not: container engines read it as a named volume.
func isRelativePath(source string) bool {
	first, _, _ := strings.Cut(filepath.ToSlash(source), "/")
	return first == "." || first == ".."
}

// ResolveVolumes combines the [runner] volumes of the user config and of the
// module's jig.toml into engine-ready volumes, with relative sources resolved
// against moduleDir. When both mount the same container path the user's
// volume wins.
//
// The user's volumes may mount anything. Those from jig.toml are limited by
// resolveModuleSource, because a cloned repository must not be able to expose
// arbitrary host files to the code it runs.
func ResolveVolumes(moduleDir string, user, module []string) ([]string, error) {
	var resolved []string
	userTargets := map[string]bool{}

	for _, spec := range user {
		v, err := parseVolume(spec)
		if err != nil {
			return nil, fmt.Errorf("config: runner.volumes: %w", err)
		}
		if isRelativePath(v.source) {
			v.source = filepath.Join(moduleDir, v.source)
		}
		userTargets[v.target] = true
		resolved = append(resolved, v.String())
	}

	for _, spec := range module {
		v, err := parseVolume(spec)
		if err != nil {
			return nil, fmt.Errorf("%s: runner.volumes: %w", ModuleConfigFileName, err)
		}
		if userTargets[v.target] {
			continue
		}
		if v.source, err = resolveModuleSource(moduleDir, v.source); err != nil {
			return nil, fmt.Errorf("%s: runner.volumes: volume %q: %w", ModuleConfigFileName, spec, err)
		}
		resolved = append(resolved, v.String())
	}
	return resolved, nil
}

// resolveModuleSource returns the real path of a volume source from jig.toml,
// or an error unless it lies in the module or next to it. Symlinks are
// resolved first so they cannot lead elsewhere. Two kinds of neighbour are
// refused because they are not sibling modules: hidden entries (a module
// cloned into $HOME has ~/.ssh next to it) and, for a module directly under
// the filesystem root, everything.
func resolveModuleSource(moduleDir, source string) (string, error) {
	if !isRelativePath(source) && !filepath.IsAbs(source) {
		return "", fmt.Errorf("source must be a path starting with ./ or ../, or an absolute path")
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(moduleDir, source)
	}
	module, err := filepath.EvalSymlinks(moduleDir)
	if err != nil {
		return "", fmt.Errorf("could not resolve the module directory: %w", err)
	}
	real, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", fmt.Errorf("could not resolve source: %w", err)
	}
	// The engine would split the path at the colon and mount something else.
	if strings.Contains(real[len(filepath.VolumeName(real)):], ":") {
		return "", fmt.Errorf("source resolves to %s, which contains a colon", real)
	}

	if rel, err := filepath.Rel(module, real); err == nil && filepath.IsLocal(rel) {
		return real, nil
	}
	parent := filepath.Dir(module)
	rel, err := filepath.Rel(parent, real)
	if err != nil || !filepath.IsLocal(rel) || strings.HasPrefix(rel, ".") || filepath.Dir(parent) == parent {
		return "", fmt.Errorf("source resolves to %s, but %s may only mount paths in the module or non-hidden paths next to it; to mount it anyway, add the volume to [runner] in your own jig config", real, ModuleConfigFileName)
	}
	return real, nil
}
