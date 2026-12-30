# Undo a promotion

A promotion went wrong on qua: the new version fails, and you want the previous one back now. The reference is [`inco artifacts revert`](../commands/promote.md#revert-a-promotion).

## 1. Find the backup

Every promotion backed up what it replaced. List the backups of the iFlow on that tenant, without calling it:

```
$ inco artifacts revert Payment_Inbound --profile clientA_qua --list
DATE              VERSION  REPLACED BY  BY
20261229T125804Z  1.0.6    1.0.7        clientA_dev
```

The first line is the most recent: version 1.0.6, replaced by 1.0.7 promoted from dev.

## 2. Restore it and deploy it

```
$ inco artifacts revert Payment_Inbound --profile clientA_qua --deploy
Payment_Inbound on clientA_qua: current version 1.0.7 (deployed 1.0.7)
Restore backup 1.0.6 of 20261229T125804Z (replaced by 1.0.7, promoted from clientA_dev).
Parameters on clientA_qua are kept. It is deployed after the restore.
Restore it? [y/N] y
Payment_Inbound restored 1.0.6 (was 1.0.7) on clientA_qua, deployed 1.0.6
```

- The current content, 1.0.7, is backed up first: the revert can itself be undone.
- The configured parameters of qua are kept.
- The tenant shows 1.0.6 again, in the design view and, with `--deploy`, in the monitoring.

To restore an older backup, give its date: `--backup 20261201T090000Z`. In CI, or in Git Bash on Windows, add `--yes`: there is no terminal to ask the question.

## 3. Fix, then promote again

After the revert, `inco promote` refuses to promote 1.0.7 to qua again, so a CI job that runs again does not bring it back:

```
Payment_Inbound refused: 1.0.7 was reverted on clientA_qua on 2026-12-29T14:00:10Z; promote with --force to put it back
```

Fix the iFlow on dev, deploy it as 1.0.8, and promote it: the new content is promoted normally, and the refusal is cleared. If the revert was a mistake, `--force` promotes 1.0.7 anyway.

## Undo the revert

The revert made the most recent backup. Run the same command without `--backup` to bring back the content from before the revert:

```
inco artifacts revert Payment_Inbound --profile clientA_qua --deploy
```

## Limits

The backups are in the folder of the computer or CI job that made the promotion: `~/.inco/backups`, or `--backup-dir`. Revert from the same place. See [Backups and records](../concepts/backups.md).
