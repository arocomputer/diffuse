# Review on your machine

A computer you trust can watch your repositories and review pull requests as they become
ready. It uses the provider you've already connected, so no model key goes to GitHub.

**This is limited for now.** Comments come from a shared GitHub App,
[Diffuse Agent](https://github.com/apps/diffuse-agent), which currently accepts one
GitHub installation. If yours isn't the one, [use your CI](ci.md) instead. It posts the
same reviews and doesn't need the App.

## Before you start

You need a Linux or macOS account you trust, with Git, Bun and the
[GitHub CLI](https://cli.github.com), and Diffuse Agent installed on the repository. Use
one automatic reviewer for each repository, so they don't both comment.

## Set it up

1. Run `diffuse setup`. Keep your provider or choose another, then select **Automatic**.
   Sign in to GitHub if you're asked. On a server, open the link on another computer.
2. Choose a repository and [approve the machine](#approve-a-machine). Diffuse checks that
   it can publish by asking for a token and revoking it straight away. It posts nothing.
3. Select **Start now**, or run `diffuse up` later.

**Starting it reviews every connected repository**, including pull requests that are
already open. Those reviews count toward your provider's usage and post to GitHub.

## Keep it running

```sh
diffuse status
diffuse logs
diffuse down
```

`diffuse up` installs a service for your user that starts by itself and restarts if it
fails. On Linux it's a systemd service. To keep it running after you log out, turn on
lingering for your account. On macOS, launchd starts it when you log in. `diffuse down`
stops it and turns that off.

The service doesn't see variables from your shell, so use a saved provider key and a
GitHub CLI sign-in. In a container or under your own supervisor, run
`diffuse up --foreground`. To check once and exit, run `diffuse up --once`.

Use `diffuse status` to see the active reviewer, connected repositories and recent activity.
To browse completed reviews on this machine, open [history](reviews.md#reopen-a-review).

## Add or remove a repository

Stop the service first.

```sh
diffuse down
diffuse connect github OWNER/REPO
diffuse disconnect github OWNER/REPO
diffuse up
```

Disconnecting stops this machine from watching. It keeps past reviews, and it
[doesn't revoke the approval](#revoke-a-machine).

## What gets reviewed

Diffuse checks GitHub about a minute after it finishes the last round and handles one pull
request at a time. It skips drafts and forks. A new push, or a different target branch,
starts a new review. New commits on the same target branch don't.

It never checks the code out or runs it. If a newer push arrives during a review, the old
review isn't posted. A failed review is tried up to three times. After that, read
`diffuse logs`, run `diffuse down`, then `diffuse up --once` to try again.

## Approve a machine

An approved machine can comment as Diffuse Agent anywhere in that repository. Only
approve one you trust.

**If you're an administrator of the repository**, choose **Sign with SSH**. You need an
Ed25519 key in your SSH agent that's also
[a signing key on GitHub](https://docs.github.com/en/authentication/connecting-to-github-with-ssh/adding-a-new-ssh-key-to-your-github-account).
The key stays in the agent, and the machine only needs it this once.

**If you're not**, choose **Request approval** and send the details it shows to whoever
runs the App. Once they've approved it, run `diffuse connect github OWNER/REPO` again.

## Revoke a machine

Disconnecting only changes that computer. If it's lost or you no longer trust it, take away
what its approval depends on. Any of these works, and each can affect other machines.

- Remove the signing key from GitHub.
- Remove the administrator's role.
- Remove the repository from the App.

A token that was already issued can last up to an hour.

## What the machine keeps

Its private key, a copy of the Git data and recent activity are in `~/.diffuse/data/github`. Keep
that folder private. Your code goes to your provider. The App's service only handles
permission to post, and never receives your code, findings or provider key.

See [what Diffuse posts](comments.md) for the result on GitHub.
