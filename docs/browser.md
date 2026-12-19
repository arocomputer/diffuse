# Reproducing UI bugs

Enable this only for a disposable local site serving the revision under review.
The reviewer decides whether a browser run would help confirm a suspected
regression. It can read page state, fill a field by label, click exact text and
wait for a visible result. A recording can accompany a finding only after the
reviewer inspects and quotes the changed source line.

## Install once

Use a trusted Node installation on an absolute PATH entry with npm. Run these
commands outside the checkout. The optional Playwright installation stays
under your Diffuse home. Standard reviews still need only the usual tools.

```sh
root="${DIFFUSE_HOME:-$HOME/.diffuse}/browser"
mkdir -p "$root"
npm install --prefix "$root" --ignore-scripts --no-fund --no-audit playwright-core@1.66.0
PLAYWRIGHT_BROWSERS_PATH="$root/bin" node "$root/node_modules/playwright-core/cli.js" install chromium --only-shell
```

An absolute `PLAYWRIGHT_BROWSERS_PATH` at review time selects an existing
compatible installation. Chromium must support sandboxed execution. Run
`./x browser` in the Diffuse checkout to check the installation against a
disposable site, a scripted provider and a real Chromium session. No API key
is needed. The check builds the CLI, sets up a disposable provider profile, drives
a cart interaction, verifies the finding in a second session and reopens the
saved review to check the video link.

## Review a site

Start an isolated build yourself, with synthetic data and no accounts or
secrets. Diffuse never runs the project's setup scripts. For a test site on
port 4173, preview the review and then run it.

```sh
diffuse review --working --site http://127.0.0.1:4173 --dry-run
diffuse review --working --site http://127.0.0.1:4173 \
  --instructions "Check the cart total after changing the quantity."
```

The flag accepts one loopback HTTP origin with an explicit port. Only the
operator can enable it. Every scenario starts with a fresh profile. Three
attempts per review, six steps per attempt and a 25-second deadline per attempt
bound the work. A scenario can start with an empty step list to discover the UI.
The tool returns HTTP status, bounded accessibility snapshots and a count of
blocked requests. Page instructions have no authority. An interaction grants
no source coverage. Confirm any observed failure against the captured change.

**Use a test environment you can discard.** Page scripts run in Chromium.
Page text can go to the provider and video can include anything on screen.
Source disclosure rules cannot filter the live site. Use an isolated runner
with egress restrictions. Playwright intercepts requests, permits same-origin
GET and HEAD, and blocks redirects, WebSockets, service workers and writes.
These checks are not a network sandbox. Even reading a URL can have side effects.
Blocked resources can break a page. A recording alone cannot prove which
revision a server is running or whether an issue is a regression.

## Share a reproduction

The CLI shows the file path for a cited recording. Files are private WebM
recordings under `$DIFFUSE_HOME/data/recordings` (default `~/.diffuse/data/recordings`).
The filename is the SHA-256 of the bytes with a `.webm` extension. An
uncited attempt leaves no saved video. A saved file is limited to 8 MiB.
Recordings can outlive a saved review. Remove them when you no longer need
them. `diffuse uninstall --all` includes the videos directory.

To add a **Watch reproduction** link in Markdown, inline PR comments and
fallback review bodies, supply `--video-url https://media.example.org/reviews/123`
with `--site`. Use an HTTPS directory without credentials, query or fragment.
Your artifact service must serve the generated filenames there. Diffuse
appends the filename and never uploads footage. Use a private directory with
access controls appropriate for the PR. Only publish links to files you
intend reviewers to see. Without a directory URL no local path is sent to GitHub.
