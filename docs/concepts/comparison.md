# How inco compares

`inco status`, `inco diff`, `inco artifacts status`, `inco artifacts diff`, the selective `pull` and `push`, and `inco promote` all compare two contents of an iFlow. They follow the same rules.

## What is compared

inco downloads the iFlow from the tenant, extracts it as `inco pull` would, and compares it file by file with the local folder `packages/<package>/<id>/`:

- a file present on both sides with other bytes is **modified**;
- a file present only in the local folder is **local only**;
- a file present only on the tenant is **remote only**.

Two SHA-256 summarize each side, computed like the `fingerprint` of the [contract file](../commands/e2e.md#contract-file).

## What is ignored

The tenant regenerates the timestamp comment of `metainfo.prop` and `parameters.prop`, such as `#Fri Dec 18 17:19:48 UTC 2026`, each time it serves an iFlow. inco ignores that line on both sides. The fingerprints can therefore differ from those of the contract file.

`inco promote` also leaves out the configured parameters of the target, since it keeps them.

## What is not ignored

Everything else is compared strictly, since `inco push` would send it too:

- a stray file in the local folder, such as `.DS_Store` on macOS;
- line endings converted by git. inco marks those files `(line endings only)`, and prints a note on stderr: see [Line endings](../guides/windows.md#line-endings).

## What a difference tells

A difference does not tell which side changed: a change made in the web UI and a local change look the same. Before a `pull` or a `push` that would replace the other side, run `inco artifacts diff <id>`: lines starting with `-` are on the tenant, lines starting with `+` are local.

## Exit codes

| Code | `status`, `diff`, `artifacts status`, `artifacts diff` |
|---|---|
| 0 | identical |
| 1 | different, or missing locally |
| 2 | error |

A CI job can tell a difference from a failure of the tenant. See [A team and CI](../guides/team-and-ci.md).
