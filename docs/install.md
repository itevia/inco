# Installation

inco is one program, with no dependency. It runs on Linux, macOS and Windows, on Intel and ARM processors. Installing it needs no administrator right.

## Install

=== "Linux / macOS"

    In a terminal:

    ```bash
    curl -fsSL https://raw.githubusercontent.com/itevia/inco/main/install.sh | sh
    ```

    The script:

    - downloads the latest release for your system and processor;
    - checks it against the `checksums.txt` of the release, and installs nothing if it does not match;
    - installs `inco` into `~/.local/bin`;
    - if that folder is not on your `PATH`, prints the line to add to `~/.zshrc` or `~/.bashrc`.

    Open a new terminal after adding the line.

=== "Windows (PowerShell)"

    In PowerShell:

    ```powershell
    irm https://raw.githubusercontent.com/itevia/inco/main/install.ps1 | iex
    ```

    The script:

    - downloads the latest release for your processor;
    - checks it against the `checksums.txt` of the release, and installs nothing if it does not match;
    - installs `inco.exe` into `%LOCALAPPDATA%\Programs\inco`;
    - adds that folder to your user `PATH`.

    Open a new terminal afterwards. It works in Windows PowerShell 5.1, installed with Windows, and in PowerShell 7.

### Options of the scripts

| Variable | Default | Use |
|---|---|---|
| `INCO_VERSION` | the latest release | install this release, such as `v0.1.0` |
| `INCO_INSTALL_DIR` | `~/.local/bin`, or `%LOCALAPPDATA%\Programs\inco` | install into this folder |

=== "Linux / macOS"

    ```bash
    curl -fsSL https://raw.githubusercontent.com/itevia/inco/main/install.sh | INCO_VERSION=v0.1.0 sh
    ```

=== "Windows (PowerShell)"

    ```powershell
    $env:INCO_VERSION = "v0.1.0"; irm https://raw.githubusercontent.com/itevia/inco/main/install.ps1 | iex
    ```

To update inco, run the script again.

## Check the installation

```
inco version
```

prints the version, its commit and date, and your platform:

```
inco v0.1.0 (commit 1a2b3c4, 2026-12-30) linux/amd64
```

Then continue with [Get started](get-started.md).

## Linux

The script is the simplest way. To install by hand, download `inco_linux_amd64.tar.gz`, or `inco_linux_arm64.tar.gz` on ARM, from the [releases](https://github.com/itevia/inco/releases), then:

```bash
tar -xzf inco_linux_amd64.tar.gz inco
mkdir -p ~/.local/bin && mv inco ~/.local/bin/
```

## macOS

Use the script: a file downloaded by `curl` is not quarantined by macOS.

A binary downloaded with a browser is quarantined, and macOS refuses to open it: *"inco" cannot be opened because the developer cannot be verified*. inco is not signed by Apple. To install by hand, download `inco_darwin_arm64.tar.gz` (Apple silicon: M1 and later) or `inco_darwin_amd64.tar.gz` (Intel), then remove the quarantine:

```bash
tar -xzf ~/Downloads/inco_darwin_arm64.tar.gz inco
xattr -d com.apple.quarantine inco
mkdir -p ~/.local/bin && mv inco ~/.local/bin/
```

## Windows

Use the script in PowerShell. To install by hand, download `inco_windows_amd64.zip`, or `inco_windows_arm64.zip` on ARM, from the [releases](https://github.com/itevia/inco/releases), extract `inco.exe` into a folder of your `PATH`, then remove the mark that the browser added, so that SmartScreen does not warn:

```powershell
Unblock-File "$env:LOCALAPPDATA\Programs\inco\inco.exe"
```

For the terminal to use, Git Bash and line endings, see the [Windows guide](guides/windows.md).

### Blocked by Smart App Control or a company policy

Windows may refuse to start inco, whatever the way it was installed:

```
Program 'inco.exe' failed to run: An Application Control policy has blocked this file
```

The cause is that `inco.exe` is not signed yet:

- **Smart App Control**, on by default on new installations of Windows 11, blocks programs that are neither signed nor known to Microsoft. It allows no exception for one program, and `Unblock-File` does not help. Check its state in **Windows Security → App & browser control → Smart App Control**.
- **Company policies** (App Control for Business, also called WDAC, or AppLocker) block programs that your IT department has not allowed.

Two ways out:

1. **Run inco in WSL.** WSL runs Linux inside Windows, and the Linux binary is not checked by these policies. In PowerShell, `wsl --install` installs it once, if your company allows it. Then, in the WSL terminal, install inco with the Linux script above. Keep your projects and `~/.inco` in the Linux file system (`~`), not under `/mnt/c`.
2. **Ask your IT department** to allow `inco.exe`. Give them the link to the release and its SHA-256 from `checksums.txt`.

Turning Smart App Control off lowers the protection of the whole computer: we do not recommend it to run inco. Signed Windows binaries are planned.

## With Go

If you have Go 1.26 or later:

```
go install github.com/itevia/inco/cmd/inco@latest
```

The program goes into the `bin` folder of your Go folder (`go env GOPATH`). On Windows, it is not signed either.

## Uninstall

=== "Linux / macOS"

    ```bash
    rm ~/.local/bin/inco
    ```

=== "Windows (PowerShell)"

    ```powershell
    Remove-Item -Recurse "$env:LOCALAPPDATA\Programs\inco"
    ```

    Then remove that folder from your user `PATH`, in **Settings → System → About → Advanced system settings → Environment Variables**.

Your profiles and the [backups](concepts/backups.md) of your promotions are in `~/.inco` (`%USERPROFILE%\.inco` on Windows). Delete that folder only if you no longer need to undo a promotion.
