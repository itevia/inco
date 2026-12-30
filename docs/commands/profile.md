# Profiles and version

None of these commands contacts a tenant. For what a profile is and where it is kept, see [Tenants and connections](../concepts/connections.md).

## Manage profiles

```
inco profile add <name> --token-url <url> --api-url <url> --client-id <id> [--client-secret-stdin] [--force]
inco profile use <name>
inco profile list
inco profile current
inco profile remove <name>
```

| Command | What it does |
|---|---|
| `inco profile add` | adds a profile. The client secret is asked without echo, or read from stdin with `--client-secret-stdin`, up to the first line break. `--force` replaces a profile that exists, for example after a secret rotation |
| `inco profile use` | makes the profile active for every command |
| `inco profile list` | lists the profiles; the active one is marked with `*` |
| `inco profile current` | prints the profile the commands use, and why |
| `inco profile remove` | removes the profile and its credentials |

=== "Linux / macOS"

    ```bash
    # The client secret is asked without echo
    inco profile add clientA_qua \
      --token-url https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token \
      --api-url https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com \
      --client-id '<client ID>'

    # In a script, read the secret from stdin
    printf '%s\n' "$SECRET" | inco profile add clientA_qua --token-url ... --api-url ... --client-id ... --client-secret-stdin
    ```

=== "Windows (PowerShell)"

    ```powershell
    # The client secret is asked without echo
    inco profile add clientA_qua `
      --token-url https://<subdomain>.authentication.<region>.hana.ondemand.com/oauth/token `
      --api-url https://<tenant>.it-cpi<nnn>.cfapps.<region>.hana.ondemand.com `
      --client-id '<client ID>'

    # In a script, read the secret from stdin
    $env:SECRET | inco profile add clientA_qua --token-url ... --api-url ... --client-id ... --client-secret-stdin
    ```

The question for the secret needs a terminal. In Git Bash on Windows, or in CI, use `--client-secret-stdin` (see [Windows](../guides/windows.md#git-bash)).

## Print the version

```
inco version
inco --version
```

Both print the version of the binary, its commit, its build date and its platform:

```
$ inco version
inco v0.1.0 (commit 1a2b3c4, 2026-12-30) windows/amd64
```

A binary built from a git checkout prints the version that Go records, such as `v0.0.9-0.20261229171116-8c63904a5396+dirty`, and `dev` when there is none. Give this line when you report a problem.
