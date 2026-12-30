# Drafts and versions

An iFlow on a tenant has three states that matter to inco:

```
            inco push                  save as version            deploy
 local  ------------------>  draft  -------------------> saved  ----------> deployed
 folder <------------------ (active)                    1.0.7               (runtime)
            inco pull
```

| State | What it is | How inco reads it |
|---|---|---|
| **Draft** | the content you edit in the web UI, called `active` in the API | `version: active` in `inco.yaml`, `--version active` |
| **Saved version** | a number such as `1.0.7`, given by **Save as version** in the web UI | `version: 1.0.7`, `--version 1.0.7`: only while it is the current version, see below |
| **Deployed version** | what runs on the tenant | [`inco artifacts runtime <id>`](../commands/inspect.md#show-the-runtime-state-of-an-artifact) |

## What each command reads and writes

- `inco pull` reads the `version` of each entry of `inco.yaml`.
- `inco push` always writes the draft, whatever the `version`. It saves no version and deploys nothing.
- `inco promote` reads what is deployed on the source, writes the target, and saves there the version number of the source. It deploys only with `--deploy`.
- `inco artifacts revert` writes the content of a backup, and the tenant then shows the version number of that backup. It deploys only with `--deploy`.
- `inco e2e deploy` writes the drafts of the mocks and copies, and deploys them.

## The API reads only the current version

The API of the tenant gives the content of an iFlow at `active` or at its current version number. An older saved version cannot be read: once `1.0.8` is saved, `1.0.7` is no longer available to `inco pull`, `inco artifacts status` or `inco promote`. Keep the history in git instead: each commit of `packages/` is a version you can go back to.

## Draft and deployment

The draft can differ from what runs: a `push` changes the draft and leaves the deployment as it is. `inco artifacts runtime <id>` shows `Draft  modified since deployment` in that case.

For the same reason, `inco promote` refuses a source iFlow whose draft was changed after its deployment: it promotes only what runs, so that what you tested is what you transport.
