# Get started

This tutorial takes about 30 minutes. You make a full cycle on your own dev tenant: connect, take an iFlow into git, change it, compare it, send it back, transport it, then undo the transport.

It works on a **copy** of one of your iFlows, in a new package `IncoTutorial`: your real iFlows are never changed, and **nothing is deployed**. At the end, you delete the package.

## What you need

- inco, installed as in [Installation](install.md). `inco version` must answer.
- git. If `git --version` does not answer, install it:

    === "Linux / macOS"

        On macOS, `xcode-select --install`. On Linux, the package `git` of your distribution, such as `sudo apt install git`.

    === "Windows (PowerShell)"

        `winget install --id Git.Git`, or the installer of [git-scm.com](https://git-scm.com/download/win). Then open a new terminal.

- The service key of your **dev** tenant: client ID, client secret, token URL and API URL. See [Where to find the credentials](concepts/connections.md#where-to-find-the-credentials).
- An iFlow of that tenant to copy. Any one will do; one with a Groovy script is the most telling.

!!! note "First time with git?"
    git keeps the history of a folder: each **commit** is a snapshot of the files, with a message that says why they changed. Tell git who you are, once per computer:

    ```
    git config --global user.name "Your Name"
    git config --global user.email "you@example.com"
    ```

## 1. Connect to your tenant

Add a **profile**: a name for the connection, kept in your home folder, outside any project.

=== "Linux / macOS"

    ```bash
    inco profile add clientA_dev \
      --token-url 'https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token' \
      --api-url 'https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com' \
      --client-id '<client ID>'
    ```

=== "Windows (PowerShell)"

    ```powershell
    inco profile add clientA_dev `
      --token-url 'https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token' `
      --api-url 'https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com' `
      --client-id '<client ID>'
    ```

inco asks the client secret without showing it. Then make the profile active, and check the connection by listing the iFlows of the tenant:

```
inco profile use clientA_dev
inco artifacts list --type iflow
```

Pick an iFlow in the list. In this page, its ID is `Payment_Inbound`: replace it with yours everywhere. Read its current version:

```
$ inco artifacts inspect Payment_Inbound
ID           Payment_Inbound
Version      1.0.7 (active)
...
```

## 2. Make a copy to work on

```
inco promote --from clientA_dev --to clientA_dev Payment_Inbound --as Payment_Inbound_Tutorial --as-package IncoTutorial --version 1.0.7
```

- `--as` and `--as-package` create `Payment_Inbound_Tutorial` in a new package `IncoTutorial`. The original is only read.
- `--version 1.0.7`, the version read above, allows the copy even if the original is not deployed.
- The copy is not deployed.

Open the package `IncoTutorial` in the web UI: the copy is there.

## 3. Create the project

A project is a folder, under git, with an `inco.yaml` that lists its iFlows.

=== "Linux / macOS"

    ```bash
    mkdir inco-tutorial
    cd inco-tutorial
    git init
    inco init --packages IncoTutorial
    ```

=== "Windows (PowerShell)"

    ```powershell
    mkdir inco-tutorial
    cd inco-tutorial
    git init
    inco init --packages IncoTutorial
    ```

- `git init` makes the folder a git repository.
- `inco init` writes `inco.yaml` with the iFlows of the package, and `.gitattributes`, which stops git from changing the line endings of the iFlow files (see [Line endings](guides/windows.md#line-endings)).

```
created inco.yaml with 1 iFlow from 1 package
created .gitattributes: git keeps the artifacts as on the tenant, without line-ending conversion
next: inco pull
```

## 4. Take the iFlow into git

```
inco pull
```

The iFlow is now in `packages/IncoTutorial/Payment_Inbound_Tutorial/`, as the tenant gives it. Save this first state in git:

```
git add .
git commit -m "Pull the tutorial iFlow"
```

- `git add .` selects every file of the folder for the next commit.
- `git commit` records them, with the message given by `-m`.

## 5. Change the iFlow

Open a script of the iFlow, under `packages/IncoTutorial/Payment_Inbound_Tutorial/src/main/resources/script/`, in any editor, and change a line, for example a comment. If the iFlow has no script, change a value in `src/main/resources/parameters.prop`.

## 6. Compare with the tenant

```
inco status
```

```
DIFFERENT  Payment_Inbound_Tutorial  (active)  packages/IncoTutorial/Payment_Inbound_Tutorial
```

`DIFFERENT`: your folder no longer matches the tenant. See the lines:

```
inco diff
```

Lines starting with `-` are on the tenant, lines starting with `+` are yours. This is what `inco push` will send. `git diff` shows the same change, compared with your last commit instead of the tenant.

## 7. Send the change to the tenant

```
inco push
inco status
git commit -am "Change the tutorial script"
```

- `inco push` replaces the draft of the copy on the tenant. It deploys nothing.
- `inco status` now says `IDENTICAL`.
- `git commit -am` records every changed file that git already knows.

Open the copy in the web UI: your change is in its draft.

## 8. Transport it

A promotion moves an iFlow from one tenant to another, keeping the parameters of the target and backing up what it replaces. With only a dev tenant, a second copy, `Payment_Inbound_Tutorial_Qua`, plays the role of qua:

```
inco promote --from clientA_dev --to clientA_dev Payment_Inbound_Tutorial --as Payment_Inbound_Tutorial_Qua --as-package IncoTutorial --version 1.0.7
```

The "qua" copy is created. Now make a second change: edit the script again, then send it and transport it once more:

```
inco push
inco promote --from clientA_dev --to clientA_dev Payment_Inbound_Tutorial --as Payment_Inbound_Tutorial_Qua --as-package IncoTutorial --version 1.0.7
```

This time, the "qua" copy exists: inco backs up its content before it replaces it.

## 9. Undo the transport

The second change turns out to be wrong. List the backups of the "qua" copy, then restore the most recent one:

```
inco artifacts revert Payment_Inbound_Tutorial_Qua --list
inco artifacts revert Payment_Inbound_Tutorial_Qua
```

inco shows what it will replace and asks `Restore it? [y/N]`: answer `y`. The "qua" copy has the content of the first transport again. Check it in the web UI.

If you promote the same content again, inco refuses: it was reverted. This protects a tenant from a CI job that runs again. See [Undo a promotion](guides/undo-a-promotion.md).

## 10. Clean up

1. In the web UI, delete the package `IncoTutorial`, with its two copies.
2. Delete the folder `inco-tutorial`.
3. Optionally, delete the backups and records of the two copies:

    === "Linux / macOS"

        ```bash
        rm -r ~/.inco/backups/clientA_dev/Payment_Inbound_Tutorial*
        ```

    === "Windows (PowerShell)"

        ```powershell
        Remove-Item -Recurse "$env:USERPROFILE\.inco\backups\clientA_dev\Payment_Inbound_Tutorial*"
        ```

## Next

- Set up a real project for your team: [A team and CI](guides/team-and-ci.md).
- Promote between real tenants: [Promote from dev to prod](guides/promotion.md).
- Understand what inco compares: [How inco compares](concepts/comparison.md).
