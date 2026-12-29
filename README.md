# Welcome to inco

**inco** keeps the SAP Integration Suite artifacts of a project in a git repository: it pulls them from the tenant, compares them with the tenant, pushes them back to the tenant's draft and deploys them for end-to-end tests.<br/>
It works locally and in CI/CD pipelines.<br/>
**inco** reads the manifest `inco.yaml` of the directory where it is invoked.

# Getting started

## Install inco

```go install github.com/itevia/inco/cmd/inco@latest```

or

```sudo curl -L https://github.com/itevia/inco/releases/download/v0.0.3/inco-linux-amd64 -o /usr/local/bin/inco && sudo chmod +x /usr/local/bin/inco```


## Required Configuration

### Where to find information

Client ID, Client Secret, Token URL, URL can be found in **SAP BTP Cockpit -> Instances and Subscriptions -> Instances**.<br/>
Display or create the Key related to the **Service SAP Process Integration Runtime**, plan **api**.
![where key](./img/keywhere.png)

Clicking on key(s), the information will be displayed:<br/>
![what key](./img/keywhat.png)


### Which tenant a command uses

A command that contacts a tenant chooses its connection in this order:

1. the profile given with `--profile <name>`, before or after the command;
2. the profile named by `INCO_PROFILE`;
3. the active profile, set with `inco profile use <name>`;
4. without any profile, the environment variables below, with `tokenURL`/`url` of `inco.yaml` first.

