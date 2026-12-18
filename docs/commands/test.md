# `jig test`

## `jig test unit`

Runs the module's unit tests. This is a passthrough command that shells
out to `bundle exec rake spec`, so it requires a Ruby toolchain and the
module's bundled gems to be installed — or a container runner (see
[Running through voxbox](../voxbox.md)). Tests that depend on modules
outside the module directory need them
[mounted as volumes](../voxbox.md#mounting-additional-volumes) there.

```
jig test unit [--parallel] [args...]
```

Pass `--parallel` to run via `rake parallel_spec` instead of `rake
spec`. Arguments after `--` are passed through verbatim to the
underlying rake invocation.
