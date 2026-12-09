# Welcome to inco

**inco** tests scripts and provides the resources to the associated SAP integration flow.<br/>
To be used in CICD pipelines to easily test and upload every script used in you SAP iflow.<br/>
**inco** will search a manifest file inco.yaml where it is invoked.

# Getting started

## Install Dependencies

Install groovy<br/>
```sudo apt-get install groovy```<br/>
Then verify installation<br/>
```groovy --version```



## Install inco

```go install https://github.com/itevia/inco/cmd/inco@latest```

or

```sudo curl -L https://github.com/itevia/inco/releases/download/v0.0.3/inco-linux-amd64 -o /usr/local/bin/inco && sudo chmod +x /usr/local/bin/inco```


## Required Configuration

### Where to find information

Client ID, Client Secret, Token URL, URL can be found in **SAP BTP Cockpit -> Instances and Subscriptions -> Instances**.<br/>
Display or create the Key related to the **Service SAP Process Integration Runtime**, plan **api**.
![where key](./img/keywhere.png)

Clicking on key(s), the information will be displayed:<br/>
![what key](./img/keywhat.png)


### Environment variables

| Field Name | Additional info    |
|------------|--------------------|
| CPI_CLIENT_ID       |  |
| CPI_CLIENT_SECRET   |  |
|CPI_TOKEN_URL| safer - loaded if not in the yaml config (tokenURL) |
|CPI_API_URL| safer - loaded if not in the yaml config (url) |


### Project configuration file - Manifest

Create a inco.yaml file at root of your project

#### Root Object

| Field Name | Type | Additional info    |
|------------|------|--------------------|
| tokenURL       |string| Required 
| url      |string| Required
| testPaths       |[string]| Required - list of paths to find test scripts to run
| uploadScripts      |[Iflow]| Required - list of UploadScript
| artifacts      |[Artifact]| Optional - list of artifacts to download with `inco pull`, send back with `inco push` and deploy for end-to-end tests with `inco e2e deploy`

#### Iflow Object

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - 
| version      |string| Required - `active` or `x.x.x`
| scripts     |[Script]| Required - 

#### Script Object

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - 
| type      |string| Required - `groovy`
| path     |string| Required - path to find script to upload

#### Artifact Object

Only integration flows (iFlows) are supported for now.

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - iFlow ID
| package      |string| Required - Integration Suite package ID (its technical name, not its display name), also the folder name used to store the artifact: `packages/<package>/<id>/`
| version     |string| Required - `active` or `x.x.x`
| e2e         |[E2E]| Optional - test copy of this iFlow deployed by `inco e2e deploy`. Ignored by `pull` and `push`
| purpose     |string| Optional - only `e2e`: the iFlow exists only for end-to-end tests (for example a mock) and is deployed as is by `inco e2e deploy`. Pulled and pushed like any other artifact
| e2e_live    |bool| Optional, default `false` - the iFlow itself is deployed by `inco e2e deploy` for the live end-to-end suite, against the real test environments of its partners. Can be combined with `e2e`, not with `purpose: e2e`. Ignored by `pull` and `push`

#### E2E Object

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id         |string| Required - full ID of the test copy, written in full. Must differ from the artifact `id`
| package    |string| Required - Integration Suite package ID holding the copy. Must differ from the artifact `package`
| parameters |map[string]string| Optional - externalized parameter values set on the copy, such as sender paths or receiver addresses. Used as written, no variable substitution



## Manifest usage preview
Below you can see a manifest **inco** will use as input.<br>
The manifest must be at project root.

```
tokenURL: https://<tenant>.authentication.eu10.hana.ondemand.com
url: https://<tenant>.hana.ondemand.com
testPaths:
  - tools/runTests.groovy
uploadScripts:
  - id: <IFLOW ID>
    version: active
    scripts:
      - id: script1.groovy
        type: groovy
        path: src/script1.groovy
      - id: script2.groovy
        type: groovy
        path: src/script2.groovy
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
  - id: <MOCK IFLOW ID>
    package: <E2E PACKAGE ID>
    version: active
    purpose: e2e
```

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

## Push artifacts

```inco push```

For each entry of `artifacts`, **inco** zips the local folder `<projectRoot>/packages/<package>/<id>/` and replaces the content of the iFlow `<id>` on the tenant:

