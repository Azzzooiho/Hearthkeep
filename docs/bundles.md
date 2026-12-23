# Plugin bundles

A bundle is a set of plugins that are installed with one click. Bundles are YAML files in
[`bundles/`](../bundles) and ship inside the panel. Their plugins are downloaded from the official
site at install time and are never part of Hearthkeep.

```yaml
id: cosy-extras            # the file's name
name: Cosy extras
order: 3                   # place in the list
summary: Small things that make a world feel like home.
flavors: [paper, purpur]   # server types
plugins:
  - source: modrinth       # modrinth, hangar or curseforge
    project: GOHbQGyX      # the project's id, not its name
    name: GSit
    help: What it does, in a sentence or two.
    similar: [chairs]      # other plugins that do the same job
    data: [GSit]           # its folders in plugins/
    config:                # settings written before its first start
      file: GSit/config.yml
      text: |
        Options:
          check-for-update: false
```

- The version is the newest one that fits the server's Minecraft version. Without one, the plugin
  is shown as "not ready yet".
- `similar` is compared with the names and files of installed plugins. A match is not ticked by
  itself, and the reason is shown.
- `config` may hold only the settings that differ. Check on a real server that the plugin adds
  the others itself. An existing file is never changed.
- Removing a bundle removes the plugins it brought, and their data only when asked.

`make test-e2e-plugins VERSION=1.21.11` installs all bundles on a real Paper server and checks
that every plugin runs. Do that before changing a bundle.
