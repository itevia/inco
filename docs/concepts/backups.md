# Backups and records

`inco promote` and `inco artifacts revert` never replace an iFlow without keeping a copy of it first. These copies make a promotion reversible.

## Where they are

Backups are kept per target profile and per iFlow:

=== "Linux / macOS"

    ```
    ~/.inco/backups/<target profile>/<iFlow ID>/
    ```

=== "Windows"

    ```
    %USERPROFILE%\.inco\backups\<target profile>\<iFlow ID>\
    ```

With `INCO_HOME`, they are under `$INCO_HOME/backups`. With `--backup-dir <folder>`, they are in that folder instead.

## What they hold

| File | Content |
|---|---|
| `<version>-<date>.zip` | the replaced content of the iFlow |
| `<version>-<date>.json` | the iFlow, its package, its version, the version that replaced it, the source profile or `revert`, and the date |
| `last-promoted.json` | what inco last promoted there, and what a revert removed; used to detect a change made by hand, and to refuse promoting reverted content again |
| a parameter file next to a backup | the previous parameter values of an iFlow whose parameters could not be written back; never printed |

- The 10 most recent backups of each iFlow are kept.
- On Linux and macOS, folders are created with mode 700 and files with mode 600. On Windows, they rely on the access rights of your user profile folder.
- `inco artifacts revert <id> --list` lists the backups without calling the tenant.

## Why the records matter

`last-promoted.json` lets inco tell its own changes from changes made by hand:

- if the target was changed in the web UI since inco promoted it, the next promotion is refused unless `--force` is given, and a fix made on the tenant is not lost;
- after a revert, promoting the reverted content again is refused unless `--force` is given, so a CI job that runs again does not bring back a bad version.

## Limits

Backups and records are local to the folder that holds them. A promotion run on another computer, or in CI with its own folder, does not see them. For a team, run promotions from one place, such as a CI job that keeps its `--backup-dir` between runs: see [A team and CI](../guides/team-and-ci.md).
