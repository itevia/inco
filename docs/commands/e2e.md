# End-to-end test commands

For the set-up of a test suite, see the guide [End-to-end tests](../guides/e2e-tests.md). The keys of `inco.yaml` used here are described in [The manifest inco.yaml](../concepts/manifest.md#e2e-object).

## Deploy end-to-end test iFlows

```
inco e2e deploy [--suite mock|live] [--timeout 5m]
```

This command deploys the iFlows that end-to-end tests run against. They are deployed on the tenant of the selected connection, which should be a test tenant. Every deployment belongs to a suite:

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
- **The end-to-end package is created by hand** in the web UI, once: `inco e2e deploy` never creates packages.
- **Deployment rights**: the service key must allow creating, configuring and deploying iFlows, and reading their runtime state and endpoints.
- **Mock drafts are overwritten**, as with `inco push`: pull before editing a mock in the web UI.
- **Live originals are overwritten and redeployed**: with `e2e_live: true`, the real iFlow's draft gets the local content, as with `inco push`, and that content is deployed on the tenant. Use it on a test tenant only, and pull before editing the iFlow in the web UI.
- **Live originals use the values of the sources**: the content sent to the original includes its `parameters.prop`, so the original runs with the parameter values of the sources, which replace any value configured on the tenant. When those values do not suit the tests (an entry point restricted to client certificates, for example), use a live copy instead. The original and its copies need different sender addresses.

If a deployment fails, the others are still processed, a `FAILURE` line names the iFlow, and the command exits with an error. Without any `purpose: e2e`, `e2e` or `e2e_live` entry for the deployed suites, the command prints a message, contacts no tenant, leaves the contract file unchanged and exits successfully.

## Contract file

inco maintains `build/e2e/deployment.json` for the test runner:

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

    ```bash
    cd packages/<package>/<id> && find . -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do sha256sum "$f"; done | sha256sum
    ```

- At the start of every run, the entries of the deployed suites are removed from the file, and the entries of the other suite are kept (the file is deleted if none remain). Its entries are added back only when every deployment of the run succeeds. If any deployment fails, or if authentication fails, the deployed suites have no entry, so their tests never run against a partial or outdated deployment. A run with `--suite live` therefore keeps the `mock` entries, and the reverse.
