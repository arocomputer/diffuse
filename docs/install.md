# Install Diffuse

Diffuse runs on macOS and Linux, on Intel and ARM. Reviews need Git on your
`PATH`. Install it with Homebrew, or use a [release archive](#release-archives) or
[build from source](#from-source). Then [set it up](#set-up).

## Homebrew

```sh
brew install arocomputer/tap/diffuse
```

This installs the latest release from
[Aro's Homebrew tap](https://github.com/arocomputer/homebrew-tap).

## Set up

1. Run `diffuse version`. If your shell can't find it, check that the folder you
   installed it in is on your `PATH` and open a new terminal.
2. Run `diffuse login` and choose a provider. [Connect a provider](providers.md)
   compares the choices.
3. Run `diffuse doctor`. It checks your setup without calling a model.

Once that passes, [run your first review](first.md).

## Release archives

Each release includes an archive for `linux` and `darwin`, on `amd64` and `arm64`.
Check the archive before you install it. This example installs `v0.1.1` on an Apple silicon
Mac and needs the [GitHub CLI](https://cli.github.com). Other versions are on
[GitHub Releases](https://github.com/arocomputer/diffuse/releases).

```sh
(
set -e
version=v0.1.1
archive="diffuse_${version}_darwin_arm64.tar.gz"
gh release download "$version" --repo arocomputer/diffuse -p "$archive" -p SHA256SUMS
gh attestation verify "$archive" --repo arocomputer/diffuse \
  --signer-workflow arocomputer/diffuse/.github/workflows/release.yml \
  --source-ref "refs/tags/$version"
grep -F "  $archive" SHA256SUMS | shasum -a 256 -c -
tar -xzf "$archive"
mkdir -p "$HOME/.local/bin"
install -m 755 "${archive%.tar.gz}/diffuse" "$HOME/.local/bin/diffuse"
)
```

The attestation shows that Diffuse's release workflow built the archive. The checksum
shows that it's the file the release lists. Stop if either check fails.

## From source

You need Go 1.27.5. From a checkout you trust, build the program and put it on your `PATH`.

```sh
git clone https://github.com/arocomputer/diffuse.git
cd diffuse
mkdir -p "$HOME/.local/bin"
GOBIN="$HOME/.local/bin" go install .
```

## Updating

`diffuse update` checks GitHub for a newer release and installs it. Use
`diffuse update --check` to look without changing anything. Diffuse never checks in
the background.

It only replaces a copy you installed from a release archive, after checking its
checksum. It doesn't verify the attestation. For Homebrew, Go or a source build it
leaves the program alone and tells you how to update it.

If this machine [reviews pull requests](machine.md), finish active reviews
and run `diffuse down` before updating. [Upgrade local data](settings.md#upgrading)
and check `diffuse doctor` before restarting with `diffuse up`.

## Uninstalling

If you use automatic reviews, run `diffuse down` and
[revoke the machine's approval](machine.md#revoke-a-machine) first. To end a ChatGPT
session, run `diffuse logout chatgpt`. Preview the files Diffuse would delete before
removing them.

```sh
diffuse uninstall --dry-run
diffuse uninstall --all
```

This deletes your config, saved keys, reviews, feedback, recordings and watcher data.
It keeps your [personal rules](guidance.md#personal-rules), the optional
[browser](browser.md) and the program itself. Remove the program with the tool you
installed it with.
