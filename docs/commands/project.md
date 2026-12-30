# Project commands

These commands work on a project: a folder with an `inco.yaml` manifest, usually a git repository. See [The manifest inco.yaml](../concepts/manifest.md) for its keys.

## Create a project

```
inco init [--packages <id>]...
```

This command creates `inco.yaml` in the current folder. In a git repository, it also creates or completes `.gitattributes`, so that git never converts the line endings of the artifacts (see [Line endings](../guides/windows.md#line-endings)).

- Without `--packages`, the manifest holds an empty list, `artifacts: []`, and the tenant is not contacted.
- With `--packages`, inco reads the iFlows of these packages on the tenant and declares each of them, sorted by package then ID:

```
$ inco init --packages ItePayments,IteOrders
created inco.yaml with 3 iFlows from 2 packages
created .gitattributes: git keeps the artifacts as on the tenant, without line-ending conversion
next: inco pull

$ cat inco.yaml
artifacts:
  - id: Order_Inbound
    package: IteOrders
    version: active
  - id: Payment_Inbound
    package: ItePayments
    version: active
  - id: Payment_Outbound
    package: ItePayments
    version: active
```

- Every entry gets `version: active`, so `inco pull` and `inco push` both work on the draft. To pin an entry to a saved version, replace `active` with its number, such as `1.0.7`.
- Only iFlows are declared, since they are the only type that `pull` and `push` handle. The other artifacts of the packages are not requested.
- The tenant is the one of the selected profile, or of the `CPI_*` variables (see [Which tenant a command uses](../concepts/connections.md#which-tenant-a-command-uses)). The generated manifest holds no `tokenURL` nor `url`.
- If any request fails, for example on an unknown package or rejected credentials, no file is written and the exit code is 1.
- `inco init` refuses to run when `inco.yaml` already exists, and leaves it unchanged. To add iFlows to an existing project, edit the manifest.

`inco e2e deploy` writes `build/e2e/deployment.json`, which changes on every run. Add `build/` to the `.gitignore` of the project.

## Validate the manifest

```
inco config validate
```

This command checks the `inco.yaml` of the current folder without contacting the tenant, so it needs no connection. It reports every problem at once, sorted by line:

- YAML syntax errors;
- unknown keys, at the root, in an entry and in an `e2e` copy, which are usually typos;
- values of the wrong type, such as `e2e_live: oui` or `e2e: 3`;
- the rules that the commands apply to an entry, including the end-to-end rules, on every entry;
- a `version` that is neither `active` nor `x.y.z`. Write `1.0.7`, not `1.0`: YAML reads `1.0` as a number;
- an `id` declared twice, and an `e2e` copy whose `id` is already used by another entry or copy.

It reports as warnings:

- the obsolete keys `testPaths` and `uploadScripts`;
- in a git repository, a `.gitattributes` without the rule `packages/** -text`, with the steps to repair the project (see [Line endings](../guides/windows.md#line-endings)).

```
$ inco config validate
inco.yaml:2: artifacts[0]: id, package and version are required (id="A", package="", version="active")
inco.yaml:3: artifacts[0]: unknown key "pakage"
inco.yaml:5: artifacts[0]: unknown key "e2e_lve"
inco.yaml:8: artifacts[1]: version "1.0" must be "active" or x.y.z, such as 1.0.7
inco.yaml:9: artifacts[2]: id "A" is already declared at line 2
inco.yaml: 5 errors
```

The exit code is 0 when the manifest is valid, even with warnings, 1 when it holds an error, and 2 when it cannot be checked, for example when `inco.yaml` is missing. In CI, run it first:

=== "Linux / macOS"

    ```bash
    inco config validate && inco status
    ```

=== "Windows (PowerShell)"

    ```powershell
    inco config validate; if ($LASTEXITCODE -eq 0) { inco status }
    ```

## Pull artifacts

```
inco pull
```

For each entry of `artifacts`, inco downloads the iFlow at the requested version and extracts it into `packages/<package>/<id>/`:

```
packages/
  <package>/
    <id>/
      META-INF/MANIFEST.MF
      src/main/resources/...
```

!!! warning
    An existing `packages/<package>/<id>/` folder is fully replaced by the downloaded content, so local changes not pushed to the tenant are lost. Commit before pulling.

If an artifact fails, the other artifacts are still pulled and the command exits with an error.

An iFlow holding two files whose names differ only by case, such as `Mapping.groovy` and `mapping.groovy`, is refused, and its folder is left as it is: macOS and Windows would write both as one file.

## Push artifacts

```
inco push
```

For each entry of `artifacts`, inco zips the local folder `packages/<package>/<id>/` and replaces the content of the iFlow `<id>` on the tenant:

- the content is always sent to the iFlow draft (`active` version); the entry's `version` is only used by `inco pull` and is ignored here;
- the iFlow must already exist on the tenant: push only updates, it never creates an iFlow;
- push does not deploy the iFlow to the runtime.

!!! warning
    Push overwrites the tenant draft. Changes made in the web UI since your last `inco pull` are lost. Pull before editing, and push from a committed state.

The update fails if the iFlow is locked, for example when someone has it open in edit mode in the web UI. The tenant's error message is printed.

If an artifact fails (invalid entry, missing local folder, rejected update), the other artifacts are still pushed and the command exits with an error.

## Selective pull and push

```
inco pull [--artifacts <id>,...] [--packages <package>,...]
inco push [--artifacts <id>,...] [--packages <package>,...]
```

With `--artifacts` or `--packages`, `pull` and `push` only handle the selected entries of `inco.yaml`, and among them only the artifacts whose local content differs from the tenant. Both flags are repeatable and accept comma-separated values. When both are given, the selection is their union. They only select entries declared in `inco.yaml`: an ID or a package that matches no entry is an error, and nothing is pulled or pushed.

```
inco pull --artifacts Payment_Inbound,Order_Sync
inco push --packages ItePayments
```

Each selected artifact is compared as described in [How inco compares](../concepts/comparison.md):

- `pull` compares the local folder with the entry's `version`. The folder is replaced only if the contents differ or the folder does not exist.
- `push` compares the local folder with the `active` draft, the one it overwrites, whatever the entry's `version`. Only differing artifacts are sent.

An identical artifact is reported as `UNCHANGED` and left as is, on both sides:

```
UNCHANGED Order_Sync (active) packages/ItePayments/Order_Sync
SUCCESS pulling Payment_Inbound (active) into packages/ItePayments/Payment_Inbound
```

A selective `push` downloads each selected artifact before deciding, so it is slower than a plain `push`. Without either flag, `pull` and `push` handle every entry without comparing.

!!! warning
    A difference does not tell which side changed. A selective `pull` still overwrites local changes that were not pushed, and a selective `push` still overwrites changes made in the web UI. Run `inco artifacts diff <id>` first to see what would be replaced.
