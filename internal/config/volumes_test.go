// SPDX-License-Identifier: GPL-3.0-or-later
package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// volumeTree creates root/work/{mymodule/files,dep_mod,.ssh} and
// root/outside, returning the symlink-free root and module directory.
func volumeTree(t *testing.T) (root, module string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"work/mymodule/files", "work/dep_mod", "work/.ssh", "outside"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, filepath.Join(root, "work", "mymodule")
}

func TestResolveVolumes_Module(t *testing.T) {
	root, module := volumeTree(t)
	dep := filepath.Join(root, "work", "dep_mod")

	cases := map[string]string{
		"../dep_mod:/deps/dep_mod:Z":    dep + ":/deps/dep_mod:Z",
		"../dep_mod:/deps/dep_mod:ro,Z": dep + ":/deps/dep_mod:ro,Z",
		"../dep_mod:/deps/dep_mod":      dep + ":/deps/dep_mod",
		dep + ":/deps/dep_mod":          dep + ":/deps/dep_mod",
		"./files:/data":                 filepath.Join(module, "files") + ":/data",
	}
	for spec, want := range cases {
		got, err := ResolveVolumes(module, nil, []string{spec})
		if err != nil {
			t.Errorf("%s: unexpected error: %v", spec, err)
			continue
		}
		if !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("%s: got %v, want %s", spec, got, want)
		}
	}
}

func TestResolveVolumes_ModuleRejects(t *testing.T) {
	root, module := volumeTree(t)
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(module, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	cases := []struct{ name, spec, want string }{
		{"outside the parent", "../../outside:/x", "may only mount"},
		{"absolute outside", filepath.Join(root, "outside") + ":/x", "may only mount"},
		{"symlink to outside", "./link:/x", "may only mount"},
		{"parent itself", "..:/x", "may only mount"},
		{"hidden sibling", "../.ssh:/x", "may only mount"},
		{"missing source", "../nope:/x", "could not resolve source"},
		{"named volume", "cache:/x", "source must be a path"},
		{"home shorthand", "~/deps:/x", "source must be a path"},
		{"no target", "../dep_mod", "must have the form"},
		{"relative target", "../dep_mod:x", "must have the form"},
		{"empty source", ":/x", "must have the form"},
		{"too many parts", "../dep_mod:/x:ro:Z", "must have the form"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveVolumes(module, nil, []string{tc.spec})
			if err == nil {
				t.Fatalf("expected an error, got %v", got)
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), ModuleConfigFileName) {
				t.Errorf("error should mention %q and %s, got: %v", tc.want, ModuleConfigFileName, err)
			}
		})
	}
}

// A module directly under the filesystem root has system directories as
// neighbours, so none may be mounted.
func TestResolveModuleSource_RootParent(t *testing.T) {
	_, module := volumeTree(t)
	root := filepath.VolumeName(module) + string(filepath.Separator)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skip(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, filepath.Join(root, e.Name()))
		}
	}
	if len(dirs) < 2 {
		t.Skip("needs two directories under the filesystem root")
	}
	if got, err := resolveModuleSource(dirs[0], dirs[1]); err == nil {
		t.Errorf("expected an error, got %s", got)
	}
}

func TestResolveVolumes_UserIsUnrestricted(t *testing.T) {
	root, module := volumeTree(t)
	user := []string{"../../outside:/a", "/does/not/exist:/b:ro,Z", "cache:/c", `C:\deps:/d:ro`}
	want := []string{filepath.Join(root, "outside") + ":/a", "/does/not/exist:/b:ro,Z", "cache:/c", `C:\deps:/d:ro`}

	got, err := ResolveVolumes(module, user, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	if _, err := ResolveVolumes(module, []string{"nope"}, nil); err == nil {
		t.Error("expected an error for a malformed volume")
	}
}

// The user's volume replaces the module's for the same container path, even
// when the module's source does not exist on this machine.
func TestResolveVolumes_UserWinsSameTarget(t *testing.T) {
	_, module := volumeTree(t)
	got, err := ResolveVolumes(module, []string{"/elsewhere/dep:/deps/dep"}, []string{"../dep:/deps/dep/:Z"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"/elsewhere/dep:/deps/dep"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
