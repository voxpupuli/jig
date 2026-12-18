// SPDX-License-Identifier: GPL-3.0-or-later
package commands

import (
	"fmt"
	"os"

	"github.com/sirupsen/logrus"
	"github.com/voxpupuli/jig/v2/internal/bundle"
	"github.com/voxpupuli/jig/v2/internal/config"
)

type App struct {
	Config config.Config
	Logger *logrus.Logger
}

func NewApp() *App {
	return &App{
		Logger: logrus.New(),
	}
}

// runner builds the bundle.Runner from the loaded config so the
// update/test/validate commands can transparently run locally or via voxbox.
// Container runs also get the extra volumes from the user config and from
// the jig.toml in the current directory.
func (a *App) runner() (bundle.Runner, error) {
	r := bundle.Runner{
		Type:   a.Config.Runner.Type,
		Engine: a.Config.Runner.Engine,
		Image:  a.Config.Runner.Image,
	}
	if !r.IsContainer() {
		return r, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return bundle.Runner{}, fmt.Errorf("could not determine working directory: %w", err)
	}
	moduleConfig, err := config.LoadModuleConfig(cwd)
	if err != nil {
		return bundle.Runner{}, err
	}
	r.Volumes, err = config.ResolveVolumes(cwd, a.Config.Runner.Volumes, moduleConfig.Runner.Volumes)
	if err != nil {
		return bundle.Runner{}, err
	}
	return r, nil
}

// runRake runs a rake task (e.g. spec, validate lint) honouring the runner.
func (a *App) runRake(args []string) error {
	r, err := a.runner()
	if err != nil {
		return err
	}
	return bundle.RunRake(r, args)
}

// runBundle runs a raw bundle command (e.g. exec msync update) honouring the
// runner.
func (a *App) runBundle(args []string) error {
	r, err := a.runner()
	if err != nil {
		return err
	}
	return bundle.RunBundle(r, args)
}
