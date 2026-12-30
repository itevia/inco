# Several clients

A consultant often works for several clients, each with its own dev, qua and prod tenants. Profiles keep all these connections, and one project per client keeps the work apart.

## One profile per tenant

Name the profiles `<client>_<tenant>`:

```
inco profile add clientA_dev --token-url ... --api-url ... --client-id ...
inco profile add clientA_qua --token-url ... --api-url ... --client-id ...
inco profile add clientB_dev --token-url ... --api-url ... --client-id ...
```

```
$ inco profile list
  clientA_dev
* clientA_qua
  clientB_dev
```

The secrets stay in your home folder, never in the projects: see [Connection profiles](../concepts/connections.md#connection-profiles).

## One project per client

```
clients/
  clientA/       inco.yaml, packages/, .gitattributes   (git repository of client A)
  clientB/       inco.yaml, packages/, .gitattributes   (git repository of client B)
```

## Pick the tenant

The active profile applies to every terminal. To avoid running a command on the wrong client, set the profile per terminal, or per command:

=== "Linux / macOS"

    ```bash
    cd clients/clientA
    export INCO_PROFILE=clientA_dev    # this terminal only
    inco status
    inco status --profile clientA_qua  # this command only
    ```

=== "Windows (PowerShell)"

    ```powershell
    cd clients\clientA
    $env:INCO_PROFILE = "clientA_dev"  # this terminal only
    inco status
    inco status --profile clientA_qua  # this command only
    ```

`inco profile current` tells which profile a command would use, and why:

```
inco profile current
```

## Promote within a client

`inco promote` names both tenants, so the active profile does not matter:

```
inco promote --from clientA_dev --to clientA_qua --deploy
```

inco refuses to promote between two profiles that point to the same tenant without `--as`, so a typo cannot promote an iFlow onto itself.
