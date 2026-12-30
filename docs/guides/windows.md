# Windows

inco runs the same way on Windows, macOS and Linux. This page lists what differs on Windows, and what to do about it. To install inco, see [Installation](../install.md#windows).

## Which terminal

Use **PowerShell** in **Windows Terminal**, which is installed on Windows 11. The command prompt (`cmd.exe`) works too. In both:

- the questions of inco work: the client secret of `inco profile add` is asked without echo, and `inco artifacts revert` asks `Restore it? [y/N]`;
- the output of `inco diff` is colored. Set `NO_COLOR=1` to turn the colors off.

The examples of this site have a **Windows (PowerShell)** tab wherever the syntax differs:

| | Linux / macOS | Windows (PowerShell) |
|---|---|---|
| Set a variable | `export INCO_PROFILE=clientA_dev` | `$env:INCO_PROFILE = "clientA_dev"` |
| Exit status of the last command | `$?` | `$LASTEXITCODE` |
| Continue a line | `\` | `` ` `` |
| Your home folder | `~/.inco` | `%USERPROFILE%\.inco`, or `$HOME\.inco` in PowerShell |

## Git Bash

Git Bash (mintty) is not a terminal for inco: inco cannot ask a question there. The commands that would ask one stop with a message that names the flag to use instead:

```
stdin is not a terminal: give the client secret on stdin with --client-secret-stdin (Git Bash is not a terminal for inco: use PowerShell or Windows Terminal, or the flag)
```

- For `inco profile add`, add the profile from PowerShell once, or pass the secret with `--client-secret-stdin`.
- For `inco artifacts revert`, give `--yes` after checking the backup with `--list`.

Every other command works in Git Bash, which is a good place for the git commands themselves.

## Private files

The profiles and backups are kept in `%USERPROFILE%\.inco`, or in the folder of `INCO_HOME`. Windows does not apply Unix modes, so inco does not check them there: your files are protected by the access rights of your user profile folder, which other users cannot read by default. Do not set `INCO_HOME` to a shared folder.

## Line endings

### The problem

An iFlow holds files with Windows line endings (CRLF), such as `META-INF/MANIFEST.MF`, and files with Unix line endings (LF). inco keeps them byte for byte as the tenant gives them.

Git can convert line endings. With `core.autocrlf` set to `true`, which the Git for Windows installer proposes, or to `input`, git changes the files when you commit or check them out. The tenant then sees other files than the ones you pulled:

- `inco status` reports the iFlow as `DIFFERENT` although nobody changed it;
- `inco push` sends converted files to the tenant;
- because the conversion happens at commit time, it damages the repository for the whole team, on every OS.

### How inco prevents it

`inco init` writes this rule into the `.gitattributes` of the project, which git applies before any setting of your computer:

```
# inco: keep the artifacts byte for byte as on the tenant (no line-ending conversion)
packages/** -text
```

`-text` turns off the conversion for every file under `packages/`. `git diff`, merges and the history work as usual.

### How inco detects it

- `inco config validate` warns when the project is a git repository and `.gitattributes` has no such rule.
- `inco status`, `inco diff`, `inco artifacts status` and `inco artifacts diff` mark the files that differ only by line endings, and print a note on stderr:

```
$ inco status
DIFFERENT  Payment_Inbound  (active)  packages/ItePayments/Payment_Inbound (2 files differ only by line endings)
note: 2 files differ only by line endings: git may have converted them, see https://itevia.github.io/inco/guides/windows/#line-endings
```

### How to repair a project

1. Add the line `packages/** -text` to the `.gitattributes` at the root of the project, or create the file with that line.
2. Run `inco pull` to get the files back as they are on the tenant.

    !!! warning
        `inco pull` replaces the local folders. Push or commit your own changes first.

3. Commit both:

    ```
    git add .gitattributes packages
    git commit -m "Keep the artifacts as on the tenant"
    ```

4. Check with `inco status`: the iFlows are `IDENTICAL` again.

Each member of the team then runs `git pull`. Their copies are fixed, whatever their `core.autocrlf`.

## Files whose names differ only by case

Windows and macOS do not tell `Mapping.groovy` from `mapping.groovy`. `inco pull` refuses an iFlow that holds both, and leaves its folder as it is. Rename one of the two files in the web UI, then pull again.

## Smart App Control and company policies

Windows can refuse to run `inco.exe`, with the message *An Application Control policy has blocked this file*. See [Installation](../install.md#blocked-by-smart-app-control-or-a-company-policy).
