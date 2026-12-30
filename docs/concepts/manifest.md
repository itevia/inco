# The manifest inco.yaml

`inco.yaml` at the root of a project lists the iFlows of the project. Create it with [`inco init`](../commands/project.md#create-a-project) or by hand, and check it with [`inco config validate`](../commands/project.md#validate-the-manifest). inco reads the `inco.yaml` of the folder where it is run.

A manifest that cannot be read, because of a YAML syntax error or a value of the wrong type such as `e2e_live: oui`, makes every command fail with the line of the problem. Unknown keys are ignored by the commands and reported by `inco config validate`.

## Example

```yaml
artifacts:
  - id: Payment_Inbound
    package: ItePayments
    version: active
  - id: Order_Sync
    package: ItePayments
    version: 1.0.7          # pinned: inco pull fetches this saved version
```

A project with end-to-end tests:

```yaml
artifacts:
  - id: <IFLOW ID>
    package: <PACKAGE ID>
    version: active
    e2e:
      id: <IFLOW ID>_E2E
      package: <E2E PACKAGE ID>
      parameters:
        entrypoint_address: /e2e/<path>
        receiver_address: https://<tenant runtime>/http/<mock path>
  - id: <SECURED IFLOW ID>
    package: <PACKAGE ID>
    version: active
    e2e:
      - id: <SECURED IFLOW ID>_E2E
        package: <E2E PACKAGE ID>
        parameters:
          entrypoint_address: /e2e/<path>
          entrypoint_authorization: RoleBased
          receiver_address: https://<tenant runtime>/http/<mock path>
      - id: <SECURED IFLOW ID>_Live
        package: <E2E PACKAGE ID>
        suite: live
        parameters:
          entrypoint_address: /live/<path>
          entrypoint_authorization: RoleBased
  - id: <MOCK IFLOW ID>
    package: <E2E PACKAGE ID>
    version: active
    purpose: e2e
```

## Root object

| Key | Type | Description |
|---|---|---|
| `tokenURL` | string | Optional - token URL of the tenant, used when no profile is selected (see [Which tenant a command uses](connections.md#which-tenant-a-command-uses)) |
| `url` | string | Optional - API URL of the tenant, used when no profile is selected |
| `artifacts` | [Artifact] | the iFlows of the project, downloaded by `inco pull`, sent back by `inco push`, promoted by `inco promote` and deployed for end-to-end tests by `inco e2e deploy` |

## Artifact object

Only integration flows (iFlows) are supported for now.

| Key | Type | Description |
|---|---|---|
| `id` | string | Required - iFlow ID |
| `package` | string | Required - package ID (its technical name, not its display name), also the folder name: `packages/<package>/<id>/` |
| `version` | string | Required - `active` or `x.y.z` (see [Drafts and versions](versions.md)) |
| `e2e` | [E2E] or [[E2E]] | Optional - test copies of this iFlow deployed by `inco e2e deploy`: one E2E object (a `mock` copy) or a list of E2E objects, at most one per suite. Ignored by `pull` and `push` |
| `purpose` | string | Optional - only `e2e`: the iFlow exists only for end-to-end tests (for example a mock) and is deployed as is by `inco e2e deploy`. Pulled and pushed like any other artifact |
| `e2e_live` | bool | Optional, default `false` - the iFlow itself is deployed by `inco e2e deploy` for the live end-to-end suite, against the real test environments of its partners. Can be combined with a `mock` copy, not with a `live` copy nor with `purpose: e2e`. Ignored by `pull` and `push` |

## E2E object

| Key | Type | Description |
|---|---|---|
| `id` | string | Required - full ID of the test copy. Must differ from the artifact `id` |
| `package` | string | Required - package ID holding the copy. Must differ from the artifact `package` |
| `suite` | string | Optional, default `mock` - `mock` or `live`: the end-to-end suite the copy belongs to. Two copies of an artifact cannot share a suite |
| `parameters` | map[string]string | Optional - externalized parameter values set on the copy, such as sender paths or receiver addresses. Used as written, no variable substitution |

!!! warning
    `inco.yaml` is committed. Never put a password or a key in it: only addresses, paths and credential **names**.

## Files of a project

| Path | Committed | Written by |
|---|---|---|
| `inco.yaml` | yes | you, or `inco init` |
| `.gitattributes` | yes | `inco init` (see [Line endings](../guides/windows.md#line-endings)) |
| `packages/<package>/<id>/` | yes | `inco pull` |
| `build/e2e/deployment.json` | no: add `build/` to `.gitignore` | `inco e2e deploy` |
