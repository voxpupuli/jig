// SPDX-License-Identifier: GPL-3.0-or-later
package commands

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/voxpupuli/jig/v2/internal/config"
)

func TestRunner_Volumes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	module := filepath.Join(root, "mymodule")
	dep := filepath.Join(root, "dep_mod")
	for _, d := range []string{module, dep} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	jigToml := "[runner]\nvolumes = [\"../dep_mod:/deps/dep_mod:Z\"]\n"
	if err := os.WriteFile(filepath.Join(module, config.ModuleConfigFileName), []byte(jigToml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(module)

	app := NewApp()
	app.Config.Runner = config.RunnerConfig{Type: "voxbox", Volumes: []string{"cache:/cache"}}
	r, err := app.runner()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"cache:/cache", dep + ":/deps/dep_mod:Z"}; !reflect.DeepEqual(r.Volumes, want) {
		t.Errorf("got %v, want %v", r.Volumes, want)
	}

	// The local runner has no use for volumes, so a missing dependency
	// must not stop it.
	if err := os.Remove(dep); err != nil {
		t.Fatal(err)
	}
	if _, err := app.runner(); err == nil {
		t.Error("voxbox: expected an error for a missing volume source")
	}
	app.Config.Runner.Type = "local"
	if _, err := app.runner(); err != nil {
		t.Errorf("local: unexpected error: %v", err)
	}
}
