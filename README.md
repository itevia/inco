# inco

**inco** keeps the SAP Integration Suite iFlows of a project in git, compares them with the tenant, promotes them from one tenant to another, and reverts a promotion. One program for Linux, macOS and Windows, on your computer and in CI.

```
$ inco status
IDENTICAL  Payment_Inbound  (active)  packages/ItePayments/Payment_Inbound
DIFFERENT  Order_Sync       (active)  packages/ItePayments/Order_Sync

$ inco promote --from clientA_dev --to clientA_qua Payment_Inbound --deploy
Payment_Inbound 1.0.6 -> 1.0.7 on clientA_qua, deployed
```

- **Git for your iFlows**: pull, change, diff and push, with the history of every change.
- **Safe transports**: promote what runs and was tested, keep the parameters of the target, refuse to overwrite a fix made by hand.
- **A way back**: every promotion backs up what it replaced, and one command restores it.

## Install

Linux and macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/itevia/inco/main/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/itevia/inco/main/install.ps1 | iex
```

Then check it with `inco version`. Other ways, and what to do when Windows blocks inco: [Installation](docs/install.md).

## Documentation

**https://itevia.github.io/inco/**, also readable here in [`docs/`](docs/index.md):

- [Why inco](docs/index.md)
- [Get started](docs/get-started.md): a 30-minute tutorial on a copy of one of your iFlows
- [From the SAP web UI to inco](docs/sap-ui-to-inco.md)
- Concepts: [tenants and connections](docs/concepts/connections.md), [the manifest `inco.yaml`](docs/concepts/manifest.md), [drafts and versions](docs/concepts/versions.md), [how inco compares](docs/concepts/comparison.md), [backups and records](docs/concepts/backups.md)
- Guides: [a team and CI](docs/guides/team-and-ci.md), [promote from dev to prod](docs/guides/promotion.md), [undo a promotion](docs/guides/undo-a-promotion.md), [end-to-end tests](docs/guides/e2e-tests.md), [several clients](docs/guides/several-clients.md), [Windows](docs/guides/windows.md)
- [Commands](docs/commands.md)

## License

See [LICENSE.md](LICENSE.md) and [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
