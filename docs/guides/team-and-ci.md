# A team and CI

This guide sets up a project that several consultants share, with a CI job that checks it.

## The shared repository

One consultant creates the project, as in [Get started](../get-started.md):

```
inco init --packages ItePayments
inco pull
git init
git add .
git commit -m "Pull the ItePayments iFlows"
```

Then pushes it to the git server of the team (GitHub, GitLab, Azure DevOps...). The others clone it, add their own [profiles](../concepts/connections.md#connection-profiles), and run `inco status` to check that their copy matches the tenant.

!!! tip "Rules that avoid lost work"
    - **Pull before editing in the web UI, and push from a committed state.** `inco push` replaces the draft, and `inco pull` replaces the folder.
    - **Check before replacing.** `inco artifacts diff <id>` shows what a `push` would change on the tenant, or a `pull` locally.
    - **One project, one `.gitattributes`.** Keep the rule written by `inco init`: see [Line endings](windows.md#line-endings).
    - **No secrets in git.** Profiles stay in each home folder; CI uses its own secret store.

## A day of work

```
inco status                          # what differs from the tenant?
inco pull --artifacts Payment_Inbound   # get the latest draft of one iFlow
# ... edit a script ...
inco artifacts diff Payment_Inbound  # what push would change
inco push --artifacts Payment_Inbound
git add packages && git commit -m "Payment_Inbound: EUR by default"
git push
```

A change made in the web UI is brought into git the same way: `inco pull`, check with `git diff`, commit.

## Check the project in CI

In CI, set the four `CPI_*` variables from the secret store of the CI, and do not use profiles. This GitHub Actions job installs inco, checks the manifest, and fails when the tenant differs from the repository, or on an error:

```yaml
name: inco
on:
  pull_request:
  schedule:
    - cron: '0 6 * * 1-5'   # every working day: catch changes made in the web UI

jobs:
  status:
    runs-on: ubuntu-latest
    env:
      CPI_CLIENT_ID: ${{ secrets.CPI_DEV_CLIENT_ID }}
      CPI_CLIENT_SECRET: ${{ secrets.CPI_DEV_CLIENT_SECRET }}
      CPI_TOKEN_URL: ${{ vars.CPI_DEV_TOKEN_URL }}
      CPI_API_URL: ${{ vars.CPI_DEV_API_URL }}
    steps:
      - uses: actions/checkout@v4
      - name: Install inco
        run: |
          curl -fsSL https://raw.githubusercontent.com/itevia/inco/main/install.sh | INCO_VERSION=v0.1.0 sh
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - run: inco config validate
      - run: inco status
```

Pin `INCO_VERSION` so that a new release of inco does not change the job without you.

`inco status` exits with 1 on a difference and 2 on an error. To report differences without failing the job, keep the code:

```bash
code=0
inco status || code=$?
if [ "$code" -eq 1 ]; then echo "::warning::some iFlows differ from the tenant"; fi
if [ "$code" -gt 1 ]; then exit "$code"; fi
```

!!! warning
    `inco diff`, `inco artifacts diff` and `inco artifacts inspect` print parameter values in clear. In CI logs, prefer `inco status`.

## Promote from CI

A promotion job needs two connections, so it uses profiles. Create them in the job from the secrets, and keep the [backups](../concepts/backups.md) between runs, so that inco can detect changes made by hand and refuse to promote reverted content again:

```yaml
  promote-qua:
    runs-on: ubuntu-latest
    environment: qua          # an approval can be required on this environment
    steps:
      - uses: actions/checkout@v4
      - name: Install inco
        run: |
          curl -fsSL https://raw.githubusercontent.com/itevia/inco/main/install.sh | INCO_VERSION=v0.1.0 sh
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - name: Profiles
        env:
          DEV_SECRET: ${{ secrets.CPI_DEV_CLIENT_SECRET }}
          QUA_SECRET: ${{ secrets.CPI_QUA_CLIENT_SECRET }}
        run: |
          printf '%s\n' "$DEV_SECRET" | inco profile add dev --token-url "${{ vars.CPI_DEV_TOKEN_URL }}" --api-url "${{ vars.CPI_DEV_API_URL }}" --client-id "${{ vars.CPI_DEV_CLIENT_ID }}" --client-secret-stdin
          printf '%s\n' "$QUA_SECRET" | inco profile add qua --token-url "${{ vars.CPI_QUA_TOKEN_URL }}" --api-url "${{ vars.CPI_QUA_API_URL }}" --client-id "${{ vars.CPI_QUA_CLIENT_ID }}" --client-secret-stdin
      - name: Restore the backups
        uses: actions/cache/restore@v4
        with:
          path: promote-backups
          key: promote-backups-${{ github.run_id }}
          restore-keys: promote-backups-
      - run: inco promote --from dev --to qua --deploy --backup-dir ./promote-backups
      - name: Keep the backups
        if: always()
        uses: actions/cache/save@v4
        with:
          path: promote-backups
          key: promote-backups-${{ github.run_id }}
```

Run promotions to one target from one place only: backups made on a laptop are not seen by the CI job, and the reverse.
