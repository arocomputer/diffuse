# Connect a provider

Diffuse sends your code straight to a model provider you choose, using your own account.
Run `diffuse login` for a menu, or name a provider.

| What you have | What to run |
| --- | --- |
| A ChatGPT plan | `diffuse login chatgpt` |
| An API key | `diffuse login openai`, `diffuse login anthropic` or [another provider](#api-keys) |
| An OpenCode plan | `diffuse login opencode` |
| A model on your own computer | [Set up a local server](#local-models) |
| Your own endpoint | [Set up a custom URL](#custom-endpoints) |

Signing in also makes that provider the one your reviews use. To add an account without
switching, use **Connect a provider** in [diffuse settings](settings.md#diffuse-settings).

## ChatGPT

```sh
diffuse login chatgpt
```

Open the link in your browser, choose your account and approve it. On the same computer
the browser returns to Diffuse by itself. Reviews then count toward your plan's usage,
and ignore any API key you have set.

**Over SSH or in a container**, the browser may say it can't connect after you approve.
Copy the full address from its address bar, starting with `http://127.0.0.1:`, and paste
it into the terminal at **Paste callback URL**. You'll see `#` characters and a byte count
instead of the address. Keep the link and that address private, and only paste it into
a sign-in you started yourself on a machine you trust.

Diffuse waits up to five minutes. If you lose the terminal, start again and use the new
link. Your first sign-in selects the first model your plan lists.
[Choose another](models.md) whenever you like.

`diffuse logout chatgpt` asks OpenAI to revoke the session and clears the saved tokens.

## API keys

```sh
diffuse login anthropic
```

Paste your key at the hidden prompt. Diffuse checks it with the provider where it can,
then saves it. If the check fails, your old key stays in place. Add `--offline` to save
a key without checking it.

| Provider | Environment variable | Default model |
| --- | --- | --- |
| `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-5-5` |
| `openai` | `OPENAI_API_KEY` | `gpt-6.1-sol` |
| `openrouter` | `OPENROUTER_API_KEY` | `anthropic/claude-sonnet-5.5` |
| `google` | `GOOGLE_API_KEY` | `gemini-4-argon` |
| `xai` | `XAI_API_KEY` | `grok-4.7` |
| `deepseek` | `DEEPSEEK_API_KEY` | `deepseek-v4-pro` |
| `mistral` | `MISTRAL_API_KEY` | `mistral-large-4` |

To use an environment variable instead, set it and choose the provider. A variable
wins over a saved key.

```sh
export OPENAI_API_KEY=...
diffuse setup --provider openai
```

**Saved keys are plain text** in `~/.diffuse/auth.json`, readable only by your user
account. Any program running as you can read them. For encrypted storage, keep the key
in a secret manager and pass it through the environment. If your home directory is a
Git repository, ignore `/.diffuse/` there. Login refuses to save a key that Git could pick up.

`diffuse login --list` shows which providers have a saved key. `diffuse logout openai`
removes one. If a key may have leaked, revoke it with the provider too.

## OpenCode

```sh
diffuse login opencode
```

Choose **Zen** to pay as you go or **Go** for a subscription. `diffuse login opencode-zen`
and `diffuse login opencode-go` skip the question. Each keeps its own key, and their
default models are `claude-sonnet-5-5` and `kimi-k3.1-pro`.

Both read `OPENCODE_API_KEY` when it's set. Unset it to use the saved key for each plan.
Zen has no way to check a key, so Diffuse saves that one unverified.

## Local models

With [Ollama](https://ollama.com) or [LM Studio](https://lmstudio.ai) running, name the
model you've loaded. No key is needed, and your code stays on your computer.

```sh
diffuse setup --provider ollama --model MODEL
diffuse setup --provider lmstudio --model MODEL
```

The model must be able to stream and call tools.

## Custom endpoints

Point Diffuse at any server that speaks Chat Completions, with its full URL.

```sh
diffuse setup --provider custom --endpoint https://models.example.com/v1/chat/completions --model MODEL
```

Diffuse reads the key from `DIFFUSE_API_KEY`, or from the variable named by
[`api_key_env`](settings.md#the-config-file). The address must use HTTPS unless it's on
your own machine, and the server must stream and support strict function tools.

Gemini's native API, Azure's `api-key` header, Bedrock and Vertex request signing
aren't supported.

## Check the connection

```sh
diffuse doctor
diffuse doctor --online openai
```

The first checks your setup without contacting anyone. The second asks the provider
whether your key works. Neither sends code or runs a model, so a pass can't promise
access to a particular model. ChatGPT, local servers and custom URLs only have the
first check.

| Response | What to check |
| --- | --- |
| 401 | The provider rejected the key. Sign in again. |
| 403 | The key's permissions and workspace |
| 429 | You've hit a limit. Try again later. |

During a review, Diffuse retries a brief provider failure up to twice, with the same
provider and model. It never switches to another by itself.
