# Why inco

**inco** keeps the SAP Integration Suite iFlows of a project in git, compares them with the tenant, promotes them from one tenant to another, and reverts a promotion. It is one program for Linux, macOS and Windows, and it works the same on your computer and in CI.

## Before and after

| Without inco | With inco |
|---|---|
| The iFlow lives only on the tenant. Its history is a list of version numbers, without the reason of each change. | The iFlow is a folder in git: every change has its diff, its author and its message. See [Get started](get-started.md). |
| "Is dev the same as what we have?" means opening each iFlow in the web UI. | [`inco status`](commands/compare.md#status-of-the-project) answers for the whole project in one command, and [`inco diff`](commands/compare.md#differences-of-the-project) shows the lines. |
| A transport is an export, an import and a check, iFlow by iFlow, then the parameters to configure again. | [`inco promote`](commands/promote.md#promote-artifacts) moves the iFlows from one tenant to another and keeps the configured parameters of the target. |
| A bad transport is fixed by hand, from memory of what was there before. | Every promotion backs up what it replaced, and [`inco artifacts revert`](commands/promote.md#revert-a-promotion) restores it. |
| Checking a tenant means clicking through the monitoring. | [`inco artifacts runtime`](commands/inspect.md#show-the-runtime-state-of-an-artifact) and [`inco artifacts inspect`](commands/inspect.md#inspect-an-artifact-on-the-tenant) print the deployed version, the error and the parameters, also as JSON for scripts. |
| End-to-end tests need copies of iFlows, deployed and configured by hand. | [`inco e2e deploy`](commands/e2e.md) deploys the mocks and test copies, and tells the test runner where they are. |

## The risks it removes

**Transporting an untested draft.** inco promotes what runs on the source, not the draft: an iFlow changed after its deployment is refused. See [Drafts and versions](concepts/versions.md#draft-and-deployment).

**Overwriting a fix made by hand on a tenant.** inco remembers what it promoted. If someone changed the target in the web UI since then, the promotion is refused until you decide, with `--force`. See [Backups and records](concepts/backups.md#why-the-records-matter).

**Losing the parameters of a tenant.** A promotion writes back the configured parameters of the target: the addresses and credentials of qua stay those of qua. See [Promote from dev to prod](guides/promotion.md#2-promote-to-qua).

**Having no way back after a bad transport.** The replaced content is backed up before every promotion. One command restores it, and the next promotion refuses to bring the bad version back. See [Undo a promotion](guides/undo-a-promotion.md).

**Pushing over someone else's work.** `inco artifacts diff` shows what a push would change before you push it. See [A team and CI](guides/team-and-ci.md).

**Git changing the files behind your back.** inco keeps the artifacts byte for byte, writes the git rule that prevents line-ending conversion, and tells you when a file differs only by its line endings. See [Line endings](guides/windows.md#line-endings).

## A short session

```
$ inco status
IDENTICAL  Payment_Inbound  (active)  packages/ItePayments/Payment_Inbound
DIFFERENT  Order_Sync       (active)  packages/ItePayments/Order_Sync

$ inco artifacts diff Order_Sync
DIFFERENT Order_Sync (active) packages/ItePayments/Order_Sync
modified     src/main/resources/script/a.groovy
--- tenant/src/main/resources/script/a.groovy
+++ local/src/main/resources/script/a.groovy
@@ -1 +1 @@
-def currency = "USD"
+def currency = "EUR"

$ inco push --artifacts Order_Sync
SUCCESS pushing Order_Sync from packages/ItePayments/Order_Sync

$ inco promote --from clientA_dev --to clientA_qua Payment_Inbound --deploy
```

## What inco does not do

- It handles **iFlows** only. Script collections, value mappings and message mappings are listed and inspected, but not pulled, pushed nor promoted.
- It does not replace SAP Cloud Transport Management for a company that already uses it: it is a tool for the consultants who build and move the iFlows.
- It does not edit iFlows: you keep the web UI for the graphical editor, and git for the history.

## Next

1. [Install inco](install.md).
2. Follow [Get started](get-started.md): about 30 minutes, on a copy of one of your iFlows.
3. Keep [From the SAP web UI to inco](sap-ui-to-inco.md) at hand.