- the content is always sent to the iFlow draft (`active` version); the entry's `version` is only used by `inco pull` and is ignored here,
- the iFlow must already exist on the tenant: push only updates, it never creates an iFlow,
- push does not deploy the iFlow to the runtime.

> **Warning**: push overwrites the tenant draft. Changes made in the Web UI since your last `inco pull` are lost. Pull before editing, and push from a committed state.

The update fails if the iFlow is locked, for example when someone has it open in edit mode in the Web UI. The tenant's error message is printed.

If an artifact fails (invalid entry, missing local folder, rejected update), the other artifacts are still pushed and the command exits with an error.

## Deploy end-to-end test iFlows

```inco e2e deploy [--suite mock|live] [--timeout 5m]```

This command deploys the iFlows that end-to-end tests run against. They are deployed on the tenant of the manifest, which should be a test tenant. Every deployment belongs to a suite:

- `mock`: the mocks (`purpose: e2e`) and the copies (`e2e` block). Tests of this suite run against copies that call mocks;
- `live`: the originals of the entries with `e2e_live: true`. Tests of this suite run against the real iFlow, which calls the real test environments of its partners.

Without `--suite`, both suites are deployed. With `--suite mock` or `--suite live`, only that suite is deployed; any other value fails before contacting the tenant. The command only processes the entries of `artifacts` that have `purpose: e2e`, an `e2e` block or `e2e_live: true`, in this order:

1. **Mocks first**: each `purpose: e2e` entry, in declaration order. The content of `packages/<package>/<id>/` is sent to the draft of the iFlow `<id>`, like `inco push`, then the iFlow is deployed. The mock must already exist on the tenant: it is never created.
2. **Copies next**: each entry with an `e2e` block, in declaration order. A copy of `packages/<package>/<id>/` is created as `e2e.id` in `e2e.package`, or replaces the draft of `e2e.id` if it already exists. In the copy, `Bundle-SymbolicName` is set to `e2e.id`; every other file is the same. The values of `e2e.parameters` are then set on the copy, and the copy is deployed. The original iFlow on the tenant is never read or changed by the copy.
3. **Live originals last**: each entry with `e2e_live: true`, in declaration order. The content of `packages/<package>/<id>/` is sent to the draft of the iFlow `<id>`, like `inco push`, then the iFlow is deployed under its own ID. It must already exist on the tenant: it is never created. No parameter is set: the original keeps the externalized parameter values configured on the tenant, and `e2e.parameters` only apply to the copy.

Rules to know:

- **Parameters**: each key of `e2e.parameters` must be an externalized parameter of the iFlow, otherwise the entry fails before anything is deployed and the message names the key. Parameters not listed keep the values from the iFlow content. A copy usually needs its own sender path: two deployed iFlows cannot share an HTTP address.
- **No secrets in parameters**: `inco.yaml` is committed. Put addresses, paths and credential **names** there, never passwords or keys.
- **Wait and timeout**: after each deployment, inco waits until the tenant reports the iFlow as started for this deployment. If the tenant reports an error, its message is printed. `--timeout` is the maximum wait for each deployment (default 5 minutes). A start can take a few minutes; raise it on slow tenants.
- **Every run redeploys**: the content is sent and deployed even if nothing changed.
- **One run at a time per tenant**: copies have fixed IDs, so two runs on the same tenant overwrite each other. Serialize CI jobs that use the same tenant.
- **The end-to-end package is created by hand** in the Web UI, once: inco never creates packages.
- **Deployment rights**: the service key must allow creating, configuring and deploying iFlows, and reading their runtime state and endpoints.
- **Mock drafts are overwritten**, as with `inco push`: pull before editing a mock in the Web UI.
- **Live originals are overwritten and redeployed**: with `e2e_live: true`, the real iFlow's draft gets the local content, as with `inco push`, and that content is deployed on the tenant. Use it on a test tenant only, and pull before editing the iFlow in the Web UI.
- **Live originals use the tenant's configuration**: live tests run with the parameter values configured on the tenant, not with the `parameters.prop` of the sources. Configure them there to point to the partners' test environments. The original and its copy need different sender addresses.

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
