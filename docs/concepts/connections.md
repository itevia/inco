# Tenants and connections

A **tenant** is one SAP Integration Suite subaccount, such as the dev, qua or prod tenant of a client. inco talks to it through its API, with the credentials of a service key.

## Where to find the credentials

The client ID, client secret, token URL and API URL of a tenant are in **SAP BTP Cockpit → Instances and Subscriptions → Instances**. Display or create a key of the service **SAP Process Integration Runtime**, plan **api**:

![Where to find the key](../img/keywhere.png)

Click the key to see its values:

![What the key holds](../img/keywhat.png)

The roles of the key decide what inco may do. Reading and pulling need read access to the designtime artifacts. Push, promote, revert and `e2e deploy` also need to create, change and deploy iFlows, and to read their runtime state.

## Which tenant a command uses

A command that contacts a tenant chooses its connection in this order:

1. the profile given with `--profile <name>`, before or after the command;
2. the profile named by `INCO_PROFILE`;
3. the active profile, set with `inco profile use <name>`;
4. without any profile, the [environment variables](#environment-variables), with `tokenURL` and `url` of `inco.yaml` first.

A profile gives the whole connection. When one is used, the command warns on stderr about the `CPI_*` variables and the `tokenURL`/`url` keys it ignores. Commands do not print the profile they use, as kubectl does not print its context: run `inco profile current` to see it.

`inco promote` is the exception: it always takes two profiles, `--from` and `--to`.

=== "Linux / macOS"

    ```bash
    export INCO_PROFILE=clientA_dev   # for this terminal
    inco status
    inco status --profile clientA_qua # once
    ```

=== "Windows (PowerShell)"

    ```powershell
    $env:INCO_PROFILE = "clientA_dev"  # for this terminal
    inco status
    inco status --profile clientA_qua  # once
    ```

## Connection profiles

Profiles keep the connections of several tenants, for example the dev, qua and prod tenants of several clients. They are managed with [`inco profile`](../commands/profile.md), and none of these commands contacts a tenant.

```
inco profile add clientA_qua --token-url ... --api-url ... --client-id ...   # asks the secret
inco profile use clientA_qua     # make it active for every command
inco profile list                # the active profile is marked with *
inco profile current             # the profile the commands use, and why
inco pull --profile clientA_dev  # use another profile once
inco profile remove clientA_dev
```

The profiles are kept in a folder of your home, or in the folder of `INCO_HOME` when it is set:

| | Linux / macOS | Windows |
|---|---|---|
| Folder | `~/.inco` | `%USERPROFILE%\.inco` |
| Active profile and URLs | `~/.inco/config.yaml` | `%USERPROFILE%\.inco\config.yaml` |
| Client IDs and secrets | `~/.inco/credentials.yaml` | `%USERPROFILE%\.inco\credentials.yaml` |

- On Linux and macOS, inco creates `credentials.yaml` with mode `600`, and refuses to read it when other users can read it: fix it with `chmod 600 ~/.inco/credentials.yaml`.
- On Windows, files have no Unix mode: inco does not check it, and relies on the access rights of your user profile folder, which other users cannot read by default.
- Under WSL, keep `INCO_HOME` on the Linux filesystem, not under `/mnt/c`, where every file appears readable by everyone.

The secrets are never printed. In CI, do not use profiles: set the `CPI_*` variables.

## Environment variables

| Variable | Use |
|---|---|
| `CPI_CLIENT_ID` | client ID, used when no profile is selected |
| `CPI_CLIENT_SECRET` | client secret, used when no profile is selected |
| `CPI_TOKEN_URL` | token URL, used when no profile is selected and `inco.yaml` has no `tokenURL` |
| `CPI_API_URL` | API URL, used when no profile is selected and `inco.yaml` has no `url` |
| `INCO_PROFILE` | the profile to use, after `--profile` and before the active profile |
| `INCO_HOME` | the folder of the profiles and backups, instead of `~/.inco` |
| `NO_COLOR` | any value turns off the colors of `diff` |

=== "Linux / macOS"

    ```bash
    export CPI_CLIENT_ID='<client ID>'
    export CPI_CLIENT_SECRET='<client secret>'
    export CPI_TOKEN_URL='https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token'
    export CPI_API_URL='https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com'
    ```

=== "Windows (PowerShell)"

    ```powershell
    $env:CPI_CLIENT_ID = '<client ID>'
    $env:CPI_CLIENT_SECRET = '<client secret>'
    $env:CPI_TOKEN_URL = 'https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token'
    $env:CPI_API_URL = 'https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com'
    ```
