# Reproduce a UI bug

Some bugs only show up on the page. Give Diffuse a local test site and the reviewer can
open it, try the interaction it's worried about and record what happens.

**Use a site you can throw away**, with made-up data and no accounts or secrets. Page text
goes to your provider, and [the rules that hold back files](privacy.md#what-is-held-back)
can't filter what's on screen.

## Install the browser

You need Node.js and npm. Run this once, outside your project.

```sh
root="${DIFFUSE_HOME:-$HOME/.diffuse}/browser"
mkdir -p "$root"
npm install --prefix "$root" --ignore-scripts --no-fund --no-audit playwright-core@1.66.0
PLAYWRIGHT_BROWSERS_PATH="$root/bin" node "$root/node_modules/playwright-core/cli.js" install chromium --only-shell
```

Reviews without `--site` don't need any of this. If you already have a compatible copy of
Chromium, set `PLAYWRIGHT_BROWSERS_PATH` to its absolute path when you review. It must be
able to run with its sandbox on.

## Review a site

Start the version of the site you want reviewed. Diffuse won't build or start it. Then give
its address, including the port.

```sh
diffuse review --working --site http://127.0.0.1:4173 --dry-run
diffuse review --working --site http://127.0.0.1:4173 \
  --instructions "Check the cart total after changing the quantity."
```

The reviewer decides whether the browser would help. It can read the page, fill in a field
by its label, click text and wait for a result. Each attempt starts with a fresh profile.
It gets three attempts for each review, with six steps and 25 seconds for each.

A recording supports a finding. It doesn't replace reading the code, and the finding
still has to quote a changed line.

## What the browser can reach

Pages can load from your site and nowhere else. Diffuse blocks redirects, WebSockets,
service workers and any request that isn't a GET or HEAD, so part of a page may not work.

These checks aren't a network sandbox, and even opening an address can have side effects.
Run the site somewhere isolated if that matters.

## Find the recording

The result shows the path of a recording that a finding uses. Recordings are private
WebM files under `~/.diffuse/data/recordings`, up to 8 MiB each. Attempts that no finding uses
aren't kept. Delete recordings when you're done with them, as they can outlive the review.

## Share it on a pull request

Diffuse never uploads a recording. Serve the files yourself, then say where.

```sh
diffuse review --publish --site http://127.0.0.1:4173 \
  --video-url https://media.example.org/reviews/123
```

Each finding with a recording gets a **Watch reproduction** link, made from that address
and the file's name. The address must use HTTPS, with no password, query or fragment. Anyone
who can open it can watch, so give it the same access as the pull request.
