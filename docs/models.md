# Choose review models

One model is enough. You can also use a stronger one for risky changes and another to
check the findings.

## Change the default

Run `diffuse settings`, open **Default model** and type part of a name. The list has
models from the providers you've [connected](providers.md).

The list is built in and works offline. Choose **Refresh models** to download a current
one from [models.dev](https://models.dev). Diffuse sends nothing about you or your code
to fetch it. A listed model may still not be available to your account.

**Favorites** shortens the list to the ones you use. It doesn't change which model runs.

## Levels

Set a medium and a deep model under **Review models** in settings, then choose one for a review.

```sh
diffuse review --level medium
diffuse review --level deep
diffuse review --level default
```

Or let Diffuse choose, and see why before you run it.

```sh
diffuse review --level auto --dry-run --verbose
```

| Change | Level |
| --- | --- |
| Touches sign-in, permissions, credentials or migrations, judging by its paths | Deep |
| 15 files or 1,000 changed lines | Deep |
| 5 files or 200 changed lines | Medium |
| Anything smaller | Default |

These are rules of thumb, worked out on your computer. Turn on **Auto** to use
them whenever you don't name a level. A level with no model uses your default.

## A second opinion

Set a **verification** model to check the findings when you add
[`--verify`](reviews.md#get-a-second-opinion). Without one, your usual model checks them in
a fresh session. The verifier can belong to a different provider, which then receives the
same code and the findings.

## A different lab from the author

A model may miss the same things in a review that it missed while writing the code. Under
**Alternate reviewers**, list models to use when the author and the reviewer come from
the same lab.

For committed work, Diffuse looks for hints such as a `Co-authored-by` line or a `codex/`
branch name. Those hints can only pick an alternative on the same provider. If they're
missing or disagree, your usual model stays.

You can also say who wrote the change. This can pick an alternative on another provider.

```sh
diffuse review --working --author-lab openai --dry-run
```

## In the config file

Set these choices under `review` in [your personal configuration](settings.md#the-config-file).
Check that your account lists the models you choose.

```json
{
  "model": "chatgpt/gpt-6.1-terra",
  "review": {
    "medium": "chatgpt/gpt-6.2-sol",
    "deep": "chatgpt/gpt-6.3-astra",
    "verification": "chatgpt/gpt-6.2-sol",
    "auto": false
  }
}
```

If a provider offers several labs, list alternate reviewers in order.
Use `labs` to identify a model whose name doesn't reveal its lab.

```json
{
  "model": "opencode/gpt-6.1-terra",
  "review": {
    "alternates": ["opencode/claude-sonnet-5-5", "opencode/team-alias"],
    "labs": { "opencode/team-alias": "moonshot" }
  }
}
```

**If your models use different providers, check the destination** with `--dry-run` before
you turn on automatic levels.
