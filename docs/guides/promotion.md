# Promote from dev to prod

This guide moves iFlows through the tenants of a client, from dev to qua, then from qua to prod. The reference is [`inco promote`](../commands/promote.md#promote-artifacts).

```
   dev  ---- inco promote --deploy ---->  qua  ---- inco promote --deploy ---->  prod
  (tested)                             (tested)
     ^                                    |                                       |
     |                         backups of what was replaced          backups of what was replaced
  your work                         (inco artifacts revert)              (inco artifacts revert)
```

## Before you start

- One [profile](../concepts/connections.md#connection-profiles) per tenant, such as `clientA_dev`, `clientA_qua` and `clientA_prod`.
- The service key of the target can create, change and deploy iFlows.
- The script collections, value mappings and other artifacts the iFlows use are already on the target, at the right version: inco promotes only iFlows.

## 1. Deploy and test on the source

inco promotes **what runs** on the source, not the draft. Deploy the iFlow on dev, test it, and do not change its draft afterwards. Otherwise, the promotion is refused:

```
inco artifacts runtime Payment_Inbound --profile clientA_dev
```

`Status STARTED`, the expected version, and no `Draft  modified since deployment` line: it is ready.

## 2. Promote to qua

```
inco promote --from clientA_dev --to clientA_qua Payment_Inbound --deploy
```

For each iFlow, inco:

1. reads the deployed content on dev;
2. compares it with qua, leaving out the configured parameters: if qua already has it, the iFlow is skipped;
3. refuses it if qua was changed by hand since the last promotion, unless `--force` is given;
4. backs up the content of qua;
5. replaces it, saves the dev version number on qua, and writes back the configured parameters of qua;
6. with `--deploy`, deploys it and waits until it is started or in error.

```
Payment_Inbound 1.0.6 -> 1.0.7 on clientA_qua, deployed

1 promoted, 0 created, 0 skipped, 0 refused, 0 failed
```

A new iFlow is created on qua, with its package if needed, but never deployed: configure its parameters in the web UI first, then deploy it.

## 3. Test on qua, then promote to prod

```
inco promote --from clientA_qua --to clientA_prod Payment_Inbound --deploy
```

Promoting from qua, not from dev, guarantees that prod gets what was tested on qua.

## A whole project at once

In a project, without IDs, inco promotes the iFlows of `inco.yaml`. Narrow them with `--artifacts` or `--packages`:

```
inco promote --from clientA_dev --to clientA_qua --packages ItePayments --deploy
```

inco goes on after a refused or failed iFlow, and exits with a non-zero status if at least one was refused or failed.

## When a promotion is refused

| Message | Cause | What to do |
|---|---|---|
| not deployed, or draft changed after the deployment | the source does not run what you would promote | deploy the source, or use `--version x.y.z` for a single iFlow you want to promote from its draft |
| changed by hand on the target | someone changed the target since inco promoted it | look at the change with `inco artifacts inspect` on the target; bring it back into dev if it is a fix; then promote with `--force` |
| `1.0.7 was reverted on …` | this content was removed by `inco artifacts revert` | fix the iFlow and promote the new version, or use `--force` if the revert was a mistake |

## Try it on one tenant

`--as` and `--as-package` promote a copy within one tenant, without changing the source. It is a safe way to see what a promotion does:

```
inco promote --from clientA_dev --to clientA_dev Payment_Inbound --as Payment_Inbound_Promoted --as-package PromoteTest --version 1.0.7
```

To undo a promotion, see [Undo a promotion](undo-a-promotion.md).