A profile gives the whole connection. When one is used, the command warns on stderr about the `CPI_*` variables and the `tokenURL`/`url` keys it ignores. Commands do not print the profile they use, as kubectl does not print its context: run `inco profile current` to see it. See [Connection profiles](#connection-profiles).

### Connection profiles

Profiles keep the connections of several tenants, for example the dev, qua and prod tenants of several clients, in `~/.inco`. Set `INCO_HOME` to use another folder. None of the `inco profile` commands contacts a tenant.

```bash
# The client secret is asked without echo
inco profile add clientA_qua --token-url https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token \
  --api-url https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com --client-id '<client ID>'

# In a script, read the secret from stdin
printf '%s\n' "$SECRET" | inco profile add clientA_qua --token-url ... --api-url ... --client-id ... --client-secret-stdin

inco profile use clientA_qua     # make it active for every command
inco profile list                # the active profile is marked with *
inco profile current             # the profile the commands use, and why
inco pull --profile clientA_dev  # use another profile once
inco profile remove clientA_dev
```

Use `--force` with `inco profile add` to replace a profile, for example after a secret rotation.

The profiles are kept in two files:

- `~/.inco/config.yaml` holds the active profile and the URLs of each profile;
- `~/.inco/credentials.yaml` holds the client IDs and secrets. inco creates it with mode `600`, and refuses to read it when other users can read it: fix it with `chmod 600 ~/.inco/credentials.yaml`. Under WSL, keep `INCO_HOME` on the Linux filesystem, not under `/mnt/c`, where every file appears readable by everyone.

The secrets are never printed. In CI, do not use profiles: set the `CPI_*` variables, as below.

### Environment variables

Used only when no profile is selected.

| Field Name | Additional info    |
|------------|--------------------|
| CPI_CLIENT_ID       |  |
| CPI_CLIENT_SECRET   |  |
|CPI_TOKEN_URL| safer - loaded if not in the yaml config (tokenURL) |
|CPI_API_URL| safer - loaded if not in the yaml config (url) |


### Project configuration file - Manifest

Create a inco.yaml file at root of your project, with `inco init` or by hand. Check it with `inco config validate`.

A manifest that cannot be read, because of a YAML syntax error or a value of the wrong type such as `e2e_live: oui`, makes every command fail with the line of the problem. Unknown keys are ignored by the commands and reported by `inco config validate`.

#### Root Object

| Field Name | Type | Additional info    |
|------------|------|--------------------|
| tokenURL       |string| Required 
| url      |string| Required
| artifacts      |[Artifact]| Optional - list of artifacts to download with `inco pull`, send back with `inco push` and deploy for end-to-end tests with `inco e2e deploy`

#### Artifact Object

Only integration flows (iFlows) are supported for now.

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - iFlow ID
| package      |string| Required - Integration Suite package ID (its technical name, not its display name), also the folder name used to store the artifact: `packages/<package>/<id>/`
| version     |string| Required - `active` or `x.x.x`
| e2e         |[E2E] or [[E2E]]| Optional - test copies of this iFlow deployed by `inco e2e deploy`: one E2E object (a `mock` copy) or a list of E2E objects, at most one per suite. Ignored by `pull` and `push`
| purpose     |string| Optional - only `e2e`: the iFlow exists only for end-to-end tests (for example a mock) and is deployed as is by `inco e2e deploy`. Pulled and pushed like any other artifact
| e2e_live    |bool| Optional, default `false` - the iFlow itself is deployed by `inco e2e deploy` for the live end-to-end suite, against the real test environments of its partners. Can be combined with a `mock` copy, not with a `live` copy nor with `purpose: e2e`. Ignored by `pull` and `push`

#### E2E Object

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id         |string| Required - full ID of the test copy, written in full. Must differ from the artifact `id`
| package    |string| Required - Integration Suite package ID holding the copy. Must differ from the artifact `package`
| suite      |string| Optional, default `mock` - `mock` or `live`: the end-to-end suite the copy belongs to. Two copies of an artifact cannot share a suite
| parameters |map[string]string| Optional - externalized parameter values set on the copy, such as sender paths or receiver addresses. Used as written, no variable substitution



## Manifest usage preview
Below you can see a manifest **inco** will use as input.<br>
The manifest must be at project root.

```
tokenURL: https://<tenant>.authentication.eu10.hana.ondemand.com
url: https://<tenant>.hana.ondemand.com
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

## Validate the manifest

```inco config validate```

This command checks the `inco.yaml` of the current folder without contacting the tenant, so it needs no `CPI_*` variable. It reports every problem at once, sorted by line:

- YAML syntax errors;
- unknown keys, at the root, in an entry and in an `e2e` copy, which are usually typos;
- values of the wrong type, such as `e2e_live: oui` or `e2e: 3`;
- the rules that the commands apply to an entry, including the end-to-end rules, on every entry;
- a `version` that is neither `active` nor `x.y.z`. Write `1.0.7`, not `1.0`: YAML reads `1.0` as a number;
- an `id` declared twice, and an `e2e` copy whose `id` is already used by another entry or copy.

The obsolete keys `testPaths` and `uploadScripts` are reported as warnings.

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

```bash
inco config validate && inco status
```

## Create a project

```inco init [--packages <id>]...```

This command creates `inco.yaml` in the current folder. It writes no other file and creates no folder.

- Without `--packages`, the manifest holds an empty list, `artifacts: []`, and the tenant is not contacted.
- With `--packages`, inco reads the iFlows of these packages on the tenant and declares each of them, sorted by package then ID:

```
$ inco init --packages ItePayments,IteOrders
created inco.yaml with 3 iFlows from 2 packages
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
- The tenant is read with the environment variables only: `CPI_TOKEN_URL`, `CPI_API_URL`, `CPI_CLIENT_ID` and `CPI_CLIENT_SECRET`. The generated manifest holds no `tokenURL` nor `url`.
- If any request fails, for example on an unknown package or rejected credentials, no file is written and the exit code is 1.
- `inco init` refuses to run when `inco.yaml` already exists, and leaves it unchanged. To add iFlows to an existing project, edit the manifest.

`inco e2e deploy` writes `build/e2e/deployment.json`, which changes on every run. Add `build/` to the `.gitignore` of the project.

## List packages and artifacts

```inco packages list [--json]```

```inco artifacts list [--packages <id>]... [--type <type>]... [--json]```

These commands take an inventory of the tenant. They only read from it: nothing is created, changed or deployed.

- `inco packages list` lists the integration packages, with the columns `ID`, `NAME`, `VERSION` and `MODIFIED` (UTC date).
- `inco artifacts list` lists the designtime artifacts of the packages, with the columns `PACKAGE`, `TYPE`, `ID`, `NAME` and `VERSION`.
  - `--packages` lists only these packages. The flag can be repeated (`--packages A --packages B`) or take comma-separated IDs (`--packages A,B`). Without it, every package of the tenant is listed.
  - `--type` lists only these types: `iflow`, `value-mapping`, `message-mapping`, `script-collection`. Like `--packages`, it can be repeated or take comma-separated values. Without it, every type is listed. Restricting the types also reduces the number of requests to the tenant: one request per package and per type.

These two commands do not need an `inco.yaml`. They read `url` and `tokenURL` from it when it exists, and otherwise `CPI_API_URL` and `CPI_TOKEN_URL`. The credentials always come from `CPI_CLIENT_ID` and `CPI_CLIENT_SECRET`.

The output is sorted (packages by ID, artifacts by package, type, then ID), so two runs on an unchanged tenant print the same output. Only the result goes to stdout. If any request fails, for example on an unknown package or a type the credentials cannot read, the command prints nothing on stdout and exits with an error that names the package and the type.

`--json` prints a JSON array instead of the table, for scripts. Like every `--json` output of inco, it is indented with two spaces; `jq -c` gives one line back:

```bash
inco artifacts list --packages ItePayments --type iflow --json
# [
#   {
#     "packageId": "ItePayments",
#     "type": "iflow",
#     "id": "Payment_Inbound",
#     "name": "Payment Inbound",
#     "version": "1.0.7"
#   }
# ]

inco artifacts list --json | jq 'group_by(.type) | map({type: .[0].type, count: length})'
```

Package objects have the keys `id`, `name`, `version` and `modified` (RFC 3339 UTC timestamp, empty when unknown).

## Status of the project

```inco status [--artifacts <id>,...] [--packages <package>,...]```

This command compares every artifact declared in `inco.yaml` with the tenant and prints one line per artifact, in the order of `inco.yaml`. It is read-only: it changes neither the local folders nor the tenant.

```
$ inco status
IDENTICAL  Payment_Inbound  (active)  packages/ItePayments/Payment_Inbound
DIFFERENT  Order_Sync       (active)  packages/ItePayments/Order_Sync
MISSING    Mock_Backend     (active)  packages/ItePaymentsE2E/Mock_Backend
ERROR      Legacy_Flow      (1.0.3)   download of Legacy_Flow (1.0.3): unexpected status code: 404 - not found
```

| State | Meaning |
|-------|---------|
| `IDENTICAL` | the local folder has the same content as the tenant |
| `DIFFERENT` | the contents differ |
| `MISSING` | the local folder `packages/<package>/<id>/` does not exist, for example before the first `inco pull` |
| `ERROR` | invalid entry, unreadable folder or failed download; the reason is printed, and the next artifacts are still compared |

Each artifact is compared with the tenant at the `version` of its entry, as with `inco artifacts status <id>`, and with the same rules: the timestamp comment of `metainfo.prop` and `parameters.prop` is ignored. For an entry pinned to a version such as `1.0.3`, `IDENTICAL` therefore means that `inco pull` would change nothing, not that `inco push` would change nothing: push compares with the `active` draft.

`--artifacts` and `--packages` restrict the comparison to some entries, with the same rules as for [selective pull and push](#selective-pull-and-push).

| Exit code | Meaning |
|-----------|---------|
| 0 | every artifact is identical |
| 1 | at least one artifact is different or missing locally, and none is in error |
| 2 | at least one artifact is in error, or incorrect usage, missing `inco.yaml`, unknown selection, rejected credentials... |

For example, in a CI job, to warn about differences but stop on an error:

```bash
code=0
inco status || code=$?
if [ "$code" -eq 1 ]; then echo "some artifacts differ from the tenant"; fi
if [ "$code" -gt 1 ]; then exit "$code"; fi
```

To see which files or lines differ for one artifact, use [`inco artifacts status <id>`](#compare-an-artifact-with-the-tenant) or [`inco artifacts diff <id>`](#show-the-differences-with-the-tenant).

## Differences of the project

```inco diff [--artifacts <id>,...] [--packages <package>,...]```

This command shows the lines that differ between the tenant and the local content of every artifact declared in `inco.yaml`, in the order of `inco.yaml`. It finds the same differences as [`inco status`](#status-of-the-project) and, for each artifact, prints what [`inco artifacts diff <id>`](#show-the-differences-with-the-tenant) prints. It is read-only.

```
$ inco diff
DIFFERENT Order_Sync (active) packages/ItePayments/Order_Sync
modified     src/main/resources/script/a.groovy
--- tenant/src/main/resources/script/a.groovy
+++ local/src/main/resources/script/a.groovy
@@ -1 +1 @@
-println 'hello'
+println 'edited'
MISSING Mock_Backend (active) packages/ItePaymentsE2E/Mock_Backend
```

- An identical artifact prints nothing. When the whole project is identical, the output is empty.
- `MISSING` means that the local folder does not exist. Its content is not shown, and the artifact is not downloaded: `inco pull --artifacts <id>` fetches it.
- An artifact that cannot be compared (invalid entry, unreadable folder, failed download) is reported on stderr, as `ERROR <id> (<version>) <reason>`, and the next artifacts are still compared. `inco diff > project.diff` therefore writes only the differences.
- `--artifacts` and `--packages` restrict the comparison, as for `inco status`.
- The output is colored in a terminal. Set `NO_COLOR=1` to disable colors.

The exit codes are those of `inco status`: 0 if every artifact is identical, 1 if at least one differs or is missing locally, 2 if at least one is in error or on any other error. For example, in a CI job, to keep the differences as an artifact of the job but stop on an error:

```bash
code=0
inco diff > project.diff || code=$?
if [ "$code" -gt 1 ]; then exit "$code"; fi
```

> **Warning**: the values of `parameters.prop` are printed in clear, including in CI logs and in `project.diff`. Use `inco status` in CI if they are sensitive.

## Compare an artifact with the tenant

```inco artifacts status <id> [--path <folder>] [--version active|x.x.x]```

This command tells whether the local content of an iFlow is the same as its content on the tenant. It is read-only: it changes neither the local folder nor the tenant.

- When `inco.yaml` declares the artifact, its ID is enough: the local folder is `packages/<package>/<id>/` and the version is the one of the entry.
- Otherwise, `--path` gives the local folder, and the version is `active` by default.
- `--path` and `--version` always take precedence over `inco.yaml`.

```
$ inco artifacts status Payment_Inbound
DIFFERENT Payment_Inbound (active) packages/ItePayments/Payment_Inbound
  local   <sha256>
  remote  <sha256>
  modified     src/main/resources/script/a.groovy
  local only   src/main/resources/script/b.groovy
  remote only  src/main/resources/script/c.groovy
```

The two SHA-256 are computed like the `fingerprint` of the [contract file](#contract-file), with one exception: the timestamp comment (`#Fri Dec 18 17:19:48 UTC 2026`) of `metainfo.prop` and `parameters.prop` is ignored, because the tenant regenerates it. The values can therefore differ from those of the contract file. Everything else is compared strictly: a stray file in the local folder or line endings converted by git count as differences, since `inco push` would send them too.

| Exit code | Meaning |
|-----------|---------|
| 0 | identical |
| 1 | different |
| 2 | error: incorrect usage, missing configuration or folder, failed request... |

For example, in a CI job, to warn about a difference but stop on an error:

```bash
code=0
inco artifacts status Payment_Inbound || code=$?
if [ "$code" -eq 1 ]; then echo "Payment_Inbound differs from the tenant"; fi
if [ "$code" -gt 1 ]; then exit "$code"; fi
```

The tenant settings are read as for `inco artifacts list`: `inco.yaml` is optional.

## Show the differences with the tenant

```inco artifacts diff <id> [--path <folder>] [--version active|x.x.x]```

This command shows the lines that differ between the tenant and the local content of an iFlow, so what `inco push` would change. `inco artifacts status` only names the files. Both commands take the same arguments, find the same differences and use the same exit codes: 0 identical, 1 different, 2 error. Like `status`, `diff` is read-only.

```
$ inco artifacts diff Payment_Inbound
DIFFERENT Payment_Inbound (active) packages/ItePayments/Payment_Inbound
modified     src/main/resources/script/a.groovy
--- tenant/src/main/resources/script/a.groovy
+++ local/src/main/resources/script/a.groovy
@@ -1,3 +1,3 @@
 def total = 0
-def currency = "USD"
+def currency = "EUR"
 return total
```

- Lines starting with `-` are on the tenant, lines starting with `+` are in the local folder.
- Nothing is printed when the contents are identical.
- Binary files are reported with `Binary files differ`, without their content.
- In `metainfo.prop` and `parameters.prop`, the ignored timestamp line is not counted in the line numbers.
- The output is colored in a terminal. Set `NO_COLOR=1` to disable colors.

> **Warning**: the values of `parameters.prop` are printed in clear, including in CI logs. Use `inco artifacts status` in CI if they are sensitive.

## Inspect an artifact on the tenant

```inco artifacts inspect <id> [--version active|x.x.x] [--resources] [--json]```

This command shows what the tenant knows about an iFlow at design time: the real version behind `active`, its package, who created and last changed it and when, and its externalized parameters with the values configured on the tenant. It is read-only and needs no local folder.

```
$ inco artifacts inspect Payment_Inbound
ID           Payment_Inbound
Version      1.0.7 (active)
Package      ItePayments
Name         Payment Inbound
Description  
Sender       
Receiver     
Created      2026-11-02T08:15:00Z by someone@example.com
Modified     2026-12-15T10:06:03Z by sb-technical-user

PARAMETER       TYPE         VALUE
SAP_ProfileId   xsd:string   iflmap
endpoint        xsd:string   /payments
```

- The version is the one of `--version`, otherwise the `version` of the `inco.yaml` entry with that ID, otherwise `active`. `(active)` follows the real version number when `active` was inspected.
- Dates are in UTC. After an `inco push`, the modifier is the technical user of the API credentials.
- Parameters are sorted by key and include those added by the tenant, such as `SAP_ProfileId`.
- `--resources` adds the list of the iFlow's files (scripts, mappings, WSDL, XSD) with their type and size, without downloading them. It costs one more request to the tenant.
- `--json` prints one JSON object, indented with two spaces. Its `resources` key is only present with `--resources`.
- The tenant settings are read as for `inco artifacts list`: `inco.yaml` is optional.
- On any error, such as an iFlow or version that the tenant does not find, nothing is printed on stdout and the exit code is 1.

> **Warning**: parameter values are printed in clear, including in CI logs. They may hold credentials or internal addresses.

## Show the runtime state of an artifact

```inco artifacts runtime <id> [--json]```

This command shows what runs on the tenant for a deployed artifact: its status, the deployed version, who deployed it and when, its deployment error, and its entry points. It works for every deployed type: iFlows, script collections, value mappings, message mappings, and so on. It is read-only and needs no local folder.

```
$ inco artifacts runtime Payment_Inbound
ID        Payment_Inbound
Name      Payment Inbound
Type      INTEGRATION_FLOW
Status    STARTED
Version   1.0.7
Deployed  2026-12-10T19:57:16Z by someone@example.com
Draft     modified since deployment, 2026-12-15T10:06:03Z by sb-technical-user

PROTOCOL   URL
SOAP       https://<runtime host>/cxf/payments
```

- `Status` is the tenant's value: `STARTED`, `STARTING` or `ERROR`. An artifact that is not deployed shows `Status  NOT DEPLOYED`.
- For an iFlow, `Draft` compares the active draft with the deployment. `modified since deployment` means that the draft was saved after the deployment, for example by an `inco push`, so what runs may differ from the draft even when the version numbers are the same. The comparison uses dates, not content: a push of identical content also counts as modified. Other types have no `Draft` line.
- On `ERROR`, the `Error` line gives the cause of the deployment failure. When the tenant cuts its error message, the cause is read from what remains and ends with `(truncated by the tenant)`.
- Dates are in UTC.
- `--json` prints one JSON object, indented with two spaces. `error` is only present on `ERROR`, and `draft` only for iFlows. An artifact that is not deployed gives `{"id": "<id>", "status": "NOT_DEPLOYED"}`.
- The exit code is 0 whenever the state could be read, including `ERROR` and not deployed. A script checks the state from the JSON, for example `inco artifacts runtime Payment_Inbound --json | jq -e '.status == "STARTED"'`. On a failed request, nothing is printed on stdout and the exit code is 1.
- The tenant settings are read as for `inco artifacts list`: `inco.yaml` is optional.

> **Warning**: entry point URLs and error messages are printed as the tenant gives them, including in CI logs. They may hold internal host names.

## Pull artifacts

```inco pull```

For each entry of `artifacts`, **inco** downloads the iFlow at the requested version and extracts it into `<projectRoot>/packages/<package>/<id>/`:

```
packages/
  <package>/
    <id>/
      META-INF/MANIFEST.MF
      src/main/resources/...
```

> **Warning**: an existing `packages/<package>/<id>/` folder is fully replaced by the downloaded content, so local changes not pushed to the tenant are lost. Commit before pulling.

If an artifact fails, the other artifacts are still pulled and the command exits with an error.

## Selective pull and push

```
inco pull [--artifacts <id>,...] [--packages <package>,...]
inco push [--artifacts <id>,...] [--packages <package>,...]
```

With `--artifacts` or `--packages`, `pull` and `push` only handle the selected entries of `inco.yaml`, and among them only the artifacts whose local content differs from the tenant. Both flags are repeatable and accept comma-separated values. When both are given, the selection is their union. They only select entries declared in `inco.yaml`: an ID or a package that matches no entry is an error, and nothing is pulled or pushed.

```bash
inco pull --artifacts Payment_Inbound,Order_Sync
inco push --packages ItePayments
```

Each selected artifact is compared like with `inco artifacts status`, ignoring the timestamp comment of `metainfo.prop` and `parameters.prop`:

- `pull` compares the local folder with the entry's `version`. The folder is replaced only if the contents differ or the folder does not exist.
- `push` compares the local folder with the `active` draft, the one it overwrites, whatever the entry's `version`. Only differing artifacts are sent.

An identical artifact is reported as `UNCHANGED` and left as is, on both sides:

```
UNCHANGED Order_Sync (active) packages/ItePayments/Order_Sync
SUCCESS pulling Payment_Inbound (active) into packages/ItePayments/Payment_Inbound
```

A selective `push` downloads each selected artifact before deciding, so it is slower than a plain `push`. Without either flag, `pull` and `push` handle every entry without comparing, as described in [Pull artifacts](#pull-artifacts) and [Push artifacts](#push-artifacts).

> **Warning**: a difference does not tell which side changed. A selective `pull` still overwrites local changes that were not pushed, and a selective `push` still overwrites changes made in the Web UI. Run `inco artifacts diff <id>` first to see what would be replaced.

## Push artifacts

```inco push```

For each entry of `artifacts`, **inco** zips the local folder `<projectRoot>/packages/<package>/<id>/` and replaces the content of the iFlow `<id>` on the tenant:

- the content is always sent to the iFlow draft (`active` version); the entry's `version` is only used by `inco pull` and is ignored here,
- the iFlow must already exist on the tenant: push only updates, it never creates an iFlow,
- push does not deploy the iFlow to the runtime.

> **Warning**: push overwrites the tenant draft. Changes made in the Web UI since your last `inco pull` are lost. Pull before editing, and push from a committed state.

The update fails if the iFlow is locked, for example when someone has it open in edit mode in the Web UI. The tenant's error message is printed.

If an artifact fails (invalid entry, missing local folder, rejected update), the other artifacts are still pushed and the command exits with an error.

## Promote artifacts

```
inco promote --from <profile> --to <profile> [iFlow ID...]
```

`inco promote` moves iFlows from the tenant of one [connection profile](#connection-profiles) to the tenant of another, for example from dev to qua, then from qua to prod. The content goes straight from tenant to tenant, never through your local folder.

```sh
# Promote two iFlows from dev to qua, then deploy them on qua
inco promote --from clientA_dev --to clientA_qua Payment_Inbound Payment_Outbound --deploy

# In a project: promote the iFlows of inco.yaml, here those of one package
inco promote --from clientA_qua --to clientA_prod --packages ItePayments
```

With IDs, no `inco.yaml` is needed. With no ID, the iFlows of `inco.yaml` are promoted, narrowed by `--artifacts` and `--packages` as in `inco pull`. The `version` key of `inco.yaml` is not used. `--from` and `--to` are both required. The global `--profile` flag, `INCO_PROFILE` and the `CPI_*` variables are not used.

**On the source**, inco promotes what runs there. The iFlow must be deployed, its deployed version must be its current version, and no change may have been saved in its draft after the deployment. Otherwise it is refused, with the reason.

`--version x.y.z`, with a single iFlow, promotes the current content of the iFlow when its current version is `x.y.z`, even if it is not deployed. The API of the tenant can only read the current version of an iFlow, so the content is that of the draft, as it is now.

**On the target**, for each iFlow:

| The iFlow on the target | What inco does |
|---|---|
| has the promoted content already | skips it: `already at 1.0.7` |
| was changed by hand since inco promoted it there, or, with no record of a promotion, after its last deployment | refuses it, unless `--force` is given |
| would get back the content that [`inco artifacts revert`](#revert-a-promotion) removed from it | refuses it, unless `--force` is given: `1.0.7 was reverted on clientA_qua on …` |
| does not exist | creates it, with its package if needed, and keeps the parameter values of the source. It is never deployed: configure its parameters on the target, then deploy it |
| otherwise | backs up its content, replaces it, saves the source version on the target, and keeps the configured parameters of the target |

The comparison leaves out the configured parameters and the date comments that the tenant writes. The output shows each iFlow, such as `Payment_Inbound 1.0.6 -> 1.0.7 on clientA_prod`, then a summary.

**Deployment.** Without `--deploy`, nothing is deployed: the target still runs its previous versions, and a promotion from the target takes the versions deployed there. With `--deploy`, each promoted iFlow is deployed, and inco waits until it is started or in error (`--timeout`, 5 minutes by default). An iFlow whose parameters could not be written back is never deployed. Its previous parameter values are saved in a file next to its backup, readable only by you, and they are never printed.

**Backups.** Before an iFlow is replaced, its content is saved in `~/.inco/backups/<target profile>/<iFlow ID>/`, under `$INCO_HOME` when it is set:

- `<version>-<date>.zip` holds the replaced content, and `<version>-<date>.json` records the iFlow, its package, its version, the version that replaced it, the source profile and the date;
- `last-promoted.json` records what inco last promoted there; it is used to detect a change made by hand;
- folders are created with mode 700, files with mode 600, and the 10 most recent backups of each iFlow are kept.

`--backup-dir <folder>` keeps the backups and records elsewhere. In CI, keep that folder between runs, for example as a job artifact or a cache:

```sh
inco promote --from clientA_qua --to clientA_prod Payment_Inbound --deploy --backup-dir ./promote-backups
```

**Exit status.** inco goes on with the other iFlows after a refused or failed one. The command exits with a non-zero status when at least one iFlow was refused or failed.

**Test within one tenant.** `--as <ID>` promotes a single iFlow under another ID, and `--as-package <ID>` into another package. The package ID may only contain letters, digits and `_`. Both are the only way to promote within one tenant, where the source iFlow is never changed:

```sh
inco promote --from clientA_dev --to clientA_dev Payment_Inbound --as Payment_Inbound_Promoted --as-package PromoteTest --version 1.0.7
```

**Limits.**

- Only iFlows are promoted. Script collections, value mappings and other artifacts that an iFlow uses must already be on the target, at the right version.
- Backups are only on the computer, or in the CI folder, that ran the promotion.
- Only the current version of an iFlow can be read through the API, so an older saved version cannot be promoted.

## Revert a promotion

```
inco artifacts revert <iFlow ID> [--backup <date>] [--list] [--deploy] [--yes]
```

`inco artifacts revert` restores an iFlow from one of the [backups](#promote-artifacts) that `inco promote` keeps, on the tenant of the selected profile (`--profile`, `INCO_PROFILE` or the active profile; a profile is required, since backups are kept per profile).

```sh
# See the backups of an iFlow on qua
inco artifacts revert Payment_Inbound --profile clientA_qua --list

# Restore the most recent one, and deploy it
inco artifacts revert Payment_Inbound --profile clientA_qua --deploy

# Restore an older one, without a question (CI)
inco artifacts revert Payment_Inbound --profile clientA_qua --backup 20261201T090000Z --yes
```

`--list` prints the backups, the most recent first, without calling the tenant:

```
DATE              VERSION  REPLACED BY  BY
20261229T140010Z  1.0.7    1.0.6        revert
20261229T125804Z  1.0.6    1.0.7        clientA_dev
```

**Confirmation.** inco reads the iFlow on the tenant and shows what it replaces, then asks `Restore it? [y/N]`. Only `y` or `yes` goes on. `--yes` (`-y`) skips the question. Without a terminal, as in CI, `--yes` is required: without it, the command stops before calling the tenant. When the tenant already holds the content of the backup, nothing is asked nor changed.

**Restore.** The current content is backed up first, like a promotion does, so a revert can be undone. The content of the backup is uploaded, and the configured parameters of the tenant are kept. No new version is saved: the tenant takes the version of the backup. After a revert from 1.0.7 to 1.0.6, the tenant shows 1.0.6, and with `--deploy`, runs 1.0.6. inco reads the iFlow again and fails if the tenant shows another version or another content:

```
Payment_Inbound restored 1.0.6 (was 1.0.7) on clientA_qua, deployed 1.0.6
```

Without `--deploy`, nothing is deployed, and the tenant still runs its previous version.

**Undo a revert.** The backup made by a revert is the most recent one, so a second `inco artifacts revert` without `--backup` brings back the content from before the first revert. To go further back, pick a date from `--list` with `--backup`.

**Next promotion.** After a revert, `inco promote` refuses, without `--force`, to promote again the content that the revert removed, for example when a CI job runs again. Any other content, such as a fixed version, is promoted normally, and a change made by hand on the tenant after the revert is still detected. The next successful promotion of the iFlow clears this.

**Limits.** Backups and records are local to the backup folder (`~/.inco/backups`, or `--backup-dir`). A revert done on one computer is not seen by a promotion run elsewhere with its own backup folder. A revert adds a backup, and the 10 most recent backups are kept.

## Deploy end-to-end test iFlows

```inco e2e deploy [--suite mock|live] [--timeout 5m]```

This command deploys the iFlows that end-to-end tests run against. They are deployed on the tenant of the manifest, which should be a test tenant. Every deployment belongs to a suite:

- `mock`: the mocks (`purpose: e2e`) and the `mock` copies (`e2e` objects without `suite`, or with `suite: mock`). Tests of this suite run against copies that call mocks;
- `live`: the originals of the entries with `e2e_live: true`, and the `live` copies (`suite: live`). Tests of this suite run against an iFlow that calls the real test environments of its partners.

An iFlow is tested live in one of two ways, never both:

- **its original** (`e2e_live: true`), when the tests can call it as it is;
- **a live copy** (`suite: live`), when its entry point must keep a production-only setting the tests cannot use, such as client certificate authentication. The copy has the same content and only overrides the parameters it lists, typically the sender address and authentication; the parameters it does not list, such as the partner's address and credential, keep the values of the iFlow content. The original is never sent nor deployed by the live suite.

Without `--suite`, both suites are deployed. With `--suite mock` or `--suite live`, only that suite is deployed; any other value fails before contacting the tenant. The command only processes the entries of `artifacts` that have `purpose: e2e`, an `e2e` block or `e2e_live: true`, in this order:

1. **Mocks first**: each `purpose: e2e` entry, in declaration order. The content of `packages/<package>/<id>/` is sent to the draft of the iFlow `<id>`, like `inco push`, then the iFlow is deployed. The mock must already exist on the tenant: it is never created.
2. **Mock copies next**: each `mock` copy, in declaration order. A copy of `packages/<package>/<id>/` is created with the copy's `id` in its `package`, or replaces the draft of that iFlow if it already exists. In the copy, `Bundle-SymbolicName` is set to the copy's `id`; every other file is the same. The copy's `parameters` are then set on it, and the copy is deployed. The original iFlow on the tenant is never read or changed by a copy.
3. **Live suite last**, in declaration order: for each entry, its `live` copy, built and deployed like a mock copy, or else its original when it has `e2e_live: true`. The content of `packages/<package>/<id>/` is sent to the draft of the original `<id>`, like `inco push`, then the original is deployed under its own ID. It must already exist on the tenant: it is never created. No parameter is set on the original, and the `parameters` of the copies only apply to those copies.

Rules to know:

- **Parameters**: each key of a copy's `parameters` must be an externalized parameter of the iFlow, otherwise that copy fails before it is deployed and the message names the key. Parameters not listed keep the values from the iFlow content. A copy usually needs its own sender path: two deployed iFlows cannot share an HTTP address.
- **No secrets in parameters**: `inco.yaml` is committed. Put addresses, paths and credential **names** there, never passwords or keys.
- **Wait and timeout**: after each deployment, inco waits until the tenant reports the iFlow as started for this deployment. If the tenant reports an error, its message is printed. `--timeout` is the maximum wait for each deployment (default 5 minutes). A start can take a few minutes; raise it on slow tenants.
- **Every run redeploys**: the content is sent and deployed even if nothing changed.
- **One run at a time per tenant**: copies have fixed IDs, so two runs on the same tenant overwrite each other. Serialize CI jobs that use the same tenant.
- **The end-to-end package is created by hand** in the Web UI, once: inco never creates packages.
- **Deployment rights**: the service key must allow creating, configuring and deploying iFlows, and reading their runtime state and endpoints.
- **Mock drafts are overwritten**, as with `inco push`: pull before editing a mock in the Web UI.
- **Live originals are overwritten and redeployed**: with `e2e_live: true`, the real iFlow's draft gets the local content, as with `inco push`, and that content is deployed on the tenant. Use it on a test tenant only, and pull before editing the iFlow in the Web UI.
- **Live originals use the values of the sources**: the content sent to the original includes its `parameters.prop`, so the original runs with the parameter values of the sources, which replace any value configured on the tenant. When those values do not suit the tests (an entry point restricted to client certificates, for example), use a live copy instead. The original and its copies need different sender addresses.

### Contract file

inco maintains `<projectRoot>/build/e2e/deployment.json` for the test runner:

```json
{
  "deployments": [
    {
      "id": "<MOCK IFLOW ID>",
      "package": "<E2E PACKAGE ID>",
      "suite": "mock",
      "source": { "id": "<MOCK IFLOW ID>", "package": "<E2E PACKAGE ID>" },
      "fingerprint": "<sha256>",
      "endpoints": ["https://<tenant runtime>/http/<mock path>"]
    },
    {
      "id": "<IFLOW ID>_E2E",
      "package": "<E2E PACKAGE ID>",
      "suite": "mock",
      "source": { "id": "<IFLOW ID>", "package": "<PACKAGE ID>" },
      "fingerprint": "<sha256>",
      "endpoints": ["https://<tenant runtime>/http/e2e/<path>"]
    },
    {
      "id": "<IFLOW ID>",
      "package": "<PACKAGE ID>",
      "suite": "live",
      "source": { "id": "<IFLOW ID>", "package": "<PACKAGE ID>" },
      "fingerprint": "<sha256>",
      "endpoints": ["https://<tenant runtime>/http/<path>"]
    }
  ]
}
```

- `deployments` lists the `mock` suite, then the `live` suite, each in deployment order. A contract written before suites existed has no `suite`: its entries are read as `mock`. `endpoints` lists the URLs of the iFlow's entry points, or `[]` if it has none. The tenant lists them a few seconds after the start, so inco waits up to 60 seconds for at least one to appear before writing `[]`: an iFlow without an HTTP sender adds about a minute to the run.
- `fingerprint` identifies the content of the source folder `packages/<source.package>/<source.id>/`. A test runner can recompute it to detect a folder changed since the last deployment. It is the SHA-256 of the `sha256sum` listing of the folder's files, sorted by path:

  ```
  cd packages/<package>/<id> && find . -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do sha256sum "$f"; done | sha256sum
  ```

- At the start of every run, the entries of the deployed suites are removed from the file, and the entries of the other suite are kept (the file is deleted if none remain). Its entries are added back only when every deployment of the run succeeds. If any deployment fails, or if authentication fails, the deployed suites have no entry, so their tests never run against a partial or outdated deployment. A run with `--suite live` therefore keeps the `mock` entries, and the reverse.

If a deployment fails, the others are still processed, a `FAILURE` line names the iFlow, and the command exits with an error. Without any `purpose: e2e`, `e2e` or `e2e_live` entry for the deployed suites, the command prints a message, contacts no tenant, leaves the contract file unchanged and exits successfully.
