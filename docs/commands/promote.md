# Promote and revert

`inco promote` moves iFlows from one tenant to another, and `inco artifacts revert` undoes a promotion. For a walk-through, see [Promote from dev to prod](../guides/promotion.md) and [Undo a promotion](../guides/undo-a-promotion.md).

## Promote artifacts

```
inco promote --from <profile> --to <profile> [iFlow ID...]
```

`inco promote` moves iFlows from the tenant of one [connection profile](../concepts/connections.md#connection-profiles) to the tenant of another, for example from dev to qua, then from qua to prod. The content goes straight from tenant to tenant, never through your local folder.

```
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

**Backups.** Before an iFlow is replaced, its content is saved. See [Backups and records](../concepts/backups.md). `--backup-dir <folder>` keeps the backups and records elsewhere. In CI, keep that folder between runs, for example as a job artifact or a cache:

```
inco promote --from clientA_qua --to clientA_prod Payment_Inbound --deploy --backup-dir ./promote-backups
```

**Exit status.** inco goes on with the other iFlows after a refused or failed one. The command exits with a non-zero status when at least one iFlow was refused or failed.

**Test within one tenant.** `--as <ID>` promotes a single iFlow under another ID, and `--as-package <ID>` into another package. The package ID may only contain letters, digits and `_`. Both are the only way to promote within one tenant, where the source iFlow is never changed:

```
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

`inco artifacts revert` restores an iFlow from one of the [backups](../concepts/backups.md) that `inco promote` keeps, on the tenant of the selected profile (`--profile`, `INCO_PROFILE` or the active profile; a profile is required, since backups are kept per profile).

```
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

**Confirmation.** inco reads the iFlow on the tenant and shows what it replaces, then asks `Restore it? [y/N]`. Only `y` or `yes` goes on. `--yes` (`-y`) skips the question. Without a terminal, as in CI or in Git Bash on Windows, `--yes` is required: without it, the command stops before calling the tenant. When the tenant already holds the content of the backup, nothing is asked nor changed.

**Restore.** The current content is backed up first, like a promotion does, so a revert can be undone. The content of the backup is uploaded, and the configured parameters of the tenant are kept. No new version is saved: the tenant takes the version of the backup. After a revert from 1.0.7 to 1.0.6, the tenant shows 1.0.6, and with `--deploy`, runs 1.0.6. inco reads the iFlow again and fails if the tenant shows another version or another content:

```
Payment_Inbound restored 1.0.6 (was 1.0.7) on clientA_qua, deployed 1.0.6
```

Without `--deploy`, nothing is deployed, and the tenant still runs its previous version.

**Undo a revert.** The backup made by a revert is the most recent one, so a second `inco artifacts revert` without `--backup` brings back the content from before the first revert. To go further back, pick a date from `--list` with `--backup`.

**Next promotion.** After a revert, `inco promote` refuses, without `--force`, to promote again the content that the revert removed, for example when a CI job runs again. Any other content, such as a fixed version, is promoted normally, and a change made by hand on the tenant after the revert is still detected. The next successful promotion of the iFlow clears this.

**Limits.** Backups and records are local to the backup folder (`~/.inco/backups`, or `--backup-dir`). A revert done on one computer is not seen by a promotion run elsewhere with its own backup folder. A revert adds a backup, and the 10 most recent backups are kept.
