# From the SAP web UI to inco

What you do by hand in the web UI of SAP Integration Suite, and the inco command that does it.

| In the web UI | With inco |
|---|---|
| Browse the packages in **Design** | [`inco packages list`](commands/inspect.md#list-packages-and-artifacts) |
| Open a package and look at its artifacts | [`inco artifacts list --packages <package>`](commands/inspect.md#list-packages-and-artifacts) |
| Open an iFlow and read its version, its author and its parameters (**Configure**) | [`inco artifacts inspect <id>`](commands/inspect.md#inspect-an-artifact-on-the-tenant) |
| Look at an iFlow in **Monitor → Manage Integration Content** | [`inco artifacts runtime <id>`](commands/inspect.md#show-the-runtime-state-of-an-artifact) |
| **Download** an iFlow as a zip and extract it | [`inco pull`](commands/project.md#pull-artifacts) |
| **Upload** a zip to replace the content of an iFlow | [`inco push`](commands/project.md#push-artifacts) |
| Compare an iFlow with what you have locally | [`inco artifacts status <id>`](commands/compare.md#compare-an-artifact-with-the-tenant), [`inco artifacts diff <id>`](commands/compare.md#show-the-differences-with-the-tenant) |
| Check a whole package against what you have locally | [`inco status`](commands/compare.md#status-of-the-project), [`inco diff`](commands/compare.md#differences-of-the-project) |
| Export from dev, import on qua, **Save as version**, configure the parameters again, **Deploy** | [`inco promote --from <dev> --to <qua> <id> --deploy`](commands/promote.md#promote-artifacts) |
| Import an older export to go back | [`inco artifacts revert <id> --deploy`](commands/promote.md#revert-a-promotion) |
| Copy an iFlow for a test, change its parameters, deploy it | [`inco e2e deploy`](commands/e2e.md) |
| **Copy** an iFlow into another package | [`inco promote --from <p> --to <p> <id> --as <new id> --as-package <package>`](commands/promote.md#promote-artifacts) |

## What stays in the web UI

- Editing iFlows with the graphical editor.
- Creating a new iFlow, and saving its first version.
- Configuring the parameters of an iFlow created on a tenant by a promotion, before its first deployment.
- Credentials, keystores and the other security material.
- Message monitoring and traces.
