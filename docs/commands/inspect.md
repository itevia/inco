# Inspect the tenant

These commands only read from the tenant: nothing is created, changed or deployed. They need no `inco.yaml`: they read `url` and `tokenURL` from it when it exists, and otherwise take the connection of the profile or of the `CPI_*` variables (see [Which tenant a command uses](../concepts/connections.md#which-tenant-a-command-uses)).

## List packages and artifacts

```
inco packages list [--json]
inco artifacts list [--packages <id>]... [--type <type>]... [--json]
```

- `inco packages list` lists the integration packages, with the columns `ID`, `NAME`, `VERSION` and `MODIFIED` (UTC date).
- `inco artifacts list` lists the designtime artifacts of the packages, with the columns `PACKAGE`, `TYPE`, `ID`, `NAME` and `VERSION`.
    - `--packages` lists only these packages. The flag can be repeated (`--packages A --packages B`) or take comma-separated IDs (`--packages A,B`). Without it, every package of the tenant is listed.
    - `--type` lists only these types: `iflow`, `value-mapping`, `message-mapping`, `script-collection`. Like `--packages`, it can be repeated or take comma-separated values. Without it, every type is listed. Restricting the types also reduces the number of requests to the tenant: one request per package and per type.

The output is sorted (packages by ID, artifacts by package, type, then ID), so two runs on an unchanged tenant print the same output. Only the result goes to stdout. If any request fails, for example on an unknown package or a type the credentials cannot read, the command prints nothing on stdout and exits with an error that names the package and the type.

`--json` prints a JSON array instead of the table, for scripts. Like every `--json` output of inco, it is indented with two spaces; `jq -c` gives one line back:

```
$ inco artifacts list --packages ItePayments --type iflow --json
[
  {
    "packageId": "ItePayments",
    "type": "iflow",
    "id": "Payment_Inbound",
    "name": "Payment Inbound",
    "version": "1.0.7"
  }
]
```

Package objects have the keys `id`, `name`, `version` and `modified` (RFC 3339 UTC timestamp, empty when unknown).

## Inspect an artifact on the tenant

```
inco artifacts inspect <id> [--version active|x.x.x] [--resources] [--json]
```

This command shows what the tenant knows about an iFlow at design time: the real version behind `active`, its package, who created and last changed it and when, and its externalized parameters with the values configured on the tenant. It needs no local folder.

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
- On any error, such as an iFlow or version that the tenant does not find, nothing is printed on stdout and the exit code is 1.

!!! warning
    Parameter values are printed in clear, including in CI logs. They may hold credentials or internal addresses.

## Show the runtime state of an artifact

```
inco artifacts runtime <id> [--json]
```

This command shows what runs on the tenant for a deployed artifact: its status, the deployed version, who deployed it and when, its deployment error, and its entry points. It works for every deployed type: iFlows, script collections, value mappings, message mappings, and so on. It needs no local folder.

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

!!! warning
    Entry point URLs and error messages are printed as the tenant gives them, including in CI logs. They may hold internal host names.
