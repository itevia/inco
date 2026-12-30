# End-to-end tests

This guide sets up end-to-end tests: a test runner sends messages to deployed copies of your iFlows and checks what they produce. inco deploys the copies and tells the runner where they are. The reference is [`inco e2e deploy`](../commands/e2e.md).

## Two suites

| Suite | What runs | Use it to |
|---|---|---|
| `mock` | copies of your iFlows that call **mocks** instead of the real partners | test the logic, on every change, without depending on partners |
| `live` | your iFlows, or copies of them, that call the **test environments of the partners** | test the integration before a release |

## 1. Create the test package and the mocks

In the web UI of the **test tenant**, once:

- create a package for the tests, such as `ItePaymentsE2E`: `inco e2e deploy` never creates packages;
- create the mock iFlows in it, for example an iFlow that answers like the payment partner.

## 2. Declare them in inco.yaml

```yaml
artifacts:
  - id: Payment_Inbound
    package: ItePayments
    version: active
    e2e:
      id: Payment_Inbound_E2E          # the copy, written in full
      package: ItePaymentsE2E
      parameters:                       # externalized parameters of the copy
        entrypoint_address: /e2e/payments
        receiver_address: https://<tenant runtime>/http/mock/payments
  - id: Mock_Payment_Partner
    package: ItePaymentsE2E
    version: active
    purpose: e2e                        # deployed as is, for the tests only
```

- The copy needs its own sender address: two deployed iFlows cannot share one.
- Only externalized parameters can be set. Put addresses and credential **names** here, never passwords: `inco.yaml` is committed.
- Run `inco config validate` to check the rules on every entry.

The keys are described in [The manifest inco.yaml](../concepts/manifest.md#e2e-object).

## 3. Pull and deploy

```
inco pull
inco e2e deploy --suite mock
```

inco deploys the mocks first, then the copies, waits until each one is started, and writes `build/e2e/deployment.json`. Add `build/` to `.gitignore`.

## 4. Run the tests

The test runner reads the [contract file](../commands/e2e.md#contract-file): the deployed IDs, their suite, the fingerprint of their source folder and their endpoints. For example, with `jq`:

```bash
jq -r '.deployments[] | select(.id == "Payment_Inbound_E2E") | .endpoints[0]' build/e2e/deployment.json
```

When a deployment fails, its suite has no entry in the file, so the tests never run against a partial deployment.

## The live suite

When the partners have test environments, test the real integration:

- `e2e_live: true` on an entry deploys the iFlow itself, with the parameter values of its sources;
- a copy with `suite: live` deploys a copy instead, when the entry point of the original must keep a setting the tests cannot use, such as client certificates.

```
inco e2e deploy --suite live
```

!!! warning
    `e2e_live: true` overwrites the draft of the real iFlow and deploys it. Use it on a test tenant only.

## In CI

Run one `inco e2e deploy` at a time per tenant: the copies have fixed IDs, and two runs would overwrite each other.
