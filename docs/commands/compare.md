# Compare commands

These commands compare local folders with the tenant. They are read-only: they change neither the local folders nor the tenant. See [How inco compares](../concepts/comparison.md) for the rules they share.

## Status of the project

```
inco status [--artifacts <id>,...] [--packages <package>,...]
```

This command compares every artifact declared in `inco.yaml` with the tenant and prints one line per artifact, in the order of `inco.yaml`.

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

When some files of an artifact differ only by line endings, its line ends with `(2 files differ only by line endings)`, and a note on stderr links to the repair: see [Line endings](../guides/windows.md#line-endings).

Each artifact is compared with the tenant at the `version` of its entry. For an entry pinned to a version such as `1.0.3`, `IDENTICAL` therefore means that `inco pull` would change nothing, not that `inco push` would change nothing: push compares with the `active` draft.

`--artifacts` and `--packages` restrict the comparison to some entries, with the same rules as for [selective pull and push](project.md#selective-pull-and-push).

| Exit code | Meaning |
|-----------|---------|
| 0 | every artifact is identical |
| 1 | at least one artifact is different or missing locally, and none is in error |
| 2 | at least one artifact is in error, or incorrect usage, missing `inco.yaml`, unknown selection, rejected credentials... |

For example, in a CI job, to warn about differences but stop on an error:

=== "Linux / macOS"

    ```bash
    code=0
    inco status || code=$?
    if [ "$code" -eq 1 ]; then echo "some artifacts differ from the tenant"; fi
    if [ "$code" -gt 1 ]; then exit "$code"; fi
    ```

=== "Windows (PowerShell)"

    ```powershell
    inco status
    $code = $LASTEXITCODE
    if ($code -eq 1) { Write-Host "some artifacts differ from the tenant" }
    if ($code -gt 1) { exit $code }
    ```

To see which files or lines differ for one artifact, use [`inco artifacts status <id>`](#compare-an-artifact-with-the-tenant) or [`inco artifacts diff <id>`](#show-the-differences-with-the-tenant).

## Differences of the project

```
inco diff [--artifacts <id>,...] [--packages <package>,...]
```

This command shows the lines that differ between the tenant and the local content of every artifact declared in `inco.yaml`, in the order of `inco.yaml`. It finds the same differences as [`inco status`](#status-of-the-project) and, for each artifact, prints what [`inco artifacts diff <id>`](#show-the-differences-with-the-tenant) prints.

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

The exit codes are those of `inco status`. For example, in a CI job, to keep the differences as an artifact of the job but stop on an error:

=== "Linux / macOS"

    ```bash
    code=0
    inco diff > project.diff || code=$?
    if [ "$code" -gt 1 ]; then exit "$code"; fi
    ```

=== "Windows (PowerShell)"

    ```powershell
    inco diff > project.diff
    if ($LASTEXITCODE -gt 1) { exit $LASTEXITCODE }
    ```

!!! warning
    The values of `parameters.prop` are printed in clear, including in CI logs and in `project.diff`. Use `inco status` in CI if they are sensitive.

## Compare an artifact with the tenant

```
inco artifacts status <id> [--path <folder>] [--version active|x.x.x]
```

This command tells whether the local content of an iFlow is the same as its content on the tenant.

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

A file that differs only by line endings is listed as `modified     <path> (line endings only)`.

| Exit code | Meaning |
|-----------|---------|
| 0 | identical |
| 1 | different |
| 2 | error: incorrect usage, missing configuration or folder, failed request... |

For example, in a CI job, to warn about a difference but stop on an error:

=== "Linux / macOS"

    ```bash
    code=0
    inco artifacts status Payment_Inbound || code=$?
    if [ "$code" -eq 1 ]; then echo "Payment_Inbound differs from the tenant"; fi
    if [ "$code" -gt 1 ]; then exit "$code"; fi
    ```

=== "Windows (PowerShell)"

    ```powershell
    inco artifacts status Payment_Inbound
    $code = $LASTEXITCODE
    if ($code -eq 1) { Write-Host "Payment_Inbound differs from the tenant" }
    if ($code -gt 1) { exit $code }
    ```

`inco.yaml` is optional: without it, give `--path`, and the connection comes from the profile or the `CPI_*` variables.

## Show the differences with the tenant

```
inco artifacts diff <id> [--path <folder>] [--version active|x.x.x]
```

This command shows the lines that differ between the tenant and the local content of an iFlow, so what `inco push` would change. `inco artifacts status` only names the files. Both commands take the same arguments, find the same differences and use the same exit codes: 0 identical, 1 different, 2 error.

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

!!! warning
    The values of `parameters.prop` are printed in clear, including in CI logs. Use `inco artifacts status` in CI if they are sensitive.
