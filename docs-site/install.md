# Install Gira

Every channel installs, wraps, or executes the same Go-built `gira` release binary. Package managers are wrappers, not alternate runtimes, and normal release installs do not require Go.

## One-line Installer

```bash
curl -fsSL https://raw.githubusercontent.com/StatPan/gira/main/install.sh | sh
```

## Package Managers

```bash
npm install -g @statpan/gira
bun install -g @statpan/gira
uv tool install gira-cli
pipx install gira-cli
python -m pip install --user gira-cli
brew tap StatPan/tap
brew install gira
```

## Verify

```bash
gira version
gira version --check --repo OWNER/REPO
gh auth status
```

`gira version --check` compares the build commit with the Gira source
repository's default branch head (`StatPan/gira`; override with `--repo` for a
fork). It exits nonzero when the build is behind or diverged from that head,
because Gira reads review policy from the PR base commit and an older binary
can misread the policy it is supposed to enforce. Reinstall from the current
branch when the check reports `stale`.

Gira uses GitHub as the execution backend and shells through `gh` for GitHub API access.
