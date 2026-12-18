# Running through voxbox

The [`validate`](commands/validate.md), [`test unit`](commands/test.md),
and [`msync`](commands/msync.md) commands run a Ruby toolchain under the
hood. By default that is the host's `bundle`, which needs a working
Ruby/bundler install. Instead, jig can run them inside the
[voxbox](https://github.com/voxpupuli/container-voxbox) container, so the
only host dependency is a container engine. This is especially handy on
Windows, where a system-wide bundler install is awkward.

## Enabling voxbox

Enable it via the `[runner]` section of your
[config file](configuration.md):

```toml
[runner]
type   = "voxbox"                        # "local" (default) or "voxbox"
engine = "docker"                        # container engine: "docker" (default) or "podman"
image  = "ghcr.io/voxpupuli/voxbox:latest"  # container image to run
```

With `type = "voxbox"`, your module root (the current directory) is
mounted at `/repo` inside the container and used as the working
directory, so the toolchain and gems come from the image rather than the
host.

`type`, `engine` and `image` can also be supplied through the environment, which
overrides the config file:

```bash
export JIG_RUNNER_TYPE=voxbox
export JIG_RUNNER_ENGINE=podman
export JIG_RUNNER_IMAGE=ghcr.io/voxpupuli/voxbox:latest
```

## Mounting additional volumes

Only the module itself is mounted by default. If its spec tests need
something else from the host, such as an internal module that is not on
the Forge, list it under `[runner]` in the module's
[`jig.toml`](jig-toml.md#runner):

```toml
[runner]
volumes = ["../dep_mod:/deps/dep_mod:Z"]
```

`.fixtures.yml` can then refer to the path inside the container:

```yaml
fixtures:
  forge_modules:
    stdlib: "puppetlabs/stdlib"
  symlinks:
    dep_mod: "/deps/dep_mod"
```

Each entry has the form `source:/container/path[:options]`, as for the
engine's `-v` flag, and applies to every command that runs in the
container. Relative sources start with `./` or `../` and are resolved
against the module root. On SELinux hosts, add the `Z` option (or `z` if
other containers use the directory too). With the `local` runner,
volumes are ignored.

Because `jig.toml` comes with the repository, its volumes are limited: the
source must exist and, after following symlinks, be inside the module or
next to it (in the same parent directory). Hidden neighbours such as
`../.ssh` are refused, as are all neighbours of a module located directly
under the filesystem root.

To mount anything else, use `volumes` in the `[runner]` section of your own
[config file](configuration.md), which has no such limits and also accepts
named volumes. `~` is not expanded, so write absolute paths. Those volumes
are mounted for every module. If your config and `jig.toml` mount the same
container path, yours is used, which helps when your copy of a dependency
lives somewhere else. `volumes` is not meant to be set through the
environment.

## How the commands map to the container

The voxbox image's entrypoint is already `bundle exec rake`, so the
rake-based commands pass their tasks straight through. `jig test unit`
runs roughly:

```bash
docker run --rm -i -v "$PWD:/repo:Z" -w /repo \
  ghcr.io/voxpupuli/voxbox:latest spec
```

`jig test unit --parallel` is the same, but with `parallel_spec` in
place of `spec`.

`jig msync` uses `msync`, which is not a rake task, so it overrides the
entrypoint to run bundle directly:

```bash
docker run --rm -i -v "$PWD:/repo:Z" -w /repo --entrypoint bundle \
  ghcr.io/voxpupuli/voxbox:latest exec msync update
```
