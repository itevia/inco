# Commands

Every command prints its own help with `--help`, for example `inco promote --help`. The global flag `--profile <name>` picks the connection, before or after the command (see [Which tenant a command uses](concepts/connections.md#which-tenant-a-command-uses)).

## Project

| Command | What it does |
|---|---|
| [`inco init`](commands/project.md#create-a-project) | creates `inco.yaml`, empty or with the iFlows of tenant packages, and `.gitattributes` in a git repository |
| [`inco config validate`](commands/project.md#validate-the-manifest) | checks `inco.yaml` without contacting the tenant |
| [`inco pull`](commands/project.md#pull-artifacts) | downloads the iFlows of `inco.yaml` into `packages/<package>/<id>/` |
| [`inco push`](commands/project.md#push-artifacts) | sends `packages/<package>/<id>/` to the draft of each iFlow, without deploying |

## Compare with the tenant

| Command | What it does |
|---|---|
| [`inco status`](commands/compare.md#status-of-the-project) | one line per artifact of `inco.yaml`: identical, different, missing or in error |
| [`inco diff`](commands/compare.md#differences-of-the-project) | the lines that differ, for every artifact of `inco.yaml` |
| [`inco artifacts status`](commands/compare.md#compare-an-artifact-with-the-tenant) | the files that differ, for one iFlow |
| [`inco artifacts diff`](commands/compare.md#show-the-differences-with-the-tenant) | the lines that differ, for one iFlow |

## Inspect the tenant

| Command | What it does |
|---|---|
| [`inco packages list`](commands/inspect.md#list-packages-and-artifacts) | the integration packages |
| [`inco artifacts list`](commands/inspect.md#list-packages-and-artifacts) | the designtime artifacts of the packages |
| [`inco artifacts inspect`](commands/inspect.md#inspect-an-artifact-on-the-tenant) | the version, authors and configured parameters of an iFlow |
| [`inco artifacts runtime`](commands/inspect.md#show-the-runtime-state-of-an-artifact) | what runs on the tenant: status, deployed version, error, entry points |

## Promote and revert

| Command | What it does |
|---|---|
| [`inco promote`](commands/promote.md#promote-artifacts) | moves iFlows from one tenant to another, keeping the target parameters and backing up what it replaces |
| [`inco artifacts revert`](commands/promote.md#revert-a-promotion) | restores a backup made by a promotion or a revert |

## End-to-end tests

| Command | What it does |
|---|---|
| [`inco e2e deploy`](commands/e2e.md#deploy-end-to-end-test-iflows) | deploys the mocks and the test copies, and writes `build/e2e/deployment.json` |

## Profiles and version

| Command | What it does |
|---|---|
| [`inco profile add`, `use`, `list`, `current`, `remove`](commands/profile.md#manage-profiles) | manage the connections kept in `~/.inco` |
| [`inco version`](commands/profile.md#print-the-version) | the version, commit and platform of the binary |
