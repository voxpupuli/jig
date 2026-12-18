# `jig convert`

Brings an existing module — PDK-generated, hand-maintained, or predating
`metadata.json` entirely — onto the toolchain jig's other commands and
[voxbox](../voxbox.md) expect.

```
jig convert
```

Run it from the module's base directory. What it does with `metadata.json`
depends on what's there:

- **Missing.** jig creates it. If a `Modulefile` (the Puppet 3.x-era module
  metadata format) is present, its `name`, `version`, `author`, `license`,
  `summary`/`description`, `source`, `project_page`, and `dependency` lines
  pre-fill the new `metadata.json` (`name`/`dependency` accept both the
  `user-mod` and legacy `user/mod` forms Puppet's own Modulefile did, and a
  dependency name is normalized to the current `user-mod` convention), and
  the `Modulefile` is left in place with a warning that it's no longer used.
  Otherwise, jig runs the same interview `jig new module` runs (honoring
  `--skip-interview` and the `-u/-a/-l/-s/-S` flags below), and the module
  name is derived from the current directory's name using the Forge
  convention (`puppet-nftables` and `binford2k-demo` both give
  `nftables`/`demo`; a directory with no separator is used as-is). A flag
  always wins over the `Modulefile`, which always wins over your
  [config file](../configuration.md) defaults. jig then validates the
  metadata it just wrote and warns about anything still missing (a
  `Modulefile` rarely carries a Forge `source` URL, for instance) rather
  than leaving that for the next `jig build` to discover.
- **Present but not valid JSON.** jig reports the parse error and stops. It
  won't guess at a broken file, and it leaves `Gemfile`, `Rakefile`, and
  `spec/spec_helper.rb` untouched.
- **Present and parses, but incomplete.** jig fills in the keys it has a
  safe default for — `version` (`0.1.0`), and empty `dependencies`,
  `requirements`, `operatingsystem_support`, and `tags` lists — and warns
  about anything else validation flags (like a missing `author` or
  `license`), without a safe default to fall back on. It never overwrites a
  value that's already present, so running `convert` twice is a no-op. Keys
  jig doesn't otherwise recognize (a PDK-era `pdk-version` or
  `data_provider`, say) are preserved as-is rather than dropped, and the
  rest of the file keeps its original key order — jig only appends the keys
  it added. The pre-2014 Forge metadata format allowed
  `operatingsystem_support` to be a bare list of OS names (e.g.
  `["Debian", "RedHat"]`); jig modernizes that to the current object list
  (`[{"operatingsystem": "Debian", ...}]`) instead of erroring out on it.
- **Present and valid.** Unchanged: jig doesn't touch it.

In every case, including an unchanged, already-valid `metadata.json`, jig
writes `jig.toml` too if the module doesn't already have one — including on
the repair path, since its own warning about `template-url` points at a
`[template]` section that has to actually exist. It records the version of
jig that ran the conversion there, as `version` in the
[`[jig]` section](../jig-toml.md#jig); converting again with a
different jig version updates it.

In every case except a broken `metadata.json`, jig then renders the embedded
templates for these three files and overwrites the module's copies, creating
`spec/` if it does not exist:

- `Gemfile`
- `Rakefile`
- `spec/spec_helper.rb`

If one of them already exists and differs from jig's version — extra gems,
custom rake tasks, your own spec setup — convert first saves it as
`<file>.orig` (or `<file>.orig.1`, `.orig.2`, ... if a backup from an
earlier run is already there, so none is ever overwritten) and warns, so you
can merge back whatever you still need. A file that already matches jig's
version is left alone with no backup, so running `convert` twice
doesn't pile up backups. Use `--dry-run` to see which files would be backed
up before anything is written. Custom spec setup usually belongs in
`spec/spec_helper_local.rb`, which jig's `spec_helper.rb` loads if it exists
and convert never touches.

Convert also adds these starter files, the same ones
[`jig new module`](new.md) creates, if the module doesn't have them. An
existing file is never changed:

| File | Added when |
|------|------------|
| `README.md` | There is no README under any extension (`README`, `README.markdown`, ...) |
| `CHANGELOG.md` | There is no CHANGELOG under any extension |
| `.rubocop.yml` | It doesn't exist |
| `hiera.yaml` and `data/common.yaml` | There is no `hiera.yaml`; an existing `hiera.yaml` may keep its data elsewhere, so `data/common.yaml` is not added next to it |

`README.md` and `CHANGELOG.md` are skeletons to fill in; the changelog
starts at release 0.1.0, so adjust it to your module's version.

It then removes `Gemfile.lock` if present — it locks the dependency set of
the `Gemfile` convert just replaced, so leaving it in place makes the next
`bundle install` fail resolving a lockfile for a `Gemfile` that no longer
exists.

Other PDK-era files are always left in place. Convert reports the ones it
finds, sorted by whether the new toolchain (voxpupuli-test and
voxpupuli-acceptance, whether you run it locally or through
[voxbox](../voxbox.md)) still reads them:

| File | Status |
|------|--------|
| `.fixtures.yml` | Still read by rspec-puppet's fixture setup (`rake spec_prep`); keep it. |
| `.rubocop.yml` | Still read by rubocop; keep it. To build on voxpupuli-test's baseline instead of replacing it, add `inherit_gem: { voxpupuli-test: rubocop.yml }`. |
| `.puppet-lint.rc` | Still read by puppet-lint; keep it. |
| `.sync.yml` | Still read by modulesync ([`jig msync`](msync.md)) if you use it; otherwise only `pdk update` used it. |
| `.pdkignore` | Only `pdk build` used it; safe to remove. [`jig build`](build.md) uses `[build]` in `jig.toml` instead. |
| `.vscode/` | PDK-generated editor settings, not used by any tool; safe to remove. |

**Flags:**

| Flag | Description |
|------|-------------|
| `-u, --forge-user` | Forge username (used only if `metadata.json` must be created) |
| `-a, --author` | Author name (used only if `metadata.json` must be created) |
| `-l, --license` | License type (used only if `metadata.json` must be created) |
| `-s, --summary` | Summary of the module (used only if `metadata.json` must be created) |
| `-S, --source` | Source URL for the module (used only if `metadata.json` must be created) |
| `-i, --skip-interview` | Skip the interview when `metadata.json` must be created |
| `--dry-run` | Show what would change without writing any files |
| `-t, --template-dir`, `--template-url`, `--template-ref`, `--ssh-accept-new` | Template source to resolve variables against (a url and ref are also recorded in `jig.toml`); see [template source flags](new.md#template-source-flags) |
| `--template-var name=value` | Set a [template variable](../custom-templates.md#template-variables); repeatable |

Every file convert writes comes from jig's embedded templates, and no
allowlist is required. The template source
(the flags above, then `template_dir` from your config) is used only to
resolve the template's [variables](../custom-templates.md#template-variables)
and, for `--template-url`, to record the url and ref in `jig.toml`. A
template url already recorded in `jig.toml` is never fetched, so convert
works offline; no commit is recorded either, since convert renders nothing
from that template (the next [`jig renew`](renew.md) records one). A new
url clears the commit recorded for the old one. Variables resolve from
`--template-var` flags first, then values already in `jig.toml`, then the
[`[template.vars]` sections of your config](../configuration.md#template-variables),
then the template's defaults. The result is written to
[`[template.vars]`](../jig-toml.md#templatevars), and an existing
`jig.toml` is rewritten only when something changed. If you want
template-driven, allowlisted updates on an ongoing basis, set up
[`jig renew`](renew.md) afterwards.
