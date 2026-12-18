# Per-module configuration (`jig.toml`)

Settings that belong to a module rather than to a user live in a
`jig.toml` in the module root, next to `metadata.json`. It is created by
[`jig new module`](commands/new.md) or
[`jig convert`](commands/convert.md) and committed to the module
repository, so everyone working on the module shares it. All sections are
optional; an absent section means jig's defaults.

```toml
# Template repository the module was scaffolded from; later jig commands
# in this module default to it.
[template]
url    = "ssh://git@my.git.server/jig_templates.git"
ref    = "main"
commit = "<commit the templates were fetched at>"

# The module's values for the variables its templates declare.
[template.vars]
enable_test_hiera      = true
beaker_fixture_modules = ["puppetlabs/stdlib"]

# Files `jig renew` may re-render and overwrite. Empty by default so
# nothing is overwritten accidentally.
[renew]
paths = []

# Which files go into the module package.
[build]
action     = "deny"
exceptions = []

# The jig version that created or last converted the module.
[jig]
version = "2.1.0"
```

## `[template]`

Records where the module's templates came from. Later `jig new`
invocations inside the module (for example `jig new class`) use the
recorded url and ref automatically, so the whole team scaffolds from the
same, current templates with no flags at all. An explicit `--template-dir`
or `--template-url` flag overrides the recorded values.

[`jig renew`](commands/renew.md) re-fetches the latest commit of the
recorded ref and, after a successful renew from a remote repository,
updates `commit` to the commit that was fetched.

See [Remote template repositories](custom-templates.md#remote-template-repositories)
for transports, authentication, and host key handling.

## `[template.vars]`

The module's values for the [template variables](custom-templates.md#template-variables)
its templates declare. [`jig new module`](commands/new.md) and
[`jig convert`](commands/convert.md) write every resolved value here —
including values that came from your [user config](configuration.md#template-variables)
or the template's defaults — and from then on this section is the source
of truth: [`jig renew`](commands/renew.md) and `jig new <component>`
render with it and never read the user config.

Values must be strings, booleans, numbers, or lists of those (no tables),
and names must be lowercase snake_case. To change a value, edit this
section or run `jig renew --template-var name=value`, which saves it here.
A value for a variable the template no longer declares is kept and still
passed to the templates.

## `[renew]`

Gitignore-style globs (relative to the module root) selecting the files
[`jig renew`](commands/renew.md) may re-render and overwrite. Empty by
default, so nothing is overwritten until the module opts in.

## `[build]`

Adjusts which files [`jig build`](commands/build.md) packages. `action`
is the default treatment for every file (`"deny"` packages only the
Puppet module specification allowlist, `"allow"` packages everything) and
`exceptions` lists globs treated the opposite way. See the
[build documentation](commands/build.md#adjusting-the-file-selection) for
details.

## `[jig]`

`version` is the version of jig that created the module with
[`jig new module`](commands/new.md) or last ran
[`jig convert`](commands/convert.md) on it, so you can tell which version's
behavior and templates it came from. It is informational: jig doesn't act
on it. `jig renew` leaves it unchanged, and modules from before jig
recorded it don't have it.

## Trust decisions are never read from `jig.toml`

Settings like `ssh_accept_new` are deliberately read only from the
[user config](configuration.md), environment, or flags — never from
`jig.toml` or `metadata.json`: a cloned repository must not be able to
change security behavior for the people who clone it.
