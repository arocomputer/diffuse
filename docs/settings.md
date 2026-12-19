# Settings

Run `diffuse settings` to change models, accounts and the time limit. Diffuse saves each
choice as you confirm it. For scripts, use `diffuse setup` or edit the file.

## diffuse settings

- **Connect a provider** saves a key or signs in to ChatGPT without changing the model
  you use.
- **Default model** switches the model for your reviews. Type to search, then press Enter.
- **Favorites** shortens that list. Space selects a model. Clear them all to see everything.
- **Refresh models** downloads the current list from models.dev.
- **Review models** sets [levels, a verifier and alternatives](models.md).
- **Review timeout** changes how long a review can take.
- **Disconnect a provider** removes its saved key. An environment variable still works
  until you unset it.

Esc clears a search, then goes back. Choose **Done** to leave.

## The config file

Open `~/.diffuse/config.json` in your editor. For completion, use the
[personal settings schema](config.schema.json).
One field selects the default reviewer.

```json
{ "model": "chatgpt/gpt-6.1-terra" }
```

Use `{"provider":"openai"}` to follow a preset's default model instead.
Only the first slash separates the provider from the model name. For example,
this configuration uses a model available through OpenRouter.

```json
{
  "model": "openrouter/anthropic/claude-sonnet-5.5",
  "favorites": ["openrouter/anthropic/claude-sonnet-5.5", "openai/gpt-6.1-sol"],
  "apiKeyEnv": "OPENROUTER_API_KEY",
  "timeout": "5m"
}
```

| Key | Meaning |
| --- | --- |
| `favorites` | Models to show in the picker. An empty list shows all connected models. |
| `apiKeyEnv` | Name of the environment variable holding the key. Never put a key here. |
| `timeout` | Whole seconds from `1s` to `1h`. The default is `5m`. |
| `endpoint` | The full URL for a [custom provider](providers.md). |
| `review` | [Model levels, verification and alternate reviewers](models.md#in-the-config-file) |
| `context.repositories` | [Local checkouts approved for related reviews](guidance.md#linked-repositories) |
| `experimental.codeMode` | [Filter search results](#experimental-code-mode). Off by default. |

Diffuse rejects unknown and duplicate keys. Reviews stop after 48 model
requests or 256 tool calls. A [repository policy](guidance.md#context-files)
can narrow access but only you can choose destinations.

## Experimental code mode

Set `"experimental": {"codeMode": true}` in personal settings to let the
reviewer filter a page of search results locally. This is disabled by default.
The tool interprets up to eight literal filters on contiguous source windows.
`path` and `skip-path` select files, while `near` and `omit` filter by text.
For example, `skip-path _test.go` followed by `near Encode(` selects candidate
serialization paths. A filter can hide important counterexamples.

Each invocation uses one search under the normal tool budget and a two-second
deadline. The language offers no shell, general-purpose code execution,
network or host file operations. Only visible complete lines count as evidence.

## Environment variables

| Variable | What it does |
| --- | --- |
| `DIFFUSE_HOME` | Keep Diffuse's files somewhere other than `~/.diffuse`. Must be an absolute path. |
| `OPENAI_API_KEY` and others | [Your provider's key](providers.md#api-keys), used ahead of a saved one |
| `NO_COLOR` | Turn off color and animation |
| `PLAYWRIGHT_BROWSERS_PATH` | Use [your own copy of Chromium](browser.md#install-the-browser) |

Posting to GitHub uses [a few more](ci.md#other-ci-systems). Diffuse never loads a `.env` file.

## Where files are

Everything is under `~/.diffuse`. Run `diffuse paths` to see sizes.

| Path | What it holds |
| --- | --- |
| `config.json` | Your personal settings |
| `auth.json` | Saved API keys and ChatGPT sign-in, in plain text |
| `AGENTS.md` | [Personal rules](guidance.md#personal-rules) |
| `sessions/` | Saved reviews, patch excerpts, feedback and logs |
| `data/github/` | Machine credentials and [automatic reviews](machine.md#what-the-machine-keeps) |
| `data/recordings/` | [Browser recordings](browser.md#find-the-recording) |
| `data/cache/` | The model list. Diffuse can rebuild this folder. |

Keep this folder private and out of anything you share. Deleting `data/` removes
your machine identity and pending reviews.

## Upgrading

Finish active reviews and stop automatic reviews with `diffuse down` before
upgrading. `diffuse doctor` reports pending moves. A normal command such as
`diffuse history` migrates the old storage layout. Previews leave files in place.
Valid `config.toml` settings are converted once, with the original retained.
Existing JSON takes precedence, including errors. Check for conflicts before
removing old files. Keep every copy private.

| Previous home entry | Current location |
| --- | --- |
| `config.toml` | `config.json` |
| `chatgpt.key` | ChatGPT session in `auth.json` |
| `rules.md` | `AGENTS.md` |
| `reviews/` | `sessions/` |
| `watch/` | `data/github/` |
| `videos/` | `data/recordings/` |
| `cache/` | `data/cache/` |

The GitHub directory contains private machine credentials and pending jobs.
Only the model catalog cache is disposable. Run `diffuse up` when you want to
resume automatic reviews.
