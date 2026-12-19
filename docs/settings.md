# Settings

Run `diffuse settings` to change models, accounts and the time limit. Diffuse saves each
choice as you confirm it. For scripts, use `diffuse setup` or edit the file.

## diffuse settings

- **Connect a provider** saves a key or signs in to ChatGPT without changing the model
  you use.
- **Default model** switches the model for your reviews. Type to search, then press Enter.
- **Models** shortens that list. Space selects a model. Clear them all to see everything.
- **Refresh models** downloads the current list from models.dev.
- **Review models** sets [levels, a verifier and alternatives](models.md).
- **Review timeout** changes how long a review can take.
- **Disconnect a provider** removes its saved key. An environment variable still works
  until you unset it.

Esc clears a search, then goes back. Choose **Done** to leave.

## The config file

Your settings are in `~/.diffuse/config.toml`.

```toml
provider = "openrouter"
model = "anthropic/claude-sonnet-5.5"
models = ["openrouter/anthropic/claude-sonnet-5.5", "openai/gpt-6.1-sol"]
api_key_env = "OPENROUTER_API_KEY"
timeout = "5m"
```

| Key | Meaning |
| --- | --- |
| `provider` | A [provider's name](providers.md), or `custom` |
| `model` | The model to use. Leave it out for the provider's default. |
| `models` | Your shortlist, as `provider/model` |
| `api_key_env` | The name of the variable that holds your key, never the key itself |
| `timeout` | The time limit, from `1s` to `1h`. The default is `5m`. |
| `endpoint` | The full URL, for `custom` only |
| `[review_models]` | [Models for levels and checking](models.md#in-the-config-file) |

A review also stops after 48 model requests or 256 tool calls.

Diffuse refuses a file with a key it doesn't know, so a typo can't quietly change how
a review runs. Your repository can't change these settings. The only thing Diffuse takes
from it is [advice for the reviewer](guidance.md).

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
| `config.toml` | Your settings |
| `auth.json` | Saved API keys, in plain text |
| `chatgpt.key` | Your ChatGPT session, in plain text |
| `rules.md` | Your [personal rules](guidance.md#personal-rules) |
| `reviews/` | Saved reviews, feedback and logs. They quote your code. |
| `videos/` | [Browser recordings](browser.md#find-the-recording) |
| `cache/` | The list of models |
| `watch/` | Data for [automatic reviews](machine.md#what-the-machine-keeps) |

Keep this folder private, and out of anything you sync or share.

## Older configs

If Diffuse says your config is in an old format, run `diffuse setup` again. Remove
`verify` from the file if it's there, and drop `--reviewer diffuse` from scripts. Use
[`--verify`](reviews.md#get-a-second-opinion) on the reviews that need it.
