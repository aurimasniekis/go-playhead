# Configuration keys

Every configuration key, as the two example files that are generated from the code (`make gen-config`) and checked by a
test. They are included here as they are in the repository, so this page cannot drift from the code.

- [Configuration](/operators/configuration) explains where values come from, the rule for secrets, and the keys that matter
  in tables grouped by section.
- `playhead config env` prints every environment variable with its default and description.
- `playhead config check` validates a configuration and exits.
- `playhead config example` prints the YAML file below; `playhead config example --env` prints the `.env` file.

## `playhead.example.yaml`

Keys in the YAML file. A secret (the Spotify client secret, the OIDC client secret, `secrets.key`) is never written here: it
comes from its environment variable or from the file named by its `*_file` key.

<<< ../../playhead.example.yaml

## `.env.example`

The same keys as `PLAYHEAD_*` environment variables.

<<< ../../.env.example{sh}
